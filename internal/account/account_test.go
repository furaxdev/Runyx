package account

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeCloud struct {
	srv       *httptest.Server
	calls     atomic.Int32
	refreshes atomic.Int32
	revoked   atomic.Bool
	plan      string
	checkout  string
}

func newFakeCloud(t *testing.T) *fakeCloud {
	f := &fakeCloud{plan: "pro", checkout: `{"url":"https://checkout.stripe.com/c/1"}`}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		switch r.URL.Path {
		case "/auth/v1/otp":
			if r.Header.Get("apikey") != "anon" {
				w.WriteHeader(401)
			}
			if r.URL.Query().Get("redirect_to") != f.srv.URL+"/connexion" {
				w.WriteHeader(400)
			}
		case "/auth/v1/verify":
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			if b["token"] != "123456" {
				w.WriteHeader(403)
				_, _ = w.Write([]byte(`{"msg":"Token has expired or is invalid"}`))
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"a1","refresh_token":"r1","expires_in":3600,"user":{"id":"u1","email":"me@example.com"}}`))
		case "/auth/v1/token":
			f.refreshes.Add(1)
			if f.revoked.Load() {
				w.WriteHeader(400)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"a2","refresh_token":"r2","expires_in":3600,"user":{"id":"u1","email":"me@example.com"}}`))
		case "/auth/v1/logout":
		case "/api/entitlements":
			if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer a") {
				w.WriteHeader(401)
				return
			}
			feats := `[]`
			if f.plan == "pro" {
				feats = `["relay","sync","cloud_models","cloud_code"]`
			}
			_, _ = w.Write([]byte(`{"plan":"` + f.plan + `","features":` + feats + `,"limits":{"cloud_code_hours":20},"renews_at":null,"source":"stripe"}`))
		case "/api/checkout":
			_, _ = w.Write([]byte(f.checkout))
		case "/api/plans":
			_, _ = w.Write([]byte(`{"plans":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func open(t *testing.T, f *fakeCloud, enabled bool) (*Manager, string) {
	t.Helper()
	dir := t.TempDir()
	cfg := Config{Enabled: enabled, APIURL: f.srv.URL, SupabaseURL: f.srv.URL, SupabaseAnonKey: "anon"}
	m, err := Open(cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	m.http = f.srv.Client()
	return m, dir
}

func TestDisabledMakesNoRequest(t *testing.T) {
	f := newFakeCloud(t)
	m, _ := open(t, f, false)
	ctx := context.Background()
	if err := m.SendCode(ctx, "me@example.com"); err != ErrDisabled {
		t.Fatalf("SendCode = %v", err)
	}
	if _, err := m.Checkout(ctx, "pro"); err != ErrDisabled {
		t.Fatalf("Checkout = %v", err)
	}
	m.Start(ctx)
	if m.Has("relay") || m.Status().Enabled || f.calls.Load() != 0 {
		t.Fatalf("disabled account made %d requests", f.calls.Load())
	}
}

func TestSignInCachesEntitlements(t *testing.T) {
	f := newFakeCloud(t)
	m, dir := open(t, f, true)
	ctx := context.Background()
	if err := m.SendCode(ctx, "not an email"); err == nil {
		t.Fatal("accepted a bad email")
	}
	if err := m.SendCode(ctx, "me@example.com"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Verify(ctx, "me@example.com", "000000"); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("wrong code: %v", err)
	}
	st, err := m.Verify(ctx, "me@example.com", "123456")
	if err != nil || !st.SignedIn || st.Plan != "pro" || st.Email != "me@example.com" {
		t.Fatalf("status = %+v, %v", st, err)
	}
	if !m.Has("cloud_code") || m.Has("cloud_containers") {
		t.Fatal("features wrong")
	}
	info, err := os.Stat(filepath.Join(dir, "account.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("account.json: %v %v", info, err)
	}
	// A restart keeps the session and the cache.
	m3, err := Open(m.cfg, dir)
	if err != nil || !m3.Has("relay") {
		t.Fatalf("reloaded session lost its entitlements: %v", err)
	}
	// Cached entitlements stop counting after CacheFor without a fresh answer.
	m.now = func() time.Time { return time.Now().Add(CacheFor + time.Hour) }
	if m.Has("relay") {
		t.Fatal("stale cache still grants features")
	}
}

func TestExpiredTokenRefreshesAndRevokedSignsOut(t *testing.T) {
	f := newFakeCloud(t)
	m, dir := open(t, f, true)
	ctx := context.Background()
	if _, err := m.Verify(ctx, "me@example.com", "123456"); err != nil {
		t.Fatal(err)
	}
	m.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if err := m.Refresh(ctx); err != nil || f.refreshes.Load() != 1 {
		t.Fatalf("refresh: %v (%d)", err, f.refreshes.Load())
	}
	m.now = func() time.Time { return time.Now().Add(4 * time.Hour) }
	f.revoked.Store(true)
	if err := m.Refresh(ctx); err != ErrSignedOut {
		t.Fatalf("revoked refresh = %v", err)
	}
	if m.Status().SignedIn {
		t.Fatal("still signed in")
	}
	if _, err := os.Stat(filepath.Join(dir, "account.json")); !os.IsNotExist(err) {
		t.Fatal("account.json kept after sign-out")
	}
}

func TestCheckoutOnlyFollowsStripe(t *testing.T) {
	f := newFakeCloud(t)
	m, _ := open(t, f, true)
	ctx := context.Background()
	if _, err := m.Checkout(ctx, "pro"); err != ErrSignedOut {
		t.Fatalf("signed out checkout = %v", err)
	}
	if _, err := m.Verify(ctx, "me@example.com", "123456"); err != nil {
		t.Fatal(err)
	}
	if r, err := m.Checkout(ctx, "pro"); err != nil || r.URL != "https://checkout.stripe.com/c/1" {
		t.Fatalf("checkout = %+v %v", r, err)
	}
	f.checkout = `{"url":"https://evil.example/pay"}`
	if _, err := m.Checkout(ctx, "pro"); err == nil {
		t.Fatal("followed a non-Stripe checkout URL")
	}
	if err := m.Logout(ctx); err != nil || m.Status().SignedIn {
		t.Fatalf("logout: %v", err)
	}
}

func TestOptInFromSettings(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{APIURL: "https://api.example", SupabaseURL: "https://db.example", SupabaseAnonKey: "anon"}
	m, err := Open(cfg, dir)
	if err != nil {
		t.Fatal(err)
	}
	if st := m.Status(); st.Enabled || !st.Available {
		t.Fatalf("fresh status = %+v, want off but available", st)
	}
	if err := m.SetEnabled(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	// The opt-in survives a restart.
	m, _ = Open(cfg, dir)
	if !m.Status().Enabled {
		t.Fatal("opt-in lost after reopening")
	}
	if err := m.SetEnabled(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	m, _ = Open(cfg, dir)
	if m.Status().Enabled {
		t.Fatal("still on after turning it off")
	}
	// Without endpoints it cannot be turned on.
	old := DefaultSupabaseURL
	DefaultSupabaseURL = ""
	defer func() { DefaultSupabaseURL = old }()
	empty, _ := Open(Config{}, t.TempDir())
	if err := empty.SetEnabled(context.Background(), true); err != ErrDisabled {
		t.Fatalf("enable without endpoints = %v, want ErrDisabled", err)
	}
}

func TestSignInWithLinkCode(t *testing.T) {
	f := newFakeCloud(t)
	m, _ := open(t, f, true)
	ctx := context.Background()
	if err := m.SendCode(ctx, "me@example.com"); err != nil {
		t.Fatalf("SendCode must ask for the /connexion redirect: %v", err)
	}
	if _, err := m.Verify(ctx, "", "r-without-prefix"); err == nil {
		t.Fatal("a code with no rx- prefix and not 6 digits must be refused")
	}
	if _, err := m.Verify(ctx, "", LinkPrefix); err == nil {
		t.Fatal("an empty link code must be refused")
	}
	st, err := m.Verify(ctx, "", LinkPrefix+"abcdefghijkl")
	if err != nil {
		t.Fatal(err)
	}
	if !st.SignedIn || st.Email != "me@example.com" || st.Plan != "pro" {
		t.Fatalf("status after link sign-in = %+v", st)
	}
}
