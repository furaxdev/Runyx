// Package account links this PC to an optional Runyx cloud account, for
// the paid cloud features (relay, sync, cloud models, cloud Code
// sessions, cloud containers). Everything local works without it: when
// [cloud] is not enabled in config.toml (the default) this package makes
// no network request at all, keeping Runyx's "no account, no telemetry"
// promise for everyone who doesn't opt in.
//
// Sign-in is Supabase Auth's email one-time code; the session (access +
// refresh token) is kept in account.json (0600) in the data dir. What
// the account may use comes from the cloud API's /api/entitlements and
// is cached, so a short outage doesn't switch paid features off.
package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Config is the [cloud] section of config.toml.
type Config struct {
	Enabled bool `toml:"enabled"`
	// APIURL is the cloud API (the Vercel deployment), e.g. https://tryrunyx.vercel.app.
	APIURL string `toml:"api_url"`
	// SupabaseURL and SupabaseAnonKey are the project's public values.
	SupabaseURL     string `toml:"supabase_url"`
	SupabaseAnonKey string `toml:"supabase_anon_key"`
}

// The official Runyx Pro deployment, used for any field [cloud] leaves
// empty, so turning the account on needs no copy-pasting. The anon key
// is public by design (row-level security protects the data).
var (
	DefaultAPIURL          = "https://tryrunyx.vercel.app"
	DefaultSupabaseURL     = "https://mdqvmvfmkltkfisvijtv.supabase.co"
	DefaultSupabaseAnonKey = "sb_publishable_UAKVqX3olJ507jhunfLq9g__RQkRLDh"
)

// WithDefaults fills the empty fields from the official deployment.
func (c Config) WithDefaults() Config {
	if c.APIURL == "" {
		c.APIURL = DefaultAPIURL
	}
	if c.SupabaseURL == "" {
		c.SupabaseURL = DefaultSupabaseURL
	}
	if c.SupabaseAnonKey == "" {
		c.SupabaseAnonKey = DefaultSupabaseAnonKey
	}
	return c
}

// Complete reports whether the endpoints are set, enabled or not.
func (c Config) Complete() bool {
	return strings.HasPrefix(c.APIURL, "https://") && strings.HasPrefix(c.SupabaseURL, "https://") && c.SupabaseAnonKey != ""
}

// Ready reports whether the section is enabled and complete enough to use.
func (c Config) Ready() bool {
	return c.Enabled && c.Complete()
}

// Limits are the monthly allowances of a plan.
type Limits struct {
	CloudModelTokens int `json:"cloud_model_tokens"`
	CloudCodeHours   int `json:"cloud_code_hours"`
	ContainerHours   int `json:"container_hours"`
}

// Entitlements mirror the cloud API's answer.
type Entitlements struct {
	Plan     string   `json:"plan"`
	Features []string `json:"features"`
	Limits   Limits   `json:"limits"`
	RenewsAt *string  `json:"renews_at"`
	Source   *string  `json:"source"`
}

// Status is what UIs show.
type Status struct {
	Enabled   bool      `json:"enabled"`
	Available bool      `json:"available"` // can be turned on from Settings
	SignedIn  bool      `json:"signed_in"`
	Email     string    `json:"email,omitempty"`
	Plan      string    `json:"plan"`
	Features  []string  `json:"features"`
	Limits    Limits    `json:"limits"`
	RenewsAt  *string   `json:"renews_at,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitempty"`
	Error     string    `json:"error,omitempty"`
}

// CacheFor is how long cached entitlements stay trusted without a fresh
// answer from the cloud (a paid feature must not stop on a short outage,
// nor run for months after a subscription ends).
const CacheFor = 72 * time.Hour

// ErrDisabled is returned when [cloud] is not enabled.
var ErrDisabled = errors.New("Runyx cloud is not enabled on this PC ([cloud] in config.toml)")

// ErrSignedOut is returned when an action needs an account.
var ErrSignedOut = errors.New("sign in to your Runyx account first")

type session struct {
	AccessToken  string        `json:"access_token"`
	RefreshToken string        `json:"refresh_token"`
	ExpiresAt    time.Time     `json:"expires_at"`
	Email        string        `json:"email"`
	UserID       string        `json:"user_id"`
	Entitlements *Entitlements `json:"entitlements,omitempty"`
	CheckedAt    time.Time     `json:"checked_at,omitempty"`
}

// Manager is the PC's account link. Safe for concurrent use.
type Manager struct {
	cfg  Config
	path string
	http *http.Client
	now  func() time.Time

	// enabled is [cloud].enabled, or the opt-in the PC's user turned on
	// from Settings (a file next to account.json), whichever is set.
	enabled   atomic.Bool
	optInPath string

	mu      sync.Mutex
	sess    *session
	lastErr string
}

// ready reports whether the account may talk to the cloud.
func (m *Manager) ready() bool {
	return m.enabled.Load() && m.cfg.Complete()
}

// CanEnable reports whether the account can be turned on from Settings
// (the endpoints are known, from config.toml or the official defaults).
func (m *Manager) CanEnable() bool { return m != nil && m.cfg.Complete() }

// SetEnabled turns the cloud account on or off from Settings (PC only).
// Off also signs out locally. [cloud].enabled = true in config.toml
// keeps it on regardless.
func (m *Manager) SetEnabled(ctx context.Context, on bool) error {
	if on {
		if !m.cfg.Complete() {
			return ErrDisabled
		}
		if err := os.WriteFile(m.optInPath, []byte("on\n"), 0o600); err != nil {
			return err
		}
		m.enabled.Store(true)
		return nil
	}
	if err := os.Remove(m.optInPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if m.cfg.Enabled {
		return nil
	}
	_ = m.Logout(ctx)
	m.enabled.Store(false)
	return nil
}

// Open loads a saved session from dataDir.
func Open(cfg Config, dataDir string) (*Manager, error) {
	cfg = cfg.WithDefaults()
	m := &Manager{cfg: cfg, path: filepath.Join(dataDir, "account.json"), optInPath: filepath.Join(dataDir, "cloud-optin"), http: &http.Client{Timeout: 20 * time.Second}, now: time.Now}
	_, optErr := os.Stat(m.optInPath)
	m.enabled.Store(cfg.Enabled || optErr == nil)
	data, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var s session
	if json.Unmarshal(data, &s) == nil && s.RefreshToken != "" {
		m.sess = &s
	}
	return m, nil
}

func (m *Manager) saveLocked() error {
	if m.sess == nil {
		err := os.Remove(m.path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	data, _ := json.MarshalIndent(m.sess, "", "  ")
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, m.path)
}

// Status reports the account state from what is cached (no network).
func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{Enabled: m.ready(), Available: m.cfg.Complete(), Plan: "free", Features: []string{}, Error: m.lastErr}
	if m.sess == nil || !st.Enabled {
		return st
	}
	st.SignedIn, st.Email, st.CheckedAt = true, m.sess.Email, m.sess.CheckedAt
	if e := m.freshLocked(); e != nil {
		st.Plan, st.Features, st.Limits, st.RenewsAt = e.Plan, append([]string{}, e.Features...), e.Limits, e.RenewsAt
	}
	return st
}

// freshLocked returns the cached entitlements while they are trusted.
func (m *Manager) freshLocked() *Entitlements {
	if m.sess == nil || m.sess.Entitlements == nil || m.now().Sub(m.sess.CheckedAt) > CacheFor {
		return nil
	}
	return m.sess.Entitlements
}

// Has reports whether the account may use feature right now (cached).
func (m *Manager) Has(feature string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.ready() {
		return false
	}
	if e := m.freshLocked(); e != nil {
		for _, f := range e.Features {
			if f == feature {
				return true
			}
		}
	}
	return false
}

func (m *Manager) do(ctx context.Context, method, url string, headers map[string]string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := m.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Error   string `json:"error"`
			Msg     string `json:"msg"`
			Message string `json:"message"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := firstNonEmpty(e.Error, e.Msg, e.Message, http.StatusText(resp.StatusCode))
		return &HTTPError{Status: resp.StatusCode, Msg: msg}
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

// HTTPError is a non-2xx answer from Supabase or the cloud API.
type HTTPError struct {
	Status int
	Msg    string
}

func (e *HTTPError) Error() string { return fmt.Sprintf("%d: %s", e.Status, e.Msg) }

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func (m *Manager) authHeaders() map[string]string {
	return map[string]string{"apikey": m.cfg.SupabaseAnonKey}
}

// SendCode emails a one-time sign-in code (Supabase creates the account
// on first use).
func (m *Manager) SendCode(ctx context.Context, email string) error {
	if !m.ready() {
		return ErrDisabled
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != strings.TrimSpace(email) {
		return errors.New("invalid email address")
	}
	// The e-mail carries a sign-in link (the default Supabase template, which
	// free projects cannot change); it lands on the site's /connexion page,
	// which shows the LinkPrefix code to paste back into Runyx.
	redirect := url.QueryEscape(strings.TrimRight(m.cfg.APIURL, "/") + "/connexion")
	return m.do(ctx, http.MethodPost, m.cfg.SupabaseURL+"/auth/v1/otp?redirect_to="+redirect, m.authHeaders(), map[string]any{"email": addr.Address, "create_user": true}, nil)
}

// LinkPrefix starts the code the /connexion page shows after the e-mail
// link is opened; the rest is the session's refresh token.
const LinkPrefix = "rx-"

type tokenAnswer struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresIn    int    `json:"expires_in"`
	User         struct {
		ID    string `json:"id"`
		Email string `json:"email"`
	} `json:"user"`
}

func (m *Manager) adopt(t tokenAnswer) {
	m.mu.Lock()
	defer m.mu.Unlock()
	prev := m.sess
	m.sess = &session{
		AccessToken: t.AccessToken, RefreshToken: t.RefreshToken,
		ExpiresAt: m.now().Add(time.Duration(t.ExpiresIn) * time.Second),
		Email:     t.User.Email, UserID: t.User.ID,
	}
	if prev != nil && prev.UserID == t.User.ID {
		m.sess.Entitlements, m.sess.CheckedAt = prev.Entitlements, prev.CheckedAt
	}
	_ = m.saveLocked()
}

// Verify exchanges the emailed code for a session, then fetches what the
// account may use.
func (m *Manager) Verify(ctx context.Context, email, code string) (Status, error) {
	if !m.ready() {
		return Status{}, ErrDisabled
	}
	code = strings.TrimSpace(code)
	var t tokenAnswer
	switch {
	case strings.HasPrefix(code, LinkPrefix) && len(code) > len(LinkPrefix) && len(code) <= 512:
		// The code from the e-mail link's page: trade its refresh token for a session.
		rt := strings.TrimPrefix(code, LinkPrefix)
		if err := m.do(ctx, http.MethodPost, m.cfg.SupabaseURL+"/auth/v1/token?grant_type=refresh_token", m.authHeaders(), map[string]string{"refresh_token": rt}, &t); err != nil {
			return Status{}, err
		}
	case len(code) >= 6 && len(code) <= 10:
		// A 6-digit e-mail code (when the project sends codes instead of links).
		if err := m.do(ctx, http.MethodPost, m.cfg.SupabaseURL+"/auth/v1/verify", m.authHeaders(), map[string]any{"type": "email", "email": strings.TrimSpace(email), "token": code}, &t); err != nil {
			return Status{}, err
		}
	default:
		return Status{}, errors.New("invalid code")
	}
	if t.AccessToken == "" || t.RefreshToken == "" {
		return Status{}, errors.New("sign-in did not return a session")
	}
	m.adopt(t)
	_ = m.Refresh(ctx)
	return m.Status(), nil
}

// token returns a valid access token, refreshing it when needed.
func (m *Manager) token(ctx context.Context) (string, error) {
	m.mu.Lock()
	s := m.sess
	m.mu.Unlock()
	if s == nil {
		return "", ErrSignedOut
	}
	if m.now().Before(s.ExpiresAt.Add(-time.Minute)) {
		return s.AccessToken, nil
	}
	var t tokenAnswer
	err := m.do(ctx, http.MethodPost, m.cfg.SupabaseURL+"/auth/v1/token?grant_type=refresh_token", m.authHeaders(), map[string]string{"refresh_token": s.RefreshToken}, &t)
	var he *HTTPError
	if errors.As(err, &he) && (he.Status == 400 || he.Status == 401) {
		// The refresh token was revoked or expired: sign out cleanly.
		m.mu.Lock()
		m.sess = nil
		_ = m.saveLocked()
		m.mu.Unlock()
		return "", ErrSignedOut
	}
	if err != nil {
		return "", err
	}
	m.adopt(t)
	return t.AccessToken, nil
}

// Refresh asks the cloud API what the account may use now.
func (m *Manager) Refresh(ctx context.Context) error {
	if !m.ready() {
		return ErrDisabled
	}
	tok, err := m.token(ctx)
	if err != nil {
		m.setErr(err)
		return err
	}
	var e Entitlements
	if err := m.do(ctx, http.MethodGet, m.cfg.APIURL+"/api/entitlements", map[string]string{"Authorization": "Bearer " + tok}, nil, &e); err != nil {
		m.setErr(err)
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastErr = ""
	if m.sess != nil {
		m.sess.Entitlements, m.sess.CheckedAt = &e, m.now()
		_ = m.saveLocked()
	}
	return nil
}

func (m *Manager) setErr(err error) {
	m.mu.Lock()
	m.lastErr = err.Error()
	m.mu.Unlock()
}

// Logout forgets the session on this PC (and revokes it, best effort).
func (m *Manager) Logout(ctx context.Context) error {
	m.mu.Lock()
	s := m.sess
	m.sess, m.lastErr = nil, ""
	err := m.saveLocked()
	m.mu.Unlock()
	if s != nil && m.ready() {
		h := m.authHeaders()
		h["Authorization"] = "Bearer " + s.AccessToken
		_ = m.do(ctx, http.MethodPost, m.cfg.SupabaseURL+"/auth/v1/logout", h, nil, nil)
	}
	return err
}

// CheckoutResult is the cloud API's answer to a checkout request.
type CheckoutResult struct {
	URL      string  `json:"url,omitempty"`
	Sandbox  bool    `json:"sandbox,omitempty"`
	Plan     string  `json:"plan,omitempty"`
	RenewsAt *string `json:"renews_at,omitempty"`
}

// Checkout starts a subscription to plan: a Stripe page to open, or,
// when the deployment runs in sandbox mode, a test subscription.
func (m *Manager) Checkout(ctx context.Context, plan string) (CheckoutResult, error) {
	if !m.ready() {
		return CheckoutResult{}, ErrDisabled
	}
	tok, err := m.token(ctx)
	if err != nil {
		return CheckoutResult{}, err
	}
	var r CheckoutResult
	if err := m.do(ctx, http.MethodPost, m.cfg.APIURL+"/api/checkout", map[string]string{"Authorization": "Bearer " + tok}, map[string]string{"plan": plan}, &r); err != nil {
		return CheckoutResult{}, err
	}
	if r.URL != "" && !strings.HasPrefix(r.URL, "https://checkout.stripe.com/") {
		return CheckoutResult{}, errors.New("unexpected checkout URL")
	}
	if r.Sandbox {
		_ = m.Refresh(ctx)
	}
	return r, nil
}

// Plans fetches the public list of offers.
func (m *Manager) Plans(ctx context.Context) (json.RawMessage, error) {
	if !m.ready() {
		return nil, ErrDisabled
	}
	var raw json.RawMessage
	err := m.do(ctx, http.MethodGet, m.cfg.APIURL+"/api/plans", nil, nil, &raw)
	return raw, err
}

// RefreshEvery is how often a signed-in PC re-checks its entitlements.
const RefreshEvery = 6 * time.Hour

// Start re-checks the entitlements in the background while signed in,
// until ctx ends. It makes no request while the account is off.
func (m *Manager) Start(ctx context.Context) {
	if m == nil {
		return
	}
	go func() {
		t := time.NewTicker(RefreshEvery)
		defer t.Stop()
		for {
			m.mu.Lock()
			signedIn := m.sess != nil
			m.mu.Unlock()
			if signedIn && m.ready() {
				rctx, cancel := context.WithTimeout(ctx, time.Minute)
				_ = m.Refresh(rctx)
				cancel()
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}
