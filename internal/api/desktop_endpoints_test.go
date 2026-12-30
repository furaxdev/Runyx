package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/desktopcontrol"
)

// stubController is a recorder, not a mock of real OS behavior -- the
// real per-platform capture/input code is covered in
// internal/desktopcontrol's own tests (including a real X server under
// Xvfb on Linux). This only exercises the HTTP layer: request body
// parsing, token plumbing, and status codes.
type stubController struct{ moved []struct{ x, y int } }

func (s *stubController) Screenshot() ([]byte, error) { return []byte{0x89, 'P', 'N', 'G'}, nil }
func (s *stubController) MoveMouse(x, y int) error {
	s.moved = append(s.moved, struct{ x, y int }{x, y})
	return nil
}
func (s *stubController) Click(string) error    { return nil }
func (s *stubController) Scroll(int) error      { return nil }
func (s *stubController) TypeText(string) error { return nil }
func (s *stubController) PressKey(string) error { return nil }

func newDesktopTestMux(t *testing.T) (*http.ServeMux, *approval.Queue, *stubController) {
	t.Helper()
	q := approval.NewQueue()
	ctrl := &stubController{}
	mgr := desktopcontrol.NewManager(ctrl, q)
	agentExtras := &AgentExtras{Approvals: q}
	desktopExtras := &DesktopExtras{Manager: mgr}
	mux := http.NewServeMux()
	agentExtras.RegisterAgent(mux)
	desktopExtras.RegisterDesktop(mux)
	return mux, q, ctrl
}

func approveNextDesktopRequest(t *testing.T, q *approval.Queue, allow bool) {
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

func TestDesktopRequestApprovedThenScreenshotAndInput(t *testing.T) {
	mux, q, ctrl := newDesktopTestMux(t)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- doJSON(t, mux, "POST", "/api/runyx/desktop/request", map[string]string{"RequesterLabel": "Furax's phone"})
	}()
	approveNextDesktopRequest(t, q, true)
	rec := <-done
	if rec.Code != http.StatusOK {
		t.Fatalf("request: status %d, body %s", rec.Code, rec.Body.String())
	}
	var resp struct{ Token string }
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Token == "" {
		t.Fatalf("request response = %s, want a non-empty token", rec.Body.String())
	}

	rec = doJSON(t, mux, "POST", "/api/runyx/desktop/screenshot", map[string]string{"Token": resp.Token})
	if rec.Code != http.StatusOK {
		t.Fatalf("screenshot: status %d, body %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("screenshot Content-Type = %q, want image/png", ct)
	}

	rec = doJSON(t, mux, "POST", "/api/runyx/desktop/input", map[string]any{"Token": resp.Token, "Action": "move", "X": 42, "Y": 7})
	if rec.Code != http.StatusOK {
		t.Fatalf("input move: status %d, body %s", rec.Code, rec.Body.String())
	}
	if len(ctrl.moved) != 1 || ctrl.moved[0].x != 42 || ctrl.moved[0].y != 7 {
		t.Errorf("moved = %+v, want one (42,7)", ctrl.moved)
	}

	rec = doJSON(t, mux, "POST", "/api/runyx/desktop/end", map[string]string{"Token": resp.Token})
	if rec.Code != http.StatusOK {
		t.Fatalf("end: status %d, body %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(t, mux, "POST", "/api/runyx/desktop/screenshot", map[string]string{"Token": resp.Token})
	if rec.Code != http.StatusForbidden {
		t.Errorf("screenshot after end: status %d, want 403 (session gone)", rec.Code)
	}
}

func TestDesktopRequestDenied(t *testing.T) {
	mux, q, _ := newDesktopTestMux(t)
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- doJSON(t, mux, "POST", "/api/runyx/desktop/request", map[string]string{"RequesterLabel": "a phone"})
	}()
	approveNextDesktopRequest(t, q, false)
	rec := <-done
	if rec.Code != http.StatusForbidden {
		t.Errorf("request after denial: status %d, want 403", rec.Code)
	}
}

func TestDesktopEndpointsNilManager(t *testing.T) {
	mux := http.NewServeMux()
	(&DesktopExtras{}).RegisterDesktop(mux)

	for _, path := range []string{"/api/runyx/desktop/request", "/api/runyx/desktop/screenshot", "/api/runyx/desktop/input", "/api/runyx/desktop/end"} {
		rec := doJSON(t, mux, "POST", path, map[string]string{})
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s with a nil Manager: status %d, want 503", path, rec.Code)
		}
	}
}

func TestDesktopInputUnknownToken(t *testing.T) {
	mux, _, _ := newDesktopTestMux(t)
	rec := doJSON(t, mux, "POST", "/api/runyx/desktop/input", map[string]string{"Token": "not-real", "Action": "move"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("input with an unknown token: status %d, want 403", rec.Code)
	}
}
