// Package authctx carries who is calling the daemon's HTTP API, as
// decided by internal/daemon's auth middleware, down to the handlers in
// internal/api (which can't import internal/daemon without a cycle).
//
// The distinction that matters is Local: true only for a request that
// passed the genuine-loopback bypass, i.e. the human sitting at this PC
// (its own browser tab / app window). Anything authenticated by a bearer
// token -- a paired phone, a CLI on another machine, or anyone who
// stole one of those tokens -- is a Device, never Local. Routes whose
// whole point is "a human on THIS PC confirms" (deciding an approval,
// minting pairing tokens, revoking devices) must require Local, or a
// token holder could simply approve its own requests.
package authctx

import (
	"context"
	"net/http"
)

// Principal is the authenticated caller of one request.
type Principal struct {
	Local      bool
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
// fails closed on every Local-only route.
func From(r *http.Request) Principal {
	p, _ := r.Context().Value(ctxKey{}).(Principal)
	return p
}

// IsLocal reports whether r came from the human at this PC.
func IsLocal(r *http.Request) bool { return From(r).Local }
