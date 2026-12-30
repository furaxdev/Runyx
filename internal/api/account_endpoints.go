package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/furaxdev/runyx/internal/account"
)

// AccountExtras exposes the optional Runyx cloud account. Any
// authenticated client may read the status and the plans (a phone shows
// them); only the human at this PC may sign in, sign out or start a
// subscription for this PC's account.
type AccountExtras struct {
	Account *account.Manager
}

// RegisterAccount wires the routes onto mux.
func (e *AccountExtras) RegisterAccount(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/runyx/account", e.handleStatus)
	mux.HandleFunc("GET /api/runyx/account/plans", e.handlePlans)
	mux.HandleFunc("POST /api/runyx/account/code", e.handleCode)
	mux.HandleFunc("POST /api/runyx/account/verify", e.handleVerify)
	mux.HandleFunc("POST /api/runyx/account/refresh", e.handleRefresh)
	mux.HandleFunc("POST /api/runyx/account/logout", e.handleLogout)
	mux.HandleFunc("POST /api/runyx/account/checkout", e.handleCheckout)
	mux.HandleFunc("POST /api/runyx/account/enable", e.handleEnable)
}

func accountStatus(err error) int {
	var he *account.HTTPError
	switch {
	case errors.Is(err, account.ErrDisabled):
		return http.StatusServiceUnavailable
	case errors.Is(err, account.ErrSignedOut):
		return http.StatusUnauthorized
	case errors.As(err, &he) && he.Status >= 400 && he.Status < 500:
		return http.StatusBadRequest
	default:
		return http.StatusBadGateway
	}
}

func (e *AccountExtras) handleStatus(w http.ResponseWriter, r *http.Request) {
	if e.Account == nil {
		writeJSON(w, http.StatusOK, account.Status{Plan: "free", Features: []string{}})
		return
	}
	writeJSON(w, http.StatusOK, e.Account.Status())
}

func (e *AccountExtras) handlePlans(w http.ResponseWriter, r *http.Request) {
	if e.Account == nil {
		writeError(w, http.StatusServiceUnavailable, account.ErrDisabled)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	raw, err := e.Account.Plans(ctx)
	if err != nil {
		writeError(w, accountStatus(err), err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(raw)
}

func (e *AccountExtras) pcOnly(w http.ResponseWriter, r *http.Request) bool {
	if !requireLocal(w, r) {
		return false
	}
	if e.Account == nil {
		writeError(w, http.StatusServiceUnavailable, account.ErrDisabled)
		return false
	}
	return true
}

func (e *AccountExtras) handleCode(w http.ResponseWriter, r *http.Request) {
	if !e.pcOnly(w, r) {
		return
	}
	var req struct{ Email string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := e.Account.SendCode(r.Context(), req.Email); err != nil {
		writeError(w, accountStatus(err), err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (e *AccountExtras) handleVerify(w http.ResponseWriter, r *http.Request) {
	if !e.pcOnly(w, r) {
		return
	}
	var req struct{ Email, Code string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	st, err := e.Account.Verify(r.Context(), req.Email, req.Code)
	if err != nil {
		writeError(w, accountStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// handleEnable turns the cloud account on or off (PC only): until it is
// on, the daemon makes no request to the cloud.
func (e *AccountExtras) handleEnable(w http.ResponseWriter, r *http.Request) {
	if !e.pcOnly(w, r) {
		return
	}
	var req struct{ Enabled bool }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := e.Account.SetEnabled(r.Context(), req.Enabled); err != nil {
		writeError(w, accountStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, e.Account.Status())
}

func (e *AccountExtras) handleRefresh(w http.ResponseWriter, r *http.Request) {
	if e.Account == nil {
		writeError(w, http.StatusServiceUnavailable, account.ErrDisabled)
		return
	}
	if err := e.Account.Refresh(r.Context()); err != nil {
		writeError(w, accountStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, e.Account.Status())
}

func (e *AccountExtras) handleLogout(w http.ResponseWriter, r *http.Request) {
	if !e.pcOnly(w, r) {
		return
	}
	if err := e.Account.Logout(r.Context()); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, e.Account.Status())
}

func (e *AccountExtras) handleCheckout(w http.ResponseWriter, r *http.Request) {
	if !e.pcOnly(w, r) {
		return
	}
	var req struct{ Plan string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	res, err := e.Account.Checkout(r.Context(), req.Plan)
	if err != nil {
		writeError(w, accountStatus(err), err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
