package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/authctx"
	"github.com/furaxdev/runyx/internal/codesession"
)

// CodeExtras serves Runyx Code sessions (internal/codesession) to the
// web UI, the TUI and paired phones. Nil Manager means the feature is
// off (no agent_work_dir configured): every route then answers 503.
type CodeExtras struct {
	Manager   *codesession.Manager
	Approvals *approval.Queue
}

// longPoll is how long GET .../sessions/{id}?wait=1 may hold a request
// open waiting for something new.
const longPoll = 25 * time.Second

// RegisterCode wires the routes onto mux.
func (e *CodeExtras) RegisterCode(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/runyx/code/status", e.handleStatus)
	mux.HandleFunc("GET /api/runyx/code/sessions", e.guard(e.handleList))
	mux.HandleFunc("POST /api/runyx/code/sessions", e.guard(e.handleCreate))
	mux.HandleFunc("GET /api/runyx/code/sessions/{id}", e.guard(e.handleGet))
	mux.HandleFunc("DELETE /api/runyx/code/sessions/{id}", e.guard(e.handleDelete))
	mux.HandleFunc("POST /api/runyx/code/sessions/{id}/messages", e.guard(e.handleSend))
	mux.HandleFunc("POST /api/runyx/code/sessions/{id}/stop", e.guard(e.handleStop))
	mux.HandleFunc("POST /api/runyx/code/sessions/{id}/pin", e.guard(e.handlePin))
	mux.HandleFunc("POST /api/runyx/code/sessions/{id}/approvals/{aid}", e.guard(e.handleDecide))
}

func (e *CodeExtras) guard(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if e.Manager == nil {
			writeError(w, http.StatusServiceUnavailable, jsonErr("Runyx Code is off: set agent_work_dir in config.toml to the folder that holds your projects"))
			return
		}
		h(w, r)
	}
}

func (e *CodeExtras) handleStatus(w http.ResponseWriter, r *http.Request) {
	if e.Manager == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false, "projects": []string{}})
		return
	}
	projects, err := e.Manager.Projects()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "projects": projects})
}

func (e *CodeExtras) handleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, e.Manager.List())
}

func origin(r *http.Request) string {
	p := authctx.From(r)
	if p.DeviceName != "" {
		return p.DeviceName
	}
	if p.Local {
		return "pc"
	}
	return "inconnu"
}

func (e *CodeExtras) handleCreate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Project string `json:"project"`
		Model   string `json:"model"`
		Prompt  string `json:"prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s, err := e.Manager.Create(req.Project, req.Model, req.Prompt, origin(r))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, s)
}

func codeStatus(err error) int {
	switch {
	case errors.Is(err, codesession.ErrNotFound):
		return http.StatusNotFound
	case errors.Is(err, codesession.ErrBusy):
		return http.StatusConflict
	}
	return http.StatusBadRequest
}

// handleGet returns a session with its events (those with seq >= after).
// With wait=1&version=V it first waits, up to longPoll, until the
// session's version differs from V, so a phone can follow a session
// live with one open request instead of polling in a tight loop.
func (e *CodeExtras) handleGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	q := r.URL.Query()
	after, _ := strconv.Atoi(q.Get("after"))
	s, err := e.Manager.Get(id, after)
	if err != nil {
		writeError(w, codeStatus(err), err)
		return
	}
	if q.Get("wait") == "1" && q.Has("version") {
		known, _ := strconv.Atoi(q.Get("version"))
		ctx, cancel := context.WithTimeout(r.Context(), longPoll)
		defer cancel()
		for s.Version == known && ctx.Err() == nil {
			e.Manager.Wait(ctx, longPoll)
			if s, err = e.Manager.Get(id, after); err != nil {
				writeError(w, codeStatus(err), err)
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, s)
}

func (e *CodeExtras) handleDelete(w http.ResponseWriter, r *http.Request) {
	if err := e.Manager.Delete(r.PathValue("id")); err != nil {
		writeError(w, codeStatus(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *CodeExtras) handleSend(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := e.Manager.Send(r.PathValue("id"), req.Text); err != nil {
		writeError(w, codeStatus(err), err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (e *CodeExtras) handleStop(w http.ResponseWriter, r *http.Request) {
	if err := e.Manager.Stop(r.PathValue("id")); err != nil {
		writeError(w, codeStatus(err), err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

func (e *CodeExtras) handlePin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := e.Manager.SetPinned(r.PathValue("id"), req.Pinned); err != nil {
		writeError(w, codeStatus(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleDecide answers one approval of one session. A paired device may
// only decide requests that belong to that session, only "once", and
// never a request marked needs_pc (risky inline code): those wait for
// the PC, whose own approvals screen lists them too.
func (e *CodeExtras) handleDecide(w http.ResponseWriter, r *http.Request) {
	if e.Approvals == nil {
		writeError(w, http.StatusServiceUnavailable, jsonErr("no approval queue is configured"))
		return
	}
	var req struct {
		Allow bool `json:"allow"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	ev, err := e.Manager.PendingApproval(r.PathValue("id"), r.PathValue("aid"))
	if err != nil {
		writeError(w, codeStatus(err), err)
		return
	}
	if ev.NeedsPC && req.Allow && !authctx.IsAdmin(r) {
		writeError(w, http.StatusForbidden, jsonErr("this command runs inline code: approve it from Runyx on the PC"))
		return
	}
	decision := approval.Decision{Allow: req.Allow, Scope: approval.ScopeOnce}
	if !req.Allow {
		decision.Scope = approval.ScopeDenied
	}
	if err := e.Approvals.Resolve(ev.ApprovalID, ev.ApprovalHash, decision); err != nil {
		writeError(w, http.StatusConflict, err)
		return
	}
	w.WriteHeader(http.StatusOK)
}

// InstanceURL makes sure model's llama-server runs and returns its base
// URL, for Runyx Code's tool-calling loop.
func (s *Server) InstanceURL(ctx context.Context, model string) (string, error) {
	inst, _, err := s.ensureInstance(ctx, model)
	if err != nil {
		return "", err
	}
	return inst.BaseURL, nil
}
