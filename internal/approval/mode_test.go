package approval

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestModePolicy(t *testing.T) {
	cases := []struct {
		mode        Mode
		kind        string
		readOnly    bool
		wantAllow   bool
		wantDecided bool
	}{
		{ModeAsk, "command", true, false, false},
		{ModePlan, "command", true, false, true},
		{ModePlan, "desktop_control", false, false, true},
		{ModeAuto, "command", true, true, true},
		{ModeAuto, "command", false, false, false},
		{ModeAuto, "desktop_control", true, false, false},
		{ModeBypass, "command", false, true, true},
		{ModeBypass, "desktop_control", true, false, false},
		{ModeBypass, "undo", true, false, false},
		{ModeBypass, "some_future_kind", true, false, false},
	}
	for _, c := range cases {
		s, err := OpenModeStore(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Set(c.mode); err != nil {
			t.Fatal(err)
		}
		allow, decided := s.Policy(c.kind, c.readOnly)
		if allow != c.wantAllow || decided != c.wantDecided {
			t.Errorf("mode %s kind %s readOnly %v: got (allow %v, decided %v), want (%v, %v)", c.mode, c.kind, c.readOnly, allow, decided, c.wantAllow, c.wantDecided)
		}
	}
}

func TestModePersistenceAndBypassExpiry(t *testing.T) {
	dir := t.TempDir()
	s, _ := OpenModeStore(dir)
	if got := s.Get().Mode; got != ModeAsk {
		t.Fatalf("default mode = %s, want ask", got)
	}
	if err := s.Set(ModeAuto); err != nil {
		t.Fatal(err)
	}
	reopened, _ := OpenModeStore(dir)
	if got := reopened.Get().Mode; got != ModeAuto {
		t.Errorf("after reopen mode = %s, want auto", got)
	}
	if info, err := os.Stat(filepath.Join(dir, "permissions.json")); err == nil && info.Mode().Perm() != 0o600 {
		t.Errorf("permissions.json mode = %v, want 0600", info.Mode().Perm())
	}

	now := time.Now()
	s.now = func() time.Time { return now }
	if err := s.Set(ModeBypass); err != nil {
		t.Fatal(err)
	}
	if got := s.Get().Mode; got != ModeBypass {
		t.Fatalf("mode = %s, want bypass", got)
	}
	reopened, _ = OpenModeStore(dir)
	if got := reopened.Get().Mode; got != ModeAsk {
		t.Errorf("bypass must never be persisted; after reopen mode = %s", got)
	}
	now = now.Add(bypassTTL + time.Second)
	if got := s.Get().Mode; got != ModeAsk {
		t.Errorf("bypass after its TTL = %s, want ask", got)
	}
	if allow, decided := s.Policy("command", false); allow || decided {
		t.Error("expired bypass still auto-allowing commands")
	}
	if err := s.Set("root"); err == nil {
		t.Error("Set with an unknown mode: got nil error")
	}
}
