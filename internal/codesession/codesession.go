// Package codesession implements Runyx Code sessions: long-lived coding
// conversations between a local model and one project folder on this PC,
// driven by a small tool-calling loop (list, read, write, run). A session
// lives in the daemon, so it can be started from the PC and followed or
// steered from a paired phone, which is the whole point of the package.
//
// Security model, unchanged from the rest of Runyx:
//   - every project is a folder under the configured agent work dir, and
//     every path a tool touches is resolved (symlinks included) and must
//     stay inside that project; .git is never touched directly;
//   - shell commands go through internal/agent (policy, snapshot, diff,
//     audit, secret redaction) and file writes through the same approval
//     queue, so nothing irreversible happens without a human decision
//     (or the PC owner's permission mode: in Auto, internal/automode lets
//     read-only commands and ordinary project writes through, refuses
//     destructive ones and asks a second model about the rest; bypass
//     allows any command);
//   - a risky command (inline interpreter code, see agent.RiskOf) can only
//     be approved from the PC, never from a paired device.
package codesession

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/furaxdev/runyx/internal/agent"
	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/automode"
	"github.com/furaxdev/runyx/internal/tools"
)

// Status is where a session currently is.
type Status string

const (
	StatusRunning Status = "running" // the model is working
	StatusWaiting Status = "waiting" // blocked on a human approval ("Vous attend")
	StatusIdle    Status = "idle"    // turn finished, waiting for the next message
	StatusError   Status = "error"   // last turn failed
)

// Mascot states, as in the Runyx Code plan: thinking while the model
// call is in flight, working while a tool runs, waiting on a human
// approval, done for a moment after the turn, error when it failed.
const (
	MascotIdle     = "idle"
	MascotThinking = "thinking"
	MascotWorking  = "working"
	MascotWaiting  = "waiting"
	MascotDone     = "done"
	MascotError    = "error"
)

// DoneFor is how long clients show "done" before going back to idle.
const DoneFor = 4 * time.Second

// Event kinds shown to UIs.
const (
	KindUser      = "user"
	KindAssistant = "assistant"
	KindTool      = "tool"
	KindApproval  = "approval"
	KindError     = "error"
)

// Limits that keep a session (and the file it is saved to) bounded.
const (
	maxEvents       = 1000
	maxModelHistory = 60
	maxToolOutput   = 16 << 10
	maxReadFile     = 256 << 10
	maxWriteFile    = 1 << 20
	maxSteps        = 25
	maxTitle        = 60
	turnTimeout     = 30 * time.Minute
)

// Event is one line of a session's visible transcript.
type Event struct {
	Seq  int       `json:"seq"`
	Kind string    `json:"kind"`
	Text string    `json:"text"`
	At   time.Time `json:"at"`
	Tool string    `json:"tool,omitempty"`
	// Approval fields (Kind == "approval").
	ApprovalID   string `json:"approval_id,omitempty"`
	ApprovalHash string `json:"approval_hash,omitempty"`
	Detail       string `json:"detail,omitempty"`
	// NeedsPC marks a request a paired device may not approve.
	NeedsPC bool `json:"needs_pc,omitempty"`
	// Decision is "", "allowed", "denied" or "expired".
	Decision string `json:"decision,omitempty"`
}

// Message is one OpenAI-shaped chat message of the model's own history.
type Message struct {
	Role       string           `json:"role"`
	Content    string           `json:"content"`
	ToolCalls  []tools.ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string           `json:"tool_call_id,omitempty"`
}

// Session is one coding conversation.
type Session struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Project   string    `json:"project"` // name relative to the root ("" = the root itself)
	Model     string    `json:"model"`
	Status    Status    `json:"status"`
	Pinned    bool      `json:"pinned"`
	Origin    string    `json:"origin"` // "pc" or the paired device's name
	Preview   string    `json:"preview"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Version grows on every change (new event, status, decision, pin),
	// so a client can long-poll for "anything newer than what I have".
	Version int `json:"version"`
	// Mascot is what the mascot shows for this session (see Mascot*
	// consts); MascotTool names the tool while it is "working", and
	// MascotSince is when the mascot last changed (clients turn "done"
	// back into "idle" after DoneFor).
	Mascot      string    `json:"mascot"`
	MascotTool  string    `json:"mascot_tool,omitempty"`
	MascotSince time.Time `json:"mascot_since"`
	Events      []Event   `json:"events,omitempty"`

	History []Message `json:"history,omitempty"`
	nextSeq int
}

// Summary is a Session without its transcript, for list views.
func (s *Session) Summary() Session {
	c := *s
	c.Events, c.History = nil, nil
	return c
}

// ChatFunc sends one chat completion with tools and returns the
// assistant's reply message.
type ChatFunc func(ctx context.Context, model string, msgs []Message, defs []tools.Def) (Message, error)

// Manager owns every session.
type Manager struct {
	// Root is the agent work dir; every project is Root or a folder in it.
	Root string
	// DataDir holds code_sessions.json and the agent's snapshots/audit.
	DataDir   string
	Chat      ChatFunc
	Approvals *approval.Queue
	Modes     *approval.ModeStore
	// AutoRules is the PC owner's [auto_mode] guidance for the Auto
	// classifier (config.toml only, never a project file).
	AutoRules automode.Rules

	mu       sync.Mutex
	breakers map[string]*automode.Breaker
	sessions map[string]*Session
	cancels  map[string]context.CancelFunc
	// changed is closed and replaced whenever any session changes, so
	// long-polling readers wake up.
	changed chan struct{}
}

// ErrBusy is returned when a message is sent while a turn still runs.
var ErrBusy = errors.New("this session is still working; wait for it or stop it first")

// ErrNotFound is returned for an unknown session id.
var ErrNotFound = errors.New("no such code session")

// Open loads saved sessions. Sessions that were mid-turn when the daemon
// stopped are marked as interrupted.
func Open(root, dataDir string, chat ChatFunc, q *approval.Queue, modes *approval.ModeStore) (*Manager, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	m := &Manager{
		Root: absRoot, DataDir: dataDir, Chat: chat, Approvals: q, Modes: modes,
		sessions: map[string]*Session{}, cancels: map[string]context.CancelFunc{},
		breakers: map[string]*automode.Breaker{},
		changed:  make(chan struct{}),
	}
	data, err := os.ReadFile(m.path())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(data) > 0 {
		var saved []*Session
		if err := json.Unmarshal(data, &saved); err != nil {
			return nil, fmt.Errorf("read %s: %w", m.path(), err)
		}
		for _, s := range saved {
			for _, e := range s.Events {
				if e.Seq >= s.nextSeq {
					s.nextSeq = e.Seq + 1
				}
			}
			switch s.Mascot {
			case MascotThinking, MascotWorking, MascotWaiting, "":
				s.Mascot, s.MascotTool = MascotIdle, ""
			}
			if s.Status == StatusRunning || s.Status == StatusWaiting {
				s.Status = StatusIdle
				for i := range s.Events {
					if s.Events[i].Kind == KindApproval && s.Events[i].Decision == "" {
						s.Events[i].Decision = "expired"
					}
				}
				m.appendLocked(s, Event{Kind: KindError, Text: "Interrompue : Runyx a redémarré pendant le tour."})
			}
			m.sessions[s.ID] = s
		}
	}
	return m, nil
}

func (m *Manager) path() string { return filepath.Join(m.DataDir, "code_sessions.json") }

// saveLocked writes every session to disk (0600). Callers hold m.mu.
func (m *Manager) saveLocked() {
	list := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		list = append(list, s)
	}
	data, err := json.Marshal(list)
	if err != nil {
		return
	}
	tmp := m.path() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, m.path())
}

func (m *Manager) notifyLocked() {
	close(m.changed)
	m.changed = make(chan struct{})
}

// appendLocked adds an event, bumps the session and saves. Callers hold m.mu.
func (m *Manager) appendLocked(s *Session, e Event) Event {
	e.Seq = s.nextSeq
	s.nextSeq++
	if e.At.IsZero() {
		e.At = time.Now().UTC()
	}
	s.Events = append(s.Events, e)
	if len(s.Events) > maxEvents {
		s.Events = s.Events[len(s.Events)-maxEvents:]
	}
	if e.Kind == KindUser || e.Kind == KindAssistant || e.Kind == KindApproval || e.Kind == KindError {
		s.Preview = truncate(oneLine(e.Text), 140)
	}
	s.UpdatedAt = e.At
	s.Version++
	m.saveLocked()
	m.notifyLocked()
	return e
}

func (m *Manager) setMascot(id, state, tool string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok {
		if s.Mascot == state && s.MascotTool == tool {
			return
		}
		s.Mascot, s.MascotTool, s.MascotSince = state, tool, time.Now().UTC()
		s.Version++
		m.saveLocked()
		m.notifyLocked()
	}
}

func (m *Manager) setStatus(id string, st Status) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok {
		s.Status = st
		s.UpdatedAt = time.Now().UTC()
		s.Version++
		m.saveLocked()
		m.notifyLocked()
	}
}

func (m *Manager) emit(id string, e Event) Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.sessions[id]; ok {
		return m.appendLocked(s, e)
	}
	return e
}

// Projects lists the folders a session may work in: the root itself
// ("") and its non-hidden direct subfolders.
func (m *Manager) Projects() ([]string, error) {
	entries, err := os.ReadDir(m.Root)
	if err != nil {
		return nil, err
	}
	out := []string{""}
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, e.Name())
		}
		if len(out) > 200 {
			break
		}
	}
	return out, nil
}

// projectDir validates a project name and returns its absolute folder.
func (m *Manager) projectDir(project string) (string, error) {
	if project == "" {
		return m.Root, nil
	}
	if project != filepath.Base(project) || project == "." || project == ".." || strings.HasPrefix(project, ".") || strings.ContainsAny(project, `/\`) {
		return "", fmt.Errorf("invalid project name %q", project)
	}
	dir := filepath.Join(m.Root, project)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("project %q does not exist under %s", project, m.Root)
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	rootReal, err := filepath.EvalSymlinks(m.Root)
	if err != nil {
		return "", err
	}
	if !within(rootReal, real) {
		return "", fmt.Errorf("project %q points outside %s", project, m.Root)
	}
	return real, nil
}

// List returns every session (without transcripts), pinned first, then
// most recently updated first.
func (m *Manager) List() []Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s.Summary())
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Pinned != out[j].Pinned {
			return out[i].Pinned
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// Get returns a session with the events whose Seq is >= after.
func (m *Manager) Get(id string, after int) (Session, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Session{}, ErrNotFound
	}
	c := s.Summary()
	for _, e := range s.Events {
		if e.Seq >= after {
			c.Events = append(c.Events, e)
		}
	}
	return c, nil
}

// Wait blocks until any session changes, ctx ends, or timeout passes.
func (m *Manager) Wait(ctx context.Context, timeout time.Duration) {
	m.mu.Lock()
	ch := m.changed
	m.mu.Unlock()
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case <-ch:
	case <-ctx.Done():
	case <-t.C:
	}
}

// Create starts a new session in project with a first message.
func (m *Manager) Create(project, model, prompt, origin string) (Session, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" || strings.TrimSpace(model) == "" {
		return Session{}, errors.New("a model and a first message are required")
	}
	if _, err := m.projectDir(project); err != nil {
		return Session{}, err
	}
	now := time.Now().UTC()
	s := &Session{
		ID: newID(), Title: truncate(oneLine(prompt), maxTitle), Project: project, Model: model,
		Status: StatusIdle, Origin: origin, CreatedAt: now, UpdatedAt: now,
		Mascot: MascotIdle, MascotSince: now,
	}
	m.mu.Lock()
	m.sessions[s.ID] = s
	m.mu.Unlock()
	if err := m.Send(s.ID, prompt); err != nil {
		return Session{}, err
	}
	return m.Get(s.ID, 0)
}

// Send adds a user message and starts a turn.
func (m *Manager) Send(id, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("empty message")
	}
	m.mu.Lock()
	s, ok := m.sessions[id]
	if !ok {
		m.mu.Unlock()
		return ErrNotFound
	}
	if _, busy := m.cancels[id]; busy {
		m.mu.Unlock()
		return ErrBusy
	}
	ctx, cancel := context.WithTimeout(context.Background(), turnTimeout)
	m.cancels[id] = cancel
	s.Status = StatusRunning
	s.History = append(s.History, Message{Role: "user", Content: text})
	m.appendLocked(s, Event{Kind: KindUser, Text: text})
	m.mu.Unlock()

	go m.turn(ctx, id)
	return nil
}

// Stop cancels a running turn (pending approvals are denied).
func (m *Manager) Stop(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[id]; !ok {
		return ErrNotFound
	}
	if cancel, ok := m.cancels[id]; ok {
		cancel()
	}
	return nil
}

// SetPinned pins or unpins a session.
func (m *Manager) SetPinned(id string, pinned bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return ErrNotFound
	}
	s.Pinned = pinned
	s.Version++
	m.saveLocked()
	m.notifyLocked()
	return nil
}

// Delete stops and removes a session.
func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.sessions[id]; !ok {
		return ErrNotFound
	}
	if cancel, ok := m.cancels[id]; ok {
		cancel()
	}
	delete(m.sessions, id)
	m.saveLocked()
	m.notifyLocked()
	return nil
}

// PendingApproval returns the undecided approval event id of session id,
// for the API to check that a device decides only its own session's
// requests and never one marked NeedsPC.
func (m *Manager) PendingApproval(id, approvalID string) (Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return Event{}, ErrNotFound
	}
	for _, e := range s.Events {
		if e.Kind == KindApproval && e.ApprovalID == approvalID && e.Decision == "" {
			return e, nil
		}
	}
	return Event{}, errors.New("no pending approval with that id in this session")
}

func (m *Manager) setDecision(id, approvalID, decision string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.sessions[id]
	if !ok {
		return
	}
	for i := range s.Events {
		if s.Events[i].ApprovalID == approvalID {
			s.Events[i].Decision = decision
		}
	}
	s.UpdatedAt = time.Now().UTC()
	s.Version++
	m.saveLocked()
	m.notifyLocked()
}

const systemPrompt = `You are Runyx Code, a coding agent working inside one project folder on the user's own computer.
Use the tools to inspect and change the project: list_dir, read_file, write_file, run_command.
Paths are relative to the project folder. Writes and commands may wait for the user's approval or be refused by Runyx's safety checks; if one is refused, do not retry it the same way or try to get around the refusal: find a safer way, or explain and ask.
run_command runs one program with arguments directly (no shell: no pipes, redirections or &&).
Keep answers short. Reply in the language the user writes in.`

// turn runs the tool-calling loop until the model answers without tools.
func (m *Manager) turn(ctx context.Context, id string) {
	defer func() {
		m.mu.Lock()
		if cancel, ok := m.cancels[id]; ok {
			cancel()
			delete(m.cancels, id)
		}
		m.mu.Unlock()
	}()

	m.mu.Lock()
	s, ok := m.sessions[id]
	if !ok {
		m.mu.Unlock()
		return
	}
	model, project := s.Model, s.Project
	m.mu.Unlock()

	dir, err := m.projectDir(project)
	if err != nil {
		m.fail(id, err)
		return
	}
	ag := agent.New(agent.Policy{WorkDir: dir}, m.approver(id))
	ag.AuditLogDir = m.DataDir
	ag.SnapshotDir = filepath.Join(m.DataDir, "code_snapshots")
	reg := m.registry(id, dir, model, ag)

	for step := 0; step < maxSteps; step++ {
		m.mu.Lock()
		history := trimHistory(append([]Message(nil), s.History...))
		m.mu.Unlock()

		msgs := append([]Message{{Role: "system", Content: systemPrompt + "\nProject folder: " + dir}}, history...)
		m.setMascot(id, MascotThinking, "")
		reply, err := m.Chat(ctx, model, msgs, reg.Defs())
		if err != nil {
			if ctx.Err() != nil {
				m.stopped(id)
			} else {
				m.fail(id, err)
			}
			return
		}
		reply.Role = "assistant"
		m.mu.Lock()
		s.History = append(s.History, reply)
		m.mu.Unlock()
		if strings.TrimSpace(reply.Content) != "" {
			m.emit(id, Event{Kind: KindAssistant, Text: reply.Content})
		}
		if len(reply.ToolCalls) == 0 {
			m.setMascot(id, MascotDone, "")
			m.setStatus(id, StatusIdle)
			return
		}
		for _, call := range reply.ToolCalls {
			m.emit(id, Event{Kind: KindTool, Tool: call.Function.Name, Text: describeCall(call)})
			m.setMascot(id, MascotWorking, call.Function.Name)
			results := reg.Dispatch(ctx, []tools.ToolCall{call})
			out := truncate(results[0].Content, maxToolOutput)
			m.mu.Lock()
			s.History = append(s.History, Message{Role: "tool", ToolCallID: call.ID, Content: out})
			m.mu.Unlock()
			if ctx.Err() != nil {
				m.stopped(id)
				return
			}
		}
	}
	m.fail(id, fmt.Errorf("stopped after %d tool steps; send a message to continue", maxSteps))
}

func (m *Manager) fail(id string, err error) {
	m.emit(id, Event{Kind: KindError, Text: err.Error()})
	m.setMascot(id, MascotError, "")
	m.setStatus(id, StatusError)
}

// stopped ends a turn the user stopped: not an error for the mascot.
func (m *Manager) stopped(id string) {
	m.emit(id, Event{Kind: KindError, Text: "arrêtée"})
	m.setMascot(id, MascotIdle, "")
	m.setStatus(id, StatusError)
}

// askHuman submits an approval tied to session id and blocks until it
// is decided, expires, or the turn is stopped.
func (m *Manager) askHuman(ctx context.Context, id, kind, summary, detail string, needsPC bool) bool {
	req := approval.NewRequest(kind, summary, detail)
	m.emit(id, Event{Kind: KindApproval, Text: summary, ApprovalID: req.ID, ApprovalHash: req.Hash, Detail: detail, NeedsPC: needsPC})
	m.setStatus(id, StatusWaiting)
	m.setMascot(id, MascotWaiting, kind)
	decision, err := m.Approvals.Submit(ctx, req)
	m.setStatus(id, StatusRunning)
	m.setMascot(id, MascotWorking, kind)
	switch {
	case err == nil && decision.Allow:
		m.setDecision(id, req.ID, "allowed")
		return true
	case err == nil:
		m.setDecision(id, req.ID, "denied")
	default:
		m.setDecision(id, req.ID, "expired")
	}
	return false
}

// approver bridges agent.ApprovalFunc to the queue, honouring the PC
// owner's permission mode exactly like the daemon's own adapter.
func (m *Manager) approver(id string) agent.ApprovalFunc {
	return func(ctx context.Context, req agent.Request) (bool, agent.ApprovalScope) {
		if autoAllowed(ctx) {
			return true, agent.ApprovalOnce
		}
		auto := m.autoOn()
		if m.Modes != nil && !auto {
			if allow, decided := m.Modes.Policy("command", agent.IsReadOnly(req.Command, req.Args)); decided {
				if allow {
					return true, agent.ApprovalOnce
				}
				return false, agent.ApprovalDenied
			}
		}
		if m.Approvals == nil {
			return false, agent.ApprovalDenied
		}
		args := make([]string, len(req.Args))
		for i, a := range req.Args {
			args[i] = fmt.Sprintf("%q", a)
		}
		detail := fmt.Sprintf("command: %q\nargs: [%s]\nworkdir: %q\nreason: %q", req.Command, strings.Join(args, ", "), req.WorkDir, req.Reason)
		if req.Risky {
			detail = fmt.Sprintf("RISK: %q\n", req.RiskReason) + detail
		}
		if m.askHuman(ctx, id, "command", req.String(), detail, req.Risky) {
			if auto {
				m.breaker(id).HumanApproved()
			}
			return true, agent.ApprovalOnce
		}
		return false, agent.ApprovalDenied
	}
}

// registry builds the four tools for one turn.
func (m *Manager) registry(id, dir, model string, ag *agent.Agent) *tools.Registry {
	reg := tools.NewRegistry()
	pathParam := map[string]any{"type": "string", "description": "Path relative to the project folder"}

	reg.Register(tools.FunctionSpec{
		Name: "list_dir", Description: "List a folder of the project",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"path": pathParam}},
	}, func(_ context.Context, raw json.RawMessage) (string, error) {
		var a struct{ Path string }
		_ = json.Unmarshal(raw, &a)
		p, err := resolveIn(dir, a.Path)
		if err != nil {
			return "", err
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return "", err
		}
		var b strings.Builder
		for i, e := range entries {
			if i >= 500 {
				b.WriteString("…\n")
				break
			}
			if e.Name() == ".git" {
				continue
			}
			b.WriteString(e.Name())
			if e.IsDir() {
				b.WriteString("/")
			}
			b.WriteString("\n")
		}
		return b.String(), nil
	})

	reg.Register(tools.FunctionSpec{
		Name: "read_file", Description: "Read a text file of the project",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{"path": pathParam}, "required": []string{"path"}},
	}, func(_ context.Context, raw json.RawMessage) (string, error) {
		var a struct{ Path string }
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", err
		}
		p, err := resolveIn(dir, a.Path)
		if err != nil {
			return "", err
		}
		return readRedacted(p, maxReadFile)
	})

	reg.Register(tools.FunctionSpec{
		Name: "write_file", Description: "Create or overwrite a file of the project with the full new content (asks the user first)",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"path": pathParam, "content": map[string]any{"type": "string"},
		}, "required": []string{"path", "content"}},
	}, func(ctx context.Context, raw json.RawMessage) (string, error) {
		var a struct{ Path, Content string }
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", err
		}
		if len(a.Content) > maxWriteFile {
			return "", errors.New("content too large (1 MiB max)")
		}
		p, err := resolveIn(dir, a.Path)
		if err != nil {
			return "", err
		}
		rel, _ := filepath.Rel(dir, p)
		detail := fmt.Sprintf("path: %q\nbytes: %d\n---\n%s", rel, len(a.Content), a.Content)
		if m.Modes != nil {
			if allow, decided := m.Modes.Policy("write_file", false); decided && !allow {
				return "", errors.New("refused by the PC's permission mode (plan)")
			}
		}
		auto := m.autoOn()
		approved := false
		if auto {
			res := m.autoDecide(ctx, id, dir, model, automode.Input{Action: automode.Action{Tool: "write_file", Path: filepath.ToSlash(rel), Content: a.Content}})
			switch res.Outcome {
			case automode.Allow:
				approved = true
			case automode.Refuse:
				return "", refusalError(res.Refusal)
			}
		}
		if !approved {
			if m.Approvals == nil || !m.askHuman(ctx, id, "write_file", "écrire "+rel, detail, false) {
				return "", errors.New("the user refused this write")
			}
			if auto {
				m.breaker(id).HumanApproved()
			}
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(p, []byte(a.Content), 0o644); err != nil {
			return "", err
		}
		return fmt.Sprintf("wrote %d bytes to %s", len(a.Content), rel), nil
	})

	reg.Register(tools.FunctionSpec{
		Name: "run_command", Description: "Run one program in the project folder, without a shell (asks the user unless it is read-only and the PC allows that)",
		Parameters: map[string]any{"type": "object", "properties": map[string]any{
			"command": map[string]any{"type": "string"},
			"args":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
			"reason":  map[string]any{"type": "string", "description": "Why, shown to the user"},
		}, "required": []string{"command"}},
	}, func(ctx context.Context, raw json.RawMessage) (string, error) {
		var a struct {
			Command string
			Args    []string
			Reason  string
		}
		if err := json.Unmarshal(raw, &a); err != nil {
			return "", err
		}
		if m.autoOn() {
			// A command the policy refuses anyway skips Auto and fails
			// (with its audit line) in ag.Execute below.
			req := agent.Request{Command: a.Command, Args: a.Args, WorkDir: dir, Reason: a.Reason}
			if ag.Policy.Validate(req) == nil {
				res := m.autoDecide(ctx, id, dir, model, automode.Input{
					Action:   automode.Action{Tool: "run_command", Command: a.Command, Args: a.Args},
					ReadOnly: agent.IsReadOnly(a.Command, a.Args),
					Risky:    agent.RiskOf(req) != "",
				})
				switch res.Outcome {
				case automode.Allow:
					ctx = withAutoAllowed(ctx)
				case automode.Refuse:
					return "", refusalError(res.Refusal)
				}
			}
		}
		res, err := ag.Execute(ctx, a.Command, a.Args, a.Reason)
		if err != nil {
			return "", err
		}
		out := fmt.Sprintf("exit code: %d\n", res.ExitCode)
		if res.Stdout != "" {
			out += "stdout:\n" + res.Stdout + "\n"
		}
		if res.Stderr != "" {
			out += "stderr:\n" + res.Stderr + "\n"
		}
		if res.Diff != "" {
			out += "files changed:\n" + res.Diff
		}
		return out, nil
	})
	return reg
}

func describeCall(c tools.ToolCall) string {
	var a map[string]any
	_ = json.Unmarshal([]byte(c.Function.Arguments), &a)
	switch c.Function.Name {
	case "list_dir", "read_file", "write_file":
		p, _ := a["path"].(string)
		if p == "" {
			p = "."
		}
		return p
	case "run_command":
		cmd, _ := a["command"].(string)
		if args, ok := a["args"].([]any); ok {
			for _, x := range args {
				cmd += " " + fmt.Sprint(x)
			}
		}
		return truncate(cmd, 200)
	}
	return truncate(c.Function.Arguments, 200)
}

// trimHistory keeps the last maxModelHistory messages without starting
// on an orphan tool result.
func trimHistory(h []Message) []Message {
	if len(h) <= maxModelHistory {
		return h
	}
	h = h[len(h)-maxModelHistory:]
	for len(h) > 0 && h[0].Role == "tool" {
		h = h[1:]
	}
	return h
}

func newID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return "cs_" + hex.EncodeToString(b)
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
