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
	"strings"
	"sync"
	"time"
	"unicode"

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

// ErrBusy is returned when a session is already active: a new request is
// refused rather than silently evicting whoever currently has control.
var ErrBusy = errors.New("another device is already controlling this PC; it must end its session first (or stop it from the PC)")

// ErrNoSession is returned for a token that doesn't name the caller's
// current, unexpired session.
var ErrNoSession = errors.New("no active desktop-control session for this device and token (expired, ended, or never approved)")

// Owner identifies the paired device a session belongs to, as
// authenticated by the daemon (never self-declared by the client).
type Owner struct {
	DeviceID   string
	DeviceName string
}

type session struct {
	token     string
	owner     Owner
	expiresAt time.Time
}

// Status describes the active session, for the PC's own UI.
type Status struct {
	Active     bool      `json:"active"`
	DeviceName string    `json:"device_name,omitempty"`
	ExpiresAt  time.Time `json:"expires_at,omitempty"`
}

// Manager serializes desktop-control sessions: at most one active at a
// time, bound to the device that requested it, each gated by a human
// approval on this PC.
type Manager struct {
	ctrl      Controller
	approvals *approval.Queue

	// Modes, if set, lets the read-only permission mode refuse requests
	// outright; no mode can ever approve one on its own.
	Modes *approval.ModeStore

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

// activeLocked returns the current session, clearing it if expired.
// Callers must hold m.mu.
func (m *Manager) activeLocked() *session {
	if m.active != nil && m.clock().After(m.active.expiresAt) {
		m.active = nil
	}
	return m.active
}

// RequestSession asks a human on this PC to approve remote control by
// owner, blocking until they decide, it expires (approval.DefaultTTL),
// or ctx is cancelled. On approval a fresh token is returned; the same
// owner must present it to Screenshot/Apply/End.
func (m *Manager) RequestSession(ctx context.Context, owner Owner) (string, error) {
	m.mu.Lock()
	busy := m.activeLocked() != nil
	m.mu.Unlock()
	if busy {
		return "", ErrBusy
	}

	if m.Modes != nil {
		if allow, decided := m.Modes.Policy("desktop_control", false); decided && !allow {
			return "", errors.New("desktop control is refused: this PC is in read-only permission mode")
		}
	}

	label := SanitizeLabel(owner.DeviceName)
	req := approval.NewRequest(
		"desktop_control",
		fmt.Sprintf("Paired device %q wants FULL CONTROL of this PC (screen, mouse, keyboard)", label),
		fmt.Sprintf("grants: live screen capture, mouse move/click/scroll, keyboard input\nduration: %s, then a new approval is required\ndevice: %q (id %s)", sessionTTL, label, owner.DeviceID),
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
	defer m.mu.Unlock()
	if m.activeLocked() != nil {
		return "", ErrBusy
	}
	m.active = &session{token: token, owner: owner, expiresAt: m.clock().Add(sessionTTL)}
	return token, nil
}

// validate reports whether token names owner's current, unexpired
// session.
func (m *Manager) validate(owner Owner, token string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.activeLocked()
	return s != nil && s.token == token && s.owner.DeviceID == owner.DeviceID
}

// End terminates owner's session early if token still names it. Ending
// an already-gone/mismatched session is a no-op.
func (m *Manager) End(owner Owner, token string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s := m.activeLocked(); s != nil && s.token == token && s.owner.DeviceID == owner.DeviceID {
		m.active = nil
	}
}

// Stop ends whatever session is active, for the PC's own kill switch.
func (m *Manager) Stop() {
	m.mu.Lock()
	m.active = nil
	m.mu.Unlock()
}

// EndForDevice ends deviceID's session, if it has one (e.g. on revoke).
func (m *Manager) EndForDevice(deviceID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active != nil && m.active.owner.DeviceID == deviceID {
		m.active = nil
	}
}

// Status reports the active session, if any.
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.activeLocked()
	if s == nil {
		return Status{}
	}
	return Status{Active: true, DeviceName: SanitizeLabel(s.owner.DeviceName), ExpiresAt: s.expiresAt}
}

// Screenshot returns the current screen, for owner's active session only.
func (m *Manager) Screenshot(owner Owner, token string) ([]byte, error) {
	if !m.validate(owner, token) {
		return nil, ErrNoSession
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

// Apply validates owner's session and relays in to the Controller.
func (m *Manager) Apply(owner Owner, token string, in Input) error {
	if !m.validate(owner, token) {
		return ErrNoSession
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

// SanitizeLabel makes a device name safe to show in an approval prompt:
// control, bidi-override and zero-width characters are dropped, it is
// capped at 40 characters, and an empty result becomes a neutral label.
func SanitizeLabel(name string) string {
	var b strings.Builder
	n := 0
	for _, r := range name {
		if n >= 40 {
			b.WriteString("…")
			break
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			continue
		}
		b.WriteRune(r)
		n++
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		return "unnamed device"
	}
	return out
}
