package api

import (
	"encoding/json"
	"net/http"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/authctx"
)

// PermissionModeExtras exposes the PC owner's permission mode (like
// Claude Code's: ask / plan / auto / bypass). Any authenticated client
// may read it, so a phone can show it; only the human at this PC may
// change it -- a paired device or anything it runs must never be able to
// loosen its own approvals.
type PermissionModeExtras struct {
	Modes *approval.ModeStore
}

// RegisterPermissionMode wires the routes onto mux.
func (e *PermissionModeExtras) RegisterPermissionMode(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/runyx/permission-mode", e.handleGet)
	mux.HandleFunc("PUT /api/runyx/permission-mode", e.handleSet)
	mux.HandleFunc("GET /api/runyx/admin/check", handleAdminCheck)
}

// handleAdminCheck lets the web UI tell whether this tab holds the admin
// secret, so it can explain why approvals can't show up instead of
// silently getting 403s.
func handleAdminCheck(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"admin": authctx.IsAdmin(r)})
}

func (e *PermissionModeExtras) handleGet(w http.ResponseWriter, r *http.Request) {
	if e.Modes == nil {
		writeJSON(w, http.StatusOK, approval.ModeState{Mode: approval.ModeAsk})
		return
	}
	writeJSON(w, http.StatusOK, e.Modes.Get())
}

func (e *PermissionModeExtras) handleSet(w http.ResponseWriter, r *http.Request) {
	if !requireLocal(w, r) {
		return
	}
	if e.Modes == nil {
		writeError(w, http.StatusServiceUnavailable, jsonErr("permission modes are not configured"))
		return
	}
	var req struct{ Mode approval.Mode }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := e.Modes.Set(req.Mode); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, e.Modes.Get())
}
