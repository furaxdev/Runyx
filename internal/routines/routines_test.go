package routines

import (
	"testing"
	"time"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCreateAndList(t *testing.T) {
	s := newTestStore(t)

	r, err := s.Create("Morning digest", "0 8 * * *", "Summarize my unread messages", "qwen2.5:0.5b")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if r.ID == "" || !r.Enabled {
		t.Fatalf("Create returned unexpected routine: %+v", r)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != r.ID || list[0].Name != "Morning digest" {
		t.Fatalf("List = %+v, want one routine matching %+v", list, r)
	}
}

func TestGet(t *testing.T) {
	s := newTestStore(t)
	created, err := s.Create("Test", "*/5 * * * *", "prompt", "model")
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := s.Get(created.ID)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.Prompt != "prompt" || got.Model != "model" || got.CronExpr != "*/5 * * * *" {
		t.Errorf("Get = %+v, want matching Create input", got)
	}

	if _, err := s.Get("does-not-exist"); err == nil {
		t.Error("Get(nonexistent) = nil error, want an error")
	}
}

func TestSetEnabled(t *testing.T) {
	s := newTestStore(t)
	r, _ := s.Create("Test", "*/5 * * * *", "prompt", "model")

	if err := s.SetEnabled(r.ID, false); err != nil {
		t.Fatalf("SetEnabled(false): %v", err)
	}
	got, _ := s.Get(r.ID)
	if got.Enabled {
		t.Error("expected Enabled=false after SetEnabled(false)")
	}

	if err := s.SetEnabled(r.ID, true); err != nil {
		t.Fatalf("SetEnabled(true): %v", err)
	}
	got, _ = s.Get(r.ID)
	if !got.Enabled {
		t.Error("expected Enabled=true after SetEnabled(true)")
	}
}

func TestDelete(t *testing.T) {
	s := newTestStore(t)
	r, _ := s.Create("Test", "*/5 * * * *", "prompt", "model")

	if err := s.Delete(r.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 0 {
		t.Errorf("List after Delete = %+v, want empty", list)
	}
}

func TestDeleteCascadesRuns(t *testing.T) {
	s := newTestStore(t)
	r, _ := s.Create("Test", "*/5 * * * *", "prompt", "model")
	if err := s.RecordRun(Run{ID: "run-1", RoutineID: r.ID, StartedAt: time.Now(), FinishedAt: time.Now(), Output: "hi"}); err != nil {
		t.Fatalf("RecordRun: %v", err)
	}

	if err := s.Delete(r.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	runs, err := s.ListRuns(r.ID, 0)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 0 {
		t.Errorf("ListRuns after Delete = %+v, want empty (ON DELETE CASCADE)", runs)
	}
}

func TestRecordAndListRuns(t *testing.T) {
	s := newTestStore(t)
	r, _ := s.Create("Test", "*/5 * * * *", "prompt", "model")

	start := time.Now().UTC().Truncate(time.Second)
	run1 := Run{ID: "run-1", RoutineID: r.ID, StartedAt: start, FinishedAt: start.Add(time.Second), Output: "first"}
	run2 := Run{ID: "run-2", RoutineID: r.ID, StartedAt: start.Add(time.Minute), FinishedAt: start.Add(time.Minute + time.Second), Output: "second"}
	if err := s.RecordRun(run1); err != nil {
		t.Fatalf("RecordRun(run1): %v", err)
	}
	if err := s.RecordRun(run2); err != nil {
		t.Fatalf("RecordRun(run2): %v", err)
	}

	runs, err := s.ListRuns(r.ID, 0)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("ListRuns = %d runs, want 2", len(runs))
	}
	// Newest first.
	if runs[0].ID != "run-2" || runs[1].ID != "run-1" {
		t.Errorf("ListRuns order = [%s, %s], want [run-2, run-1]", runs[0].ID, runs[1].ID)
	}
	if runs[0].Output != "second" {
		t.Errorf("runs[0].Output = %q, want %q", runs[0].Output, "second")
	}
}

func TestRecordRunError(t *testing.T) {
	s := newTestStore(t)
	r, _ := s.Create("Test", "*/5 * * * *", "prompt", "model")

	now := time.Now().UTC()
	if err := s.RecordRun(Run{ID: "run-err", RoutineID: r.ID, StartedAt: now, FinishedAt: now, Error: "model not loaded"}); err != nil {
		t.Fatalf("RecordRun: %v", err)
	}
	runs, _ := s.ListRuns(r.ID, 0)
	if len(runs) != 1 || runs[0].Error != "model not loaded" || runs[0].Output != "" {
		t.Errorf("ListRuns = %+v, want one run with the recorded error", runs)
	}
}

func TestListRunsLimit(t *testing.T) {
	s := newTestStore(t)
	r, _ := s.Create("Test", "*/5 * * * *", "prompt", "model")
	base := time.Now().UTC()
	for i := 0; i < 5; i++ {
		t := base.Add(time.Duration(i) * time.Minute)
		if err := s.RecordRun(Run{ID: "run-" + string(rune('a'+i)), RoutineID: r.ID, StartedAt: t, FinishedAt: t}); err != nil {
			panic(err)
		}
	}
	runs, err := s.ListRuns(r.ID, 2)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs) != 2 {
		t.Fatalf("ListRuns with limit=2 returned %d runs", len(runs))
	}
}

func TestValidateCron(t *testing.T) {
	ok := []string{"0 8 * * *", "*/5 * * * *", "0,30 * * * 1-5", "0 0 1 1 *"}
	for _, e := range ok {
		if err := ValidateCron(e); err != nil {
			t.Errorf("ValidateCron(%q) = %v, want nil", e, err)
		}
	}
	bad := []string{
		"@every 1s", "@every 10m", "@hourly", "* * * * * *", "*/10 * * * * *",
		"* * * * *", "*/4 * * * *", "0,1 * * * *", "0-4 3 * * *", "0 0 30 2 *", "not a cron", "",
	}
	for _, e := range bad {
		if err := ValidateCron(e); err == nil {
			t.Errorf("ValidateCron(%q) = nil, want an error", e)
		}
	}
	s := newTestStore(t)
	if _, err := s.Create("Spam", "@every 1s", "p", "m"); err == nil {
		t.Error("Store.Create accepted @every 1s")
	}
}
