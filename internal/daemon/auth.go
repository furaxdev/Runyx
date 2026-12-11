package daemon

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/furaxdev/runyx/internal/authctx"
)

// Device is one authorized client of the daemon's HTTP API (a CLI
// install, a paired phone), identified by a bearer token that can be
// revoked independently of the others. Only a SHA-256 hash of the token
// is kept: the plaintext is handed to the device once, at pairing.
type Device struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	TokenHash string    `json:"token_hash"`
	CreatedAt time.Time `json:"created_at"`

	// LegacyToken is only read, from devices.json files written before
	// tokens were hashed; load() hashes it and drops it.
	LegacyToken string `json:"token,omitempty"`
}

// pairingCodeTTL bounds how long a pairing QR code stays usable.
const pairingCodeTTL = 10 * time.Minute

type pendingCode struct {
	deviceName string
	expires    time.Time
}

// TokenStore persists device tokens to disk and checks bearer tokens on
// incoming requests. Loopback requests may skip the token when
// LocalBypass is set (the daemon listens on loopback by default); they
// count as the human at this PC (authctx.Admin) only if they also carry
// AdminSecret. Remote access always needs a token, over TLS.
type TokenStore struct {
	path        string
	LocalBypass bool
	// AdminSecret is regenerated every boot (see writeAdminSecret) and
	// handed only to Runyx's own window, `runyx open` and the TUI.
	AdminSecret string

	mu      sync.Mutex
	devices []Device
	codes   map[string]pendingCode // keyed by hashToken(code)

	now func() time.Time
}

// NewTokenStore loads (or creates) the device token file under dataDir.
func NewTokenStore(dataDir string) (*TokenStore, error) {
	ts := &TokenStore{path: filepath.Join(dataDir, "devices.json"), LocalBypass: true, codes: map[string]pendingCode{}}
	if err := ts.load(); err != nil {
		return nil, err
	}
	return ts, nil
}

func (ts *TokenStore) clock() time.Time {
	if ts.now != nil {
		return ts.now()
	}
	return time.Now()
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (ts *TokenStore) load() error {
	data, err := os.ReadFile(ts.path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read devices file: %w", err)
	}
	if err := json.Unmarshal(data, &ts.devices); err != nil {
		return err
	}
	migrated := false
	for i := range ts.devices {
		if ts.devices[i].LegacyToken != "" {
			ts.devices[i].TokenHash = hashToken(ts.devices[i].LegacyToken)
			ts.devices[i].LegacyToken = ""
			migrated = true
		}
	}
	if migrated {
		return ts.save()
	}
	return nil
}

func (ts *TokenStore) save() error {
	data, err := json.MarshalIndent(ts.devices, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(ts.path), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(ts.path, data, 0o600); err != nil {
		return err
	}
	return os.Chmod(ts.path, 0o600)
}

// Issue creates and persists a new device, returning it and its bearer
// token -- the only time the plaintext token exists on this side.
func (ts *TokenStore) Issue(name string) (Device, string, error) {
	tok, err := randomHex(32)
	if err != nil {
		return Device{}, "", err
	}
	id, err := randomHex(8)
	if err != nil {
		return Device{}, "", err
	}
	token := "runyx_" + tok
	dev := Device{ID: id, Name: name, TokenHash: hashToken(token), CreatedAt: ts.clock()}
	ts.mu.Lock()
	ts.devices = append(ts.devices, dev)
	err = ts.save()
	ts.mu.Unlock()
	return dev, token, err
}

// IssuePairingCode returns a single-use code, valid pairingCodeTTL, that
// a phone exchanges for a device token (ExchangePairingCode). The QR
// code carries this, never a long-lived token, so a photo of an old QR
// code is worthless.
func (ts *TokenStore) IssuePairingCode(deviceName string) (string, error) {
	c, err := randomHex(16)
	if err != nil {
		return "", err
	}
	code := "pc_" + c
	ts.mu.Lock()
	defer ts.mu.Unlock()
	now := ts.clock()
	for k, pc := range ts.codes {
		if now.After(pc.expires) {
			delete(ts.codes, k)
		}
	}
	ts.codes[hashToken(code)] = pendingCode{deviceName: deviceName, expires: now.Add(pairingCodeTTL)}
	return code, nil
}

// ErrBadPairingCode is returned for an unknown, used or expired code.
var ErrBadPairingCode = errors.New("this pairing code is invalid, expired or already used; show a new QR code on the PC")

// ExchangePairingCode consumes code (whatever the outcome) and, if it
// was valid, issues the device token it stood for.
func (ts *TokenStore) ExchangePairingCode(code string) (string, error) {
	key := hashToken(code)
	ts.mu.Lock()
	pc, ok := ts.codes[key]
	delete(ts.codes, key)
	ts.mu.Unlock()
	if !ok || ts.clock().After(pc.expires) {
		return "", ErrBadPairingCode
	}
	_, token, err := ts.Issue(pc.deviceName)
	return token, err
}

// Revoke removes a device by ID, invalidating its token immediately.
func (ts *TokenStore) Revoke(id string) error {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	kept := make([]Device, 0, len(ts.devices))
	for _, d := range ts.devices {
		if d.ID != id {
			kept = append(kept, d)
		}
	}
	ts.devices = kept
	return ts.save()
}

// List returns all known devices (token hashes only).
func (ts *TokenStore) List() []Device {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	out := make([]Device, len(ts.devices))
	copy(out, ts.devices)
	return out
}

// Valid reports whether token matches a known, non-revoked device.
func (ts *TokenStore) Valid(token string) bool {
	_, ok := ts.lookup(token)
	return ok
}

// lookup returns the device token belongs to, comparing hashes in
// constant time against every device (no early return) so timing
// reveals nothing about which entry, if any, matched.
func (ts *TokenStore) lookup(token string) (Device, bool) {
	h := []byte(hashToken(token))
	ts.mu.Lock()
	defer ts.mu.Unlock()
	var found Device
	ok := false
	for _, d := range ts.devices {
		if subtle.ConstantTimeCompare([]byte(d.TokenHash), h) == 1 {
			found, ok = d, true
		}
	}
	return found, ok
}

// pairingExchangePath is the one route a not-yet-paired phone may call
// without a token: it carries its single-use pairing code instead.
const pairingExchangePath = "/api/runyx/pairing/exchange"

// Middleware enforces auth: other devices must use TLS and a bearer
// token; loopback requests may skip the token (LocalBypass) and are the
// human at this PC only with the admin secret.
func (ts *TokenStore) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		loopback := isLoopback(r.RemoteAddr)
		if !loopback && r.TLS == nil {
			http.Error(w, "this PC only accepts encrypted (HTTPS) connections from other devices; pair this device again from the Runyx app", http.StatusForbidden)
			return
		}
		if ts.LocalBypass && loopback && isGenuineLocalRequest(r) {
			given := r.Header.Get("X-Runyx-Admin")
			admin := ts.AdminSecret != "" && subtle.ConstantTimeCompare([]byte(given), []byte(ts.AdminSecret)) == 1
			next.ServeHTTP(w, r.WithContext(authctx.With(r.Context(), authctx.Principal{Local: true, Admin: admin})))
			return
		}
		if r.Method == http.MethodPost && r.URL.Path == pairingExchangePath {
			next.ServeHTTP(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if len(auth) <= len(prefix) || auth[:len(prefix)] != prefix {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		dev, ok := ts.lookup(auth[len(prefix):])
		if !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(authctx.With(r.Context(), authctx.Principal{DeviceID: dev.ID, DeviceName: dev.Name})))
	})
}

// isGenuineLocalRequest reports whether a request whose TCP connection
// came from loopback was actually addressed to a loopback hostname by
// the client -- not just routed there at the transport layer. Without
// this check, LocalBypass is a real vulnerability: any webpage open in
// the user's browser (any origin, no user interaction beyond having
// the tab open) can issue a cross-origin fetch() straight to
// http://127.0.0.1:<port>/..., or a page served from an
// attacker-registered domain that resolves to 127.0.0.1 (DNS
// rebinding) can make the browser believe it's same-origin -- either
// way the *connection* is loopback even though the *request* was never
// meant for this daemon. The trust model behind LocalBypass only holds
// if the client itself believed it was talking to localhost, which is
// exactly what the Host header (what DNS rebinding forges) and, when
// present, the Origin header (what a direct cross-origin fetch forges)
// report. If either names something other than a loopback host, the
// bypass is refused and a real bearer token is required instead --
// this never affects a genuinely remote client (paired phone, LAN
// access), since those were never loopback at the TCP layer and so
// never reached LocalBypass in the first place.
func isGenuineLocalRequest(r *http.Request) bool {
	if !isLoopbackHostPort(r.Host) {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !isLoopbackHostname(u.Hostname()) {
			return false
		}
	}
	// Browsers omit Origin on some cross-site requests (simple GETs,
	// navigations); Sec-Fetch-Site still reports them.
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
		return false
	}
	return true
}

func isLoopback(remoteAddr string) bool {
	host := remoteAddr
	if idx := lastColon(remoteAddr); idx >= 0 {
		host = remoteAddr[:idx]
	}
	return isLoopbackHostname(host)
}

func isLoopbackHostPort(hostport string) bool {
	host := hostport
	if idx := lastColon(hostport); idx >= 0 {
		host = hostport[:idx]
	}
	return isLoopbackHostname(host)
}

func isLoopbackHostname(host string) bool {
	host = trimBrackets(host)
	return host == "127.0.0.1" || host == "::1" || host == "localhost"
}

func lastColon(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ':' {
			return i
		}
	}
	return -1
}

func trimBrackets(s string) string {
	if len(s) >= 2 && s[0] == '[' && s[len(s)-1] == ']' {
		return s[1 : len(s)-1]
	}
	return s
}
