package desktopcontrol

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
)

// fakeController isn't a mock of what a real OS does -- it's a
// recorder, so these tests can verify Manager's own session/token/TTL
// and approval-binding logic (the part this package actually owns)
// without needing a real display anywhere. The real screen-capture and
// input-injection code is covered separately per platform (see
// controller_linux_test.go's real, non-faked X11 integration test).
type fakeController struct {
	moved    []struct{ x, y int }
	clicked  []string
	scrolled []int
	typed    []string
	pressed  []string
}

func (f *fakeController) Screenshot() ([]byte, error) { return []byte("fake-png"), nil }
func (f *fakeController) MoveMouse(x, y int) error {
	f.moved = append(f.moved, struct{ x, y int }{x, y})
	return nil
}
func (f *fakeController) Click(button string) error {
	f.clicked = append(f.clicked, button)
	return nil
}
func (f *fakeController) Scroll(dy int) error        { f.scrolled = append(f.scrolled, dy); return nil }
func (f *fakeController) TypeText(text string) error { f.typed = append(f.typed, text); return nil }
func (f *fakeController) PressKey(key string) error  { f.pressed = append(f.pressed, key); return nil }

var (
	phoneA = Owner{DeviceID: "dev-a", DeviceName: "Phone A"}
	phoneB = Owner{DeviceID: "dev-b", DeviceName: "Phone B"}
)

func approveNextRequest(t *testing.T, q *approval.Queue, allow bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pending := q.List()
		if len(pending) > 0 {
			req := pending[0]
			if err := q.Resolve(req.ID, req.Hash, approval.Decision{Allow: allow, Scope: approval.ScopeOnce}); err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("no approval request appeared in time")
}

func TestRequestSessionApprovedThenScreenshotAndApply(t *testing.T) {
	q := approval.NewQueue()
	ctrl := &fakeController{}
	m := NewManager(ctrl, q)

	var token string
	var reqErr error
	done := make(chan struct{})
	go func() {
		token, reqErr = m.RequestSession(context.Background(), phoneA)
		close(done)
	}()
	approveNextRequest(t, q, true)
	<-done
	if reqErr != nil {
		t.Fatalf("RequestSession: %v", reqErr)
	}
	if token == "" {
		t.Fatal("RequestSession returned an empty token on approval")
	}

	if _, err := m.Screenshot(phoneA, token); err != nil {
		t.Fatalf("Screenshot with a valid token: %v", err)
	}
	if err := m.Apply(phoneA, token, Input{Action: "move", X: 10, Y: 20}); err != nil {
		t.Fatalf("Apply move: %v", err)
	}
	if err := m.Apply(phoneA, token, Input{Action: "click", Button: "left"}); err != nil {
		t.Fatalf("Apply click: %v", err)
	}
	if err := m.Apply(phoneA, token, Input{Action: "scroll", DY: -3}); err != nil {
		t.Fatalf("Apply scroll: %v", err)
	}
	if err := m.Apply(phoneA, token, Input{Action: "type", Text: "hello"}); err != nil {
		t.Fatalf("Apply type: %v", err)
	}
	if err := m.Apply(phoneA, token, Input{Action: "key", Key: "enter"}); err != nil {
		t.Fatalf("Apply key: %v", err)
	}

	if len(ctrl.moved) != 1 || ctrl.moved[0].x != 10 || ctrl.moved[0].y != 20 {
		t.Errorf("moved = %+v, want one (10,20)", ctrl.moved)
	}
	if len(ctrl.clicked) != 1 || ctrl.clicked[0] != "left" {
		t.Errorf("clicked = %+v, want one \"left\"", ctrl.clicked)
	}
	if len(ctrl.scrolled) != 1 || ctrl.scrolled[0] != -3 {
		t.Errorf("scrolled = %+v, want one -3", ctrl.scrolled)
	}
	if len(ctrl.typed) != 1 || ctrl.typed[0] != "hello" {
		t.Errorf("typed = %+v, want one \"hello\"", ctrl.typed)
	}
	if len(ctrl.pressed) != 1 || ctrl.pressed[0] != "enter" {
		t.Errorf("pressed = %+v, want one \"enter\"", ctrl.pressed)
	}
}

func TestRequestSessionDenied(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)

	done := make(chan struct{})
	var err error
	go func() {
		_, err = m.RequestSession(context.Background(), phoneA)
		close(done)
	}()
	approveNextRequest(t, q, false)
	<-done
	if err == nil {
		t.Fatal("RequestSession after a denial: got nil error, want one")
	}
}

func TestApplyRejectsUnknownOrEndedToken(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)

	if err := m.Apply(phoneA, "not-a-real-token", Input{Action: "move"}); err == nil {
		t.Error("Apply with an unknown token: got nil error, want one")
	}
	if _, err := m.Screenshot(phoneA, "not-a-real-token"); err == nil {
		t.Error("Screenshot with an unknown token: got nil error, want one")
	}

	var token string
	done := make(chan struct{})
	go func() {
		token, _ = m.RequestSession(context.Background(), phoneA)
		close(done)
	}()
	approveNextRequest(t, q, true)
	<-done

	m.End(phoneA, token)
	if err := m.Apply(phoneA, token, Input{Action: "move"}); err == nil {
		t.Error("Apply after End: got nil error, want one")
	}
}

func TestSessionExpiresAfterTTL(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)
	fakeNow := time.Now()
	m.now = func() time.Time { return fakeNow }

	var token string
	done := make(chan struct{})
	go func() {
		token, _ = m.RequestSession(context.Background(), phoneA)
		close(done)
	}()
	approveNextRequest(t, q, true)
	<-done

	if _, err := m.Screenshot(phoneA, token); err != nil {
		t.Fatalf("Screenshot before expiry: %v", err)
	}

	fakeNow = fakeNow.Add(sessionTTL + time.Second)
	if _, err := m.Screenshot(phoneA, token); err == nil {
		t.Error("Screenshot after the session TTL elapsed: got nil error, want one")
	}
}

func TestApplyUnknownAction(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)

	var token string
	done := make(chan struct{})
	go func() {
		token, _ = m.RequestSession(context.Background(), phoneA)
		close(done)
	}()
	approveNextRequest(t, q, true)
	<-done

	if err := m.Apply(phoneA, token, Input{Action: "teleport"}); err == nil {
		t.Error("Apply with an unknown action: got nil error, want one")
	}
}

func startApprovedSession(t *testing.T, m *Manager, q *approval.Queue, o Owner) string {
	t.Helper()
	var token string
	var err error
	done := make(chan struct{})
	go func() {
		token, err = m.RequestSession(context.Background(), o)
		close(done)
	}()
	approveNextRequest(t, q, true)
	<-done
	if err != nil {
		t.Fatalf("RequestSession: %v", err)
	}
	return token
}

func TestSecondRequestRefusedWhileActive(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)
	tokenA := startApprovedSession(t, m, q, phoneA)

	if _, err := m.RequestSession(context.Background(), phoneB); !errors.Is(err, ErrBusy) {
		t.Fatalf("second request while a session is active: err = %v, want ErrBusy (and no approval prompt)", err)
	}
	if len(q.List()) != 0 {
		t.Error("a refused request must not reach the approval queue")
	}
	if err := m.Apply(phoneA, tokenA, Input{Action: "move"}); err != nil {
		t.Errorf("the original session must keep working: %v", err)
	}
}

func TestSessionBoundToDevice(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)
	token := startApprovedSession(t, m, q, phoneA)

	if err := m.Apply(phoneB, token, Input{Action: "move"}); err == nil {
		t.Error("another device presenting phone A's session token: got nil error, want refusal")
	}
	if _, err := m.Screenshot(phoneB, token); err == nil {
		t.Error("another device screenshotting with phone A's token: got nil error, want refusal")
	}
	m.End(phoneB, token)
	if err := m.Apply(phoneA, token, Input{Action: "move"}); err != nil {
		t.Errorf("phone B must not be able to end phone A's session: %v", err)
	}
}

func TestStopAndEndForDevice(t *testing.T) {
	q := approval.NewQueue()
	m := NewManager(&fakeController{}, q)

	token := startApprovedSession(t, m, q, phoneA)
	if st := m.Status(); !st.Active || st.DeviceName != "Phone A" {
		t.Fatalf("Status = %+v, want active for Phone A", st)
	}
	m.Stop()
	if err := m.Apply(phoneA, token, Input{Action: "move"}); err == nil {
		t.Error("Apply after the PC's Stop: got nil error")
	}

	token = startApprovedSession(t, m, q, phoneA)
	m.EndForDevice(phoneA.DeviceID)
	if err := m.Apply(phoneA, token, Input{Action: "move"}); err == nil {
		t.Error("Apply after EndForDevice (device revoked): got nil error")
	}
	if m.Status().Active {
		t.Error("Status still active after EndForDevice")
	}
}

func TestSanitizeLabel(t *testing.T) {
	for in, want := range map[string]string{
		"Furax's phone":          "Furax's phone",
		"evil\nline":             "evilline",
		"a\u202Eexe.txt":         "aexe.txt",
		"":                       "unnamed device",
		"   ":                    "unnamed device",
		strings.Repeat("x", 100): strings.Repeat("x", 40) + "…",
	} {
		if got := SanitizeLabel(in); got != want {
			t.Errorf("SanitizeLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
