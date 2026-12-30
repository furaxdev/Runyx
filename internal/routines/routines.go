// Package routines persists "Routines" (item 13's scheduled automation,
// exposed to clients for the first time here): a saved prompt + model,
// run on a cron schedule, with each run's result recorded for later
// viewing. Deliberately narrower than the shell agent (item 21) or
// Runyx Code's tool-using loop — a Routine only ever does one thing: a
// single chat completion against a named model, the exact same call a
// normal chat message makes. No tools, no shell commands, no file
// access; running one is no more dangerous than sending a chat message
// to yourself on a timer.
package routines

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"
	_ "modernc.org/sqlite"
)

// Routine is a saved prompt, run on a cron schedule against a model.
type Routine struct {
	ID        string
	Name      string
	CronExpr  string // standard 5-field cron expression, see ValidateCron
	Prompt    string
	Model     string
	Enabled   bool
	CreatedAt time.Time
}

// Run is one execution of a Routine.
type Run struct {
	ID         string
	RoutineID  string
	StartedAt  time.Time
	FinishedAt time.Time
	Output     string
	Error      string
}

// Store wraps the routines SQLite database.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the routines database under dataDir.
// A separate file from history's runyx.db — routines are a distinct
// concern (scheduled automation, not chat transcripts) and this keeps
// each package's migrations independent.
func Open(dataDir string) (*Store, error) {
	path := filepath.Join(dataDir, "routines.db")
	db, err := sql.Open("sqlite", path+"?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=secure_delete(1)")
	if err != nil {
		return nil, fmt.Errorf("open routines db: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate routines db: %w", err)
	}
	// Routine prompts and their run outputs are as sensitive as any
	// chat transcript (history.Open applies the same tightening to
	// runyx.db, for the same reason).
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Chmod(path+suffix, 0o600)
	}
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS routines (
	id         TEXT PRIMARY KEY,
	name       TEXT NOT NULL,
	cron_expr  TEXT NOT NULL,
	prompt     TEXT NOT NULL,
	model      TEXT NOT NULL,
	enabled    INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS routine_runs (
	id          TEXT PRIMARY KEY,
	routine_id  TEXT NOT NULL REFERENCES routines(id) ON DELETE CASCADE,
	started_at  TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	output      TEXT NOT NULL DEFAULT '',
	error       TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_routine_runs_routine ON routine_runs(routine_id, started_at);
`
	_, err := s.db.Exec(schema)
	return err
}

// List returns every routine, newest first.
func (s *Store) List() ([]Routine, error) {
	rows, err := s.db.Query(`SELECT id, name, cron_expr, prompt, model, enabled, created_at FROM routines ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Routine
	for rows.Next() {
		var r Routine
		var createdAt string
		var enabled int
		if err := rows.Scan(&r.ID, &r.Name, &r.CronExpr, &r.Prompt, &r.Model, &enabled, &createdAt); err != nil {
			return nil, err
		}
		r.Enabled = enabled != 0
		r.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Get fetches one routine by ID.
func (s *Store) Get(id string) (Routine, error) {
	var r Routine
	var createdAt string
	var enabled int
	err := s.db.QueryRow(`SELECT id, name, cron_expr, prompt, model, enabled, created_at FROM routines WHERE id = ?`, id).
		Scan(&r.ID, &r.Name, &r.CronExpr, &r.Prompt, &r.Model, &enabled, &createdAt)
	if err != nil {
		return Routine{}, err
	}
	r.Enabled = enabled != 0
	r.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	return r, nil
}

// MinInterval is the shortest allowed time between two runs of a routine.
const MinInterval = 5 * time.Minute

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow)

// ValidateCron accepts only a standard 5-field cron expression (no
// @every/@hourly descriptors, no seconds field) that never fires more
// often than every MinInterval.
func ValidateCron(expr string) error {
	if len(strings.Fields(expr)) != 5 {
		return fmt.Errorf("cron expression %q must have exactly 5 fields (minute hour day month weekday)", expr)
	}
	sched, err := cronParser.Parse(expr)
	if err != nil {
		return fmt.Errorf("invalid cron expression %q: %w", expr, err)
	}
	// Scan a year of fire times (bounded) for the smallest gap.
	start := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	prev := sched.Next(start)
	if prev.IsZero() {
		return fmt.Errorf("cron expression %q never fires", expr)
	}
	for i := 0; i < 2000 && prev.Sub(start) < 366*24*time.Hour; i++ {
		next := sched.Next(prev)
		if next.IsZero() {
			break
		}
		if next.Sub(prev) < MinInterval {
			return fmt.Errorf("cron expression %q fires more often than every %s", expr, MinInterval)
		}
		prev = next
	}
	return nil
}

// Create persists a new routine, enabled by default, and returns it.
func (s *Store) Create(name, cronExpr, prompt, model string) (Routine, error) {
	if err := ValidateCron(cronExpr); err != nil {
		return Routine{}, err
	}
	r := Routine{
		ID:        uuid.NewString(),
		Name:      name,
		CronExpr:  cronExpr,
		Prompt:    prompt,
		Model:     model,
		Enabled:   true,
		CreatedAt: time.Now().UTC(),
	}
	_, err := s.db.Exec(
		`INSERT INTO routines (id, name, cron_expr, prompt, model, enabled, created_at) VALUES (?, ?, ?, ?, ?, 1, ?)`,
		r.ID, r.Name, r.CronExpr, r.Prompt, r.Model, r.CreatedAt.Format(time.RFC3339),
	)
	if err != nil {
		return Routine{}, err
	}
	return r, nil
}

// SetEnabled flips whether a routine is scheduled to run.
func (s *Store) SetEnabled(id string, enabled bool) error {
	v := 0
	if enabled {
		v = 1
	}
	_, err := s.db.Exec(`UPDATE routines SET enabled = ? WHERE id = ?`, v, id)
	return err
}

// Delete removes a routine and its run history.
func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM routines WHERE id = ?`, id)
	return err
}

// RecordRun persists the result of one routine execution.
func (s *Store) RecordRun(run Run) error {
	_, err := s.db.Exec(
		`INSERT INTO routine_runs (id, routine_id, started_at, finished_at, output, error) VALUES (?, ?, ?, ?, ?, ?)`,
		run.ID, run.RoutineID, run.StartedAt.Format(time.RFC3339), run.FinishedAt.Format(time.RFC3339), run.Output, run.Error,
	)
	return err
}

// ListRuns returns a routine's past runs, newest first, up to limit (0
// means unlimited).
func (s *Store) ListRuns(routineID string, limit int) ([]Run, error) {
	query := `SELECT id, routine_id, started_at, finished_at, output, error FROM routine_runs WHERE routine_id = ? ORDER BY started_at DESC`
	args := []any{routineID}
	if limit > 0 {
		query += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var run Run
		var startedAt, finishedAt string
		if err := rows.Scan(&run.ID, &run.RoutineID, &startedAt, &finishedAt, &run.Output, &run.Error); err != nil {
			return nil, err
		}
		run.StartedAt, _ = time.Parse(time.RFC3339, startedAt)
		run.FinishedAt, _ = time.Parse(time.RFC3339, finishedAt)
		out = append(out, run)
	}
	return out, rows.Err()
}
