package approval

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Mode is the PC owner's standing policy for approval requests, like
// Claude Code's permission modes. It can only ever make things stricter
// than "ask" for any kind outside autoAllowable, and is changed only from the PC
// itself (see internal/api's permission-mode route).
type Mode string

const (
	// ModeAsk queues every request for a human (the default).
	ModeAsk Mode = "ask"
	// ModePlan ("read-only") refuses every request automatically.
	ModePlan Mode = "plan"
	// ModeAuto allows shell commands classified as read-only and asks
	// for everything else.
	ModeAuto Mode = "auto"
	// ModeBypass allows every shell command. It lasts bypassTTL, is never
	// persisted, and still asks for every kind outside autoAllowable.
	ModeBypass Mode = "bypass"
)

const bypassTTL = time.Hour

// autoAllowable lists the only kinds a mode may ever approve on its own.
// Everything else -- Desktop Control, undo, pairing, and any kind this
// package doesn't know -- always waits for a human on the PC (ModePlan
// may still refuse them automatically).
var autoAllowable = map[string]bool{"command": true}

// ValidMode reports whether m is a known mode.
func ValidMode(m Mode) bool {
	switch m {
	case ModeAsk, ModePlan, ModeAuto, ModeBypass:
		return true
	}
	return false
}

// ModeState is the effective mode as reported to UIs.
type ModeState struct {
	Mode        Mode      `json:"mode"`
	BypassUntil time.Time `json:"bypass_until,omitempty"`
}

// ModeStore holds the current Mode, persisted (except bypass) to
// permissions.json in the data dir with 0600 permissions.
type ModeStore struct {
	path string

	mu          sync.Mutex
	mode        Mode
	bypassUntil time.Time

	now func() time.Time
}

type modeFile struct {
	Mode Mode `json:"mode"`
}

// OpenModeStore loads the persisted mode from dataDir, defaulting to
// ModeAsk if none was saved or the file holds anything unexpected.
func OpenModeStore(dataDir string) (*ModeStore, error) {
	s := &ModeStore{path: filepath.Join(dataDir, "permissions.json"), mode: ModeAsk}
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read permission mode: %w", err)
	}
	var f modeFile
	if json.Unmarshal(data, &f) == nil && ValidMode(f.Mode) && f.Mode != ModeBypass {
		s.mode = f.Mode
	}
	return s, nil
}

func (s *ModeStore) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now()
}

// effectiveLocked returns the current mode, dropping an expired bypass
// back to ask. Callers must hold s.mu.
func (s *ModeStore) effectiveLocked() Mode {
	if s.mode == ModeBypass && !s.clock().Before(s.bypassUntil) {
		s.mode = ModeAsk
		s.bypassUntil = time.Time{}
	}
	return s.mode
}

// Get reports the effective mode.
func (s *ModeStore) Get() ModeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := s.effectiveLocked()
	st := ModeState{Mode: m}
	if m == ModeBypass {
		st.BypassUntil = s.bypassUntil
	}
	return st
}

// Set changes the mode. Bypass starts its one-hour clock and is kept in
// memory only, so a restart always comes back without it.
func (s *ModeStore) Set(m Mode) error {
	if !ValidMode(m) {
		return fmt.Errorf("unknown permission mode %q", m)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mode = m
	s.bypassUntil = time.Time{}
	persisted := m
	if m == ModeBypass {
		s.bypassUntil = s.clock().Add(bypassTTL)
		persisted = ModeAsk
	}
	data, _ := json.Marshal(modeFile{Mode: persisted})
	if err := os.WriteFile(s.path, data, 0o600); err != nil {
		return fmt.Errorf("save permission mode: %w", err)
	}
	return os.Chmod(s.path, 0o600)
}

// Policy returns the automatic decision for a request of kind under the
// current mode, or decided=false when a human must decide. readOnly says
// whether the caller classified the action as read-only (only consulted
// for shell commands in ModeAuto).
func (s *ModeStore) Policy(kind string, readOnly bool) (allow, decided bool) {
	s.mu.Lock()
	m := s.effectiveLocked()
	s.mu.Unlock()

	if m == ModePlan {
		return false, true
	}
	if !autoAllowable[kind] {
		return false, false
	}
	switch m {
	case ModeBypass:
		return true, true
	case ModeAuto:
		if readOnly {
			return true, true
		}
	}
	return false, false
}
