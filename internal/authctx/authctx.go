// Package authctx carries who is calling the daemon's HTTP API, as
// decided by internal/daemon's auth middleware, down to the handlers in
// internal/api (which can't import internal/daemon without a cycle).
//
// The distinction that matters is Admin: true only for a request that
// passed the genuine-loopback bypass AND carried this boot's admin
// secret, i.e. the human sitting at this PC using Runyx's own window,
// `runyx open`, or the TUI. Anything authenticated by a bearer
// token -- a paired phone, a CLI on another machine, or anyone who
// stole one of those tokens -- is a Device, never Local. Routes whose
// whole point is "a human on THIS PC confirms" (deciding an approval,
// minting pairing codes, revoking devices) must require Admin, or a
// token holder could simply approve its own requests.
package authctx

import (
	"context"
	"net/http"
)

// Principal is the authenticated caller of one request.
type Principal struct {
	// Local: the request came over genuine loopback, from this PC.
	Local bool
	// Admin: Local, and it also carried this boot's admin secret, which
	// only the Runyx window, `runyx open` and the TUI are handed. Being
	// on loopback alone isn't enough: any local process or other OS user
	// can reach 127.0.0.1.
	Admin      bool
	DeviceID   string
	DeviceName string
}

type ctxKey struct{}

// With returns ctx carrying p.
func With(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// From returns the Principal the middleware attached to r, or a zero
// Principal (not Local, no device) if none was -- e.g. a handler
// exercised directly in a test without the middleware, which therefore
// fails closed on every Admin-only route.
func From(r *http.Request) Principal {
	p, _ := r.Context().Value(ctxKey{}).(Principal)
	return p
}

// IsLocal reports whether r came over loopback from this PC.
func IsLocal(r *http.Request) bool { return From(r).Local }

// IsAdmin reports whether r came from the human at this PC: loopback
// plus this boot's admin secret.
func IsAdmin(r *http.Request) bool { p := From(r); return p.Local && p.Admin }
