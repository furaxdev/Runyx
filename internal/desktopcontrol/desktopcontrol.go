// Package desktopcontrol lets a paired device take real control of
// this PC's screen, mouse, and keyboard -- requested directly ("Desktop
// Control... qui permet de contrôler le PC"), explicitly scoped to full
// control (screen + mouse + keyboard, like Claude's own computer use)
// rather than a narrower fixed action set or the shell agent (item 21).
//
// The safety ceiling is a human confirmation on THIS PC before any
// session starts, reusing internal/approval exactly as the shell agent
// and Runyx Code's tool loop already do: RequestSession submits an
// approval.Request and blocks until a human allows it (or it expires,
// or the caller gives up) -- never auto-approved just because a device
// is paired. Once approved, a session is time-boxed (sessionTTL) and
// exclusive: only one phone controls the mouse at a time, and
// re-approval is required once it lapses, rather than a single "yes"
// granting indefinite remote control.
//
// The actual screen capture and input injection are OS-specific (see
// controller_linux.go, controller_windows.go, controller_darwin.go);
// this file only knows the Controller interface, never a concrete
// implementation.
package desktopcontrol

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
)

// ErrUnsupported is returned by a platform's Controller constructor
// when this build has no real screen-capture/input-injection backend
// for the current OS (or, on Linux, no reachable X server -- see
// controller_linux.go's doc comment on Wayland).
var ErrUnsupported = errors.New("desktop control has no backend for this platform/session (see docs/BLOCKED.md)")

// Controller is the per-platform native backend. Every method must be
// safe to call from any goroutine; an implementation serializes
// internally if its underlying OS API requires it.
type Controller interface {
	// Screenshot returns the primary display's current contents,
	// encoded as PNG.
	Screenshot() ([]byte, error)
	// MoveMouse moves the pointer to the given absolute screen
	// coordinates (0,0 is the primary display's top-left corner).
	MoveMouse(x, y int) error
	// Click presses and releases a mouse button ("left", "right", or
	// "middle") at the pointer's current position.
	Click(button string) error
	// Scroll sends a scroll-wheel event; positive dy scrolls up.
	Scroll(dy int) error
	// TypeText types literal text, rune by rune.
	TypeText(text string) error
	// PressKey presses and releases one named key: "enter", "escape",
	// "tab", "backspace", "space", "up", "down", "left", or "right".
	PressKey(key string) error
}

// NewController constructs this build's real Controller, or returns
// ErrUnsupported if none is available (see the platform-specific
// newPlatformController each controller_*.go file provides).
func NewController() (Controller, error) {
	return newPlatformController()
}

// sessionTTL bounds how long one approval covers: long enough for a
// real remote-control session to be useful, short enough that an
// approval given once doesn't quietly turn into "forever" -- the
// phone must ask again (and the PC's human must confirm again) once it
// lapses.
const sessionTTL = 15 * time.Minute

type session struct {
	token     string
	expiresAt time.Time
}

// Manager serializes desktop-control sessions: at most one active at a
// time (two phones fighting over one mouse cursor is strictly worse
// than a clear "already in use" error), each gated by a human
// approval on this PC.
type Manager struct {
	ctrl      Controller
	approvals *approval.Queue

	mu     sync.Mutex
	active *session

	// now is overridable in tests; nil means time.Now.
	now func() time.Time
}

// NewManager returns a Manager backed by ctrl (nil-safe: a nil ctrl
// means Screenshot/Input calls fail with ErrUnsupported even once a
// session is approved, for a platform/build with no real backend) and
// approvals (must not be nil -- RequestSession has nothing to submit
// to otherwise).
func NewManager(ctrl Controller, approvals *approval.Queue) *Manager {
	return &Manager{ctrl: ctrl, approvals: approvals}
}

func (m *Manager) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

// RequestSession asks a human on this PC to approve remote control by
// requesterLabel (e.g. a phone's name), blocking until they decide, it
// expires (approval.DefaultTTL, 10 minutes), or ctx is cancelled. On
// approval, any prior session is evicted and a fresh token is
// returned; the caller must present it to Screenshot/Input/End.
func (m *Manager) RequestSession(ctx context.Context, requesterLabel string) (string, error) {
	req := approval.NewRequest(
		"desktop_control",
		fmt.Sprintf("%s wants to control this PC's screen, mouse, and keyboard", requesterLabel),
		fmt.Sprintf("requester: %s\ngrants: screen capture, mouse move/click/scroll, keyboard input\nduration: %s, then re-approval is required", requesterLabel, sessionTTL),
	)
	decision, err := m.approvals.Submit(ctx, req)
	if err != nil {
		return "", err
	}
	if !decision.Allow {
		return "", errors.New("desktop control was denied")
	}

	token, err := randomToken()
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.active = &session{token: token, expiresAt: m.clock().Add(sessionTTL)}
	m.mu.Unlock()
	return token, nil
}

// validate reports whether token names the current, unexpired
// session. An expired session is treated as gone (not auto-renewed)
// and is cleared so a stale token can never match again.
func (m *Manager) validate(token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil || m.active.token != token {
		return false
	}
	if m.clock().After(m.active.expiresAt) {
		m.active = nil
		return false
	}
	return true
}

// End terminates token's session early, if it's still the active one.
// Ending an already-gone/mismatched token is a no-op, not an error --
// the caller (e.g. the phone's own "disconnect" button) doesn't need
// to race a just-expired session.
func (m *Manager) End(token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil && m.active.token == token {
		m.active = nil
	}
}

// Screenshot returns the current screen, for an active session only.
func (m *Manager) Screenshot(token string) ([]byte, error) {
	if !m.validate(token) {
		return nil, errors.New("no active desktop-control session for this token (expired, ended, or never approved)")
	}
	if m.ctrl == nil {
		return nil, ErrUnsupported
	}
	return m.ctrl.Screenshot()
}

// Input is one user action from the controlling device. Exactly one of
// the action-specific fields is meaningful, selected by Action.
type Input struct {
	Action string // "move", "click", "scroll", "type", "key"
	X, Y   int    // "move"
	Button string // "click": "left"/"right"/"middle"
	DY     int    // "scroll"
	Text   string // "type"
	Key    string // "key"
}

// Apply validates token's session and relays in to the Controller.
func (m *Manager) Apply(token string, in Input) error {
	if !m.validate(token) {
		return errors.New("no active desktop-control session for this token (expired, ended, or never approved)")
	}
	if m.ctrl == nil {
		return ErrUnsupported
	}
	switch in.Action {
	case "move":
		return m.ctrl.MoveMouse(in.X, in.Y)
	case "click":
		return m.ctrl.Click(in.Button)
	case "scroll":
		return m.ctrl.Scroll(in.DY)
	case "type":
		return m.ctrl.TypeText(in.Text)
	case "key":
		return m.ctrl.PressKey(in.Key)
	default:
		return fmt.Errorf("unknown input action %q", in.Action)
	}
}

func randomToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate session token: %w", err)
	}
	return "dtc-" + hex.EncodeToString(b[:]), nil
}
