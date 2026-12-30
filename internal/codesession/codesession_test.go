package codesession

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/tools"
)

// scripted is a fake model: it plays back one reply per call.
type scripted struct {
	mu      sync.Mutex
	replies []Message
	seen    [][]Message
}

func (s *scripted) chat(_ context.Context, _ string, msgs []Message, _ []tools.Def) (Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, msgs)
	if len(s.replies) == 0 {
		return Message{Role: "assistant", Content: "fini"}, nil
	}
	r := s.replies[0]
	s.replies = s.replies[1:]
	return r, nil
}

func call(name string, args any) Message {
	raw, _ := json.Marshal(args)
	var c tools.ToolCall
	c.ID, c.Type = "call_"+name, "function"
	c.Function.Name, c.Function.Arguments = name, string(raw)
	return Message{Role: "assistant", ToolCalls: []tools.ToolCall{c}}
}

func setup(t *testing.T, replies ...Message) (*Manager, *scripted, string, *approval.Queue, *approval.ModeStore) {
	t.Helper()
	root := t.TempDir()
	data := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	q := approval.NewQueue()
	modes, err := approval.OpenModeStore(data)
	if err != nil {
		t.Fatal(err)
	}
	sc := &scripted{replies: replies}
	m, err := Open(root, data, sc.chat, q, modes)
	if err != nil {
		t.Fatal(err)
	}
	return m, sc, root, q, modes
}

func waitStatus(t *testing.T, m *Manager, id string, want ...Status) Session {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		s, err := m.Get(id, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, w := range want {
			if s.Status == w {
				return s
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	s, _ := m.Get(id, 0)
	t.Fatalf("status = %s, want %v; events: %+v", s.Status, want, s.Events)
	return s
}

func waitPending(t *testing.T, q *approval.Queue) approval.Request {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if l := q.List(); len(l) > 0 {
			return l[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pending approval")
	return approval.Request{}
}

func TestWriteFileWaitsForApprovalThenWrites(t *testing.T) {
	m, _, root, q, _ := setup(t, call("write_file", map[string]string{"path": "hello.txt", "content": "salut"}))
	s, err := m.Create("app", "m", "écris hello.txt", "iPhone")
	if err != nil {
		t.Fatal(err)
	}
	s = waitStatus(t, m, s.ID, StatusWaiting)
	if s.Title != "écris hello.txt" || s.Origin != "iPhone" {
		t.Fatalf("title/origin = %q/%q", s.Title, s.Origin)
	}
	req := waitPending(t, q)
	ev, err := m.PendingApproval(s.ID, req.ID)
	if err != nil || ev.Kind != KindApproval || !strings.Contains(ev.Detail, "salut") {
		t.Fatalf("pending approval = %+v, %v", ev, err)
	}
	if _, err := os.Stat(filepath.Join(root, "app", "hello.txt")); err == nil {
		t.Fatal("file written before approval")
	}
	if err := q.Resolve(req.ID, req.Hash, approval.Decision{Allow: true, Scope: approval.ScopeOnce}); err != nil {
		t.Fatal(err)
	}
	waitStatus(t, m, s.ID, StatusIdle)
	data, err := os.ReadFile(filepath.Join(root, "app", "hello.txt"))
	if err != nil || string(data) != "salut" {
		t.Fatalf("file = %q, %v", data, err)
	}
	got, _ := m.Get(s.ID, 0)
	var decided bool
	for _, e := range got.Events {
		if e.Kind == KindApproval && e.Decision == "allowed" {
			decided = true
		}
	}
	if !decided {
		t.Fatalf("approval event not marked allowed: %+v", got.Events)
	}
}

func TestDeniedWriteDoesNothing(t *testing.T) {
	m, sc, root, q, _ := setup(t, call("write_file", map[string]string{"path": "x.txt", "content": "x"}))
	s, _ := m.Create("app", "m", "go", "pc")
	req := waitPending(t, q)
	_ = q.Resolve(req.ID, req.Hash, approval.Decision{Allow: false, Scope: approval.ScopeDenied})
	waitStatus(t, m, s.ID, StatusIdle)
	if _, err := os.Stat(filepath.Join(root, "app", "x.txt")); err == nil {
		t.Fatal("denied write happened")
	}
	last := sc.seen[len(sc.seen)-1]
	if tool := last[len(last)-1]; tool.Role != "tool" || !strings.Contains(tool.Content, "refused") {
		t.Fatalf("model was not told about the refusal: %+v", tool)
	}
}

func TestPathsCannotEscapeTheProject(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	_ = os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600)
	_ = os.Symlink(outside, filepath.Join(root, "link"))
	for _, p := range []string{"../x", "/etc/passwd", filepath.Join(outside, "secret"), "link/secret", "link/new", ".git/config", "a/../../x"} {
		if _, err := resolveIn(root, p); err == nil {
			t.Errorf("resolveIn(%q) escaped", p)
		}
	}
	for _, p := range []string{"", ".", "a/b.txt", "new/dir/file"} {
		if _, err := resolveIn(root, p); err != nil {
			t.Errorf("resolveIn(%q) = %v", p, err)
		}
	}
}

func TestProjectNamesAreConfined(t *testing.T) {
	m, _, _, _, _ := setup(t)
	for _, p := range []string{"..", "../x", "app/../..", ".hidden", "missing", "/tmp"} {
		if _, err := m.Create(p, "m", "hi", "pc"); err == nil {
			t.Errorf("Create(project %q) accepted", p)
		}
	}
	projects, _ := m.Projects()
	if len(projects) != 2 || projects[0] != "" || projects[1] != "app" {
		t.Fatalf("projects = %q", projects)
	}
}

func TestAutoModeRunsReadOnlyCommandsWithoutAsking(t *testing.T) {
	m, sc, root, q, modes := setup(t, call("run_command", map[string]any{"command": "ls"}))
	_ = os.WriteFile(filepath.Join(root, "app", "visible.txt"), nil, 0o644)
	if err := modes.Set(approval.ModeAuto); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Create("app", "m", "liste", "pc")
	waitStatus(t, m, s.ID, StatusIdle)
	if len(q.List()) != 0 {
		t.Fatal("a read-only command asked in auto mode")
	}
	last := sc.seen[len(sc.seen)-1]
	if tool := last[len(last)-1]; !strings.Contains(tool.Content, "visible.txt") {
		t.Fatalf("ls output = %q", tool.Content)
	}
}

func TestRiskyCommandNeedsPC(t *testing.T) {
	m, _, _, q, _ := setup(t, call("run_command", map[string]any{"command": "python3", "args": []string{"-c", "print(1)"}}))
	s, _ := m.Create("app", "m", "go", "pc")
	req := waitPending(t, q)
	ev, err := m.PendingApproval(s.ID, req.ID)
	if err != nil || !ev.NeedsPC {
		t.Fatalf("risky command not marked needs_pc: %+v %v", ev, err)
	}
	_ = m.Stop(s.ID)
	waitStatus(t, m, s.ID, StatusError)
}

func TestSessionsSurviveRestartAndInterruptedTurnsAreMarked(t *testing.T) {
	m, _, root, q, modes := setup(t, call("write_file", map[string]string{"path": "a", "content": "b"}))
	s, _ := m.Create("app", "m", "go", "pc")
	waitPending(t, q)
	if err := m.SetPinned(s.ID, true); err != nil {
		t.Fatal(err)
	}
	m2, err := Open(root, m.DataDir, nil, approval.NewQueue(), modes)
	if err != nil {
		t.Fatal(err)
	}
	got, err := m2.Get(s.ID, 0)
	if err != nil || !got.Pinned || got.Status != StatusIdle {
		t.Fatalf("reloaded = %+v, %v", got.Summary(), err)
	}
	if last := got.Events[len(got.Events)-1]; last.Kind != KindError {
		t.Fatalf("no interruption event: %+v", last)
	}
	info, _ := os.Stat(filepath.Join(m.DataDir, "code_sessions.json"))
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("sessions file mode = %v", info.Mode().Perm())
	}
	_ = m.Stop(s.ID)
	waitStatus(t, m, s.ID, StatusError)
}

func TestSendWhileBusyIsRefused(t *testing.T) {
	m, _, _, q, _ := setup(t, call("write_file", map[string]string{"path": "a", "content": "b"}))
	s, _ := m.Create("app", "m", "go", "pc")
	waitPending(t, q)
	if err := m.Send(s.ID, "encore"); err != ErrBusy {
		t.Fatalf("Send while busy = %v", err)
	}
	_ = m.Stop(s.ID)
	waitStatus(t, m, s.ID, StatusError)
	if err := m.Send(s.ID, "encore"); err != nil {
		t.Fatalf("Send after stop = %v", err)
	}
	waitStatus(t, m, s.ID, StatusIdle)
}

// The session's mascot is "thinking" during every model call, "waiting"
// on an approval, and "done" once the turn ends.
func TestMascotFollowsTheTurn(t *testing.T) {
	m, _, root, q, _ := setup(t, call("write_file", map[string]string{"path": "a.txt", "content": "x"}))
	var seen []string
	inner := m.Chat
	var mu sync.Mutex
	m.Chat = func(ctx context.Context, model string, msgs []Message, defs []tools.Def) (Message, error) {
		mu.Lock()
		for _, s := range m.List() {
			seen = append(seen, s.Mascot)
		}
		mu.Unlock()
		return inner(ctx, model, msgs, defs)
	}
	s, err := m.Create("app", "m", "go", "pc")
	if err != nil {
		t.Fatal(err)
	}
	req := waitPending(t, q)
	got, _ := m.Get(s.ID, 0)
	if got.Mascot != MascotWaiting || got.MascotTool != "write_file" {
		t.Fatalf("while waiting: mascot = %q/%q", got.Mascot, got.MascotTool)
	}
	_ = q.Resolve(req.ID, req.Hash, approval.Decision{Allow: true, Scope: approval.ScopeOnce})
	got = waitStatus(t, m, s.ID, StatusIdle)
	if got.Mascot != MascotDone {
		t.Fatalf("after the turn: mascot = %q", got.Mascot)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 {
		t.Fatalf("saw %d model calls, want 2", len(seen))
	}
	for _, st := range seen {
		if st != MascotThinking {
			t.Fatalf("mascot during a model call = %q, want thinking", st)
		}
	}
	_ = root
}

func TestStoppedTurnIsNotAnErrorForTheMascot(t *testing.T) {
	m, _, _, q, _ := setup(t, call("write_file", map[string]string{"path": "a", "content": "b"}))
	s, _ := m.Create("app", "m", "go", "pc")
	waitPending(t, q)
	_ = m.Stop(s.ID)
	got := waitStatus(t, m, s.ID, StatusError)
	if got.Mascot != MascotIdle {
		t.Fatalf("mascot after stop = %q", got.Mascot)
	}
}
