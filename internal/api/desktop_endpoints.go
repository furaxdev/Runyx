package api

import (
	"encoding/json"
	"net/http"

	"github.com/furaxdev/runyx/internal/desktopcontrol"
)

// DesktopExtras wires "Desktop Control" (requested directly: full
// screen + mouse + keyboard control from a paired device, human-gated
// by a confirmation on this PC -- see internal/desktopcontrol's doc
// comment) into the HTTP API. Nil-safe: a nil Manager means every
// route reports 503, same pattern as AgentExtras' Agent/Interpreter.
type DesktopExtras struct {
	Manager *desktopcontrol.Manager
}

// RegisterDesktop wires the desktop-control routes onto mux. The
// approval step itself rides the shared, already-registered
// GET /api/runyx/approvals + POST /api/runyx/approvals/{id}/decide
// endpoints (see AgentExtras) -- handleRequest just submits to the
// same queue and blocks, exactly like agent/execute does.
func (e *DesktopExtras) RegisterDesktop(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/runyx/desktop/request", e.handleRequest)
	mux.HandleFunc("POST /api/runyx/desktop/screenshot", e.handleScreenshot)
	mux.HandleFunc("POST /api/runyx/desktop/input", e.handleInput)
	mux.HandleFunc("POST /api/runyx/desktop/end", e.handleEnd)
}

func (e *DesktopExtras) handleRequest(w http.ResponseWriter, r *http.Request) {
	if e.Manager == nil {
		writeError(w, http.StatusServiceUnavailable, jsonErr("desktop control is not configured on this server"))
		return
	}
	var req struct{ RequesterLabel string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if req.RequesterLabel == "" {
		req.RequesterLabel = "a paired device"
	}
	// Blocks until a human on this PC approves, denies, or the
	// request expires (approval.DefaultTTL) -- same shape as
	// AgentExtras.handleExecute, deliberately: a client polls/waits on
	// this call rather than the server ever guessing a decision.
	token, err := e.Manager.RequestSession(r.Context(), req.RequesterLabel)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"token": token})
}

func (e *DesktopExtras) handleScreenshot(w http.ResponseWriter, r *http.Request) {
	if e.Manager == nil {
		writeError(w, http.StatusServiceUnavailable, jsonErr("desktop control is not configured on this server"))
		return
	}
	var req struct{ Token string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	png, err := e.Manager.Screenshot(req.Token)
	if err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(png)
}

func (e *DesktopExtras) handleInput(w http.ResponseWriter, r *http.Request) {
	if e.Manager == nil {
		writeError(w, http.StatusServiceUnavailable, jsonErr("desktop control is not configured on this server"))
		return
	}
	var req struct {
		Token  string
		Action string
		X, Y   int
		Button string
		DY     int
		Text   string
		Key    string
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	in := desktopcontrol.Input{Action: req.Action, X: req.X, Y: req.Y, Button: req.Button, DY: req.DY, Text: req.Text, Key: req.Key}
	if err := e.Manager.Apply(req.Token, in); err != nil {
		writeError(w, http.StatusForbidden, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (e *DesktopExtras) handleEnd(w http.ResponseWriter, r *http.Request) {
	if e.Manager == nil {
		writeError(w, http.StatusServiceUnavailable, jsonErr("desktop control is not configured on this server"))
		return
	}
	var req struct{ Token string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	e.Manager.End(req.Token)
	w.WriteHeader(http.StatusOK)
}
