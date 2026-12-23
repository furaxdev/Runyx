package daemon

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/authctx"
)

// A real listener on a real port, serving both plain HTTP and TLS, with
// a client that pins the certificate fingerprint the way the phones do.
func TestSniffListenerServesPlainAndPinnedTLSOnOnePort(t *testing.T) {
	cert, fp, err := loadOrCreateCert(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inner, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln := newSniffListener(inner, &tls.Config{Certificates: []tls.Certificate{cert}})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			io.WriteString(w, "tls")
		} else {
			io.WriteString(w, "plain")
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	addr := inner.Addr().String()

	get := func(c *http.Client, url string) string {
		t.Helper()
		resp, err := c.Get(url)
		if err != nil {
			t.Fatalf("GET %s: %v", url, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := get(http.DefaultClient, "http://"+addr+"/"); got != "plain" {
		t.Errorf("plain HTTP got %q", got)
	}

	pinned := func(want string) *http.Client {
		return &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{
			InsecureSkipVerify: true,
			VerifyPeerCertificate: func(raw [][]byte, _ [][]*x509.Certificate) error {
				sum := sha256.Sum256(raw[0])
				if hex.EncodeToString(sum[:]) != want {
					return errors.New("fingerprint mismatch")
				}
				return nil
			},
		}}}
	}
	if got := get(pinned(fp), "https://"+addr+"/"); got != "tls" {
		t.Errorf("pinned TLS got %q", got)
	}
	if _, err := pinned(strings.Repeat("0", 64)).Get("https://" + addr + "/"); err == nil {
		t.Error("a client pinning a different fingerprint connected anyway")
	}

	// A client that connects and says nothing must not block others.
	idle, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	done := make(chan string, 1)
	go func() { done <- get(http.DefaultClient, "http://"+addr+"/") }()
	select {
	case got := <-done:
		if got != "plain" {
			t.Errorf("request behind an idle connection got %q", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("an idle connection blocked the accept loop")
	}
}

func TestCertIsReusedAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	_, fp1, err := loadOrCreateCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, fp2, err := loadOrCreateCert(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fp1 != fp2 || len(fp1) != 64 {
		t.Errorf("fingerprint changed across loads (%s vs %s): paired phones would all break", fp1, fp2)
	}
	if info, err := os.Stat(filepath.Join(dir, "tls_key.pem")); err == nil && info.Mode().Perm() != 0o600 {
		t.Errorf("TLS key mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestPairingCodeIsSingleUseAndExpires(t *testing.T) {
	ts, _ := NewTokenStore(t.TempDir())
	now := time.Now()
	ts.now = func() time.Time { return now }

	code, err := ts.IssuePairingCode("phone")
	if err != nil {
		t.Fatal(err)
	}
	token, err := ts.ExchangePairingCode(code)
	if err != nil || !ts.Valid(token) {
		t.Fatalf("exchange: token %q err %v", token, err)
	}
	if _, err := ts.ExchangePairingCode(code); !errors.Is(err, ErrBadPairingCode) {
		t.Errorf("second exchange of the same code: err = %v, want ErrBadPairingCode", err)
	}

	code, _ = ts.IssuePairingCode("phone")
	now = now.Add(pairingCodeTTL + time.Second)
	if _, err := ts.ExchangePairingCode(code); !errors.Is(err, ErrBadPairingCode) {
		t.Errorf("exchange after expiry: err = %v, want ErrBadPairingCode", err)
	}
	if ts.Valid(code) {
		t.Error("a pairing code must never work as a bearer token")
	}
}

func TestTokensStoredOnlyAsHashesAndLegacyMigrated(t *testing.T) {
	dir := t.TempDir()
	legacy := `[{"id":"old1","name":"old phone","token":"runyx_legacytoken","created_at":"2026-01-01T00:00:00Z"}]`
	if err := os.WriteFile(filepath.Join(dir, "devices.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	ts, err := NewTokenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !ts.Valid("runyx_legacytoken") {
		t.Error("a device paired before hashing must keep working")
	}
	_, token, _ := ts.Issue("new phone")
	data, _ := os.ReadFile(filepath.Join(dir, "devices.json"))
	if strings.Contains(string(data), "runyx_legacytoken") || strings.Contains(string(data), token) {
		t.Errorf("devices.json still contains a plaintext token:\n%s", data)
	}
	var devs []map[string]any
	json.Unmarshal(data, &devs)
	if len(devs) != 2 || devs[0]["token_hash"] == "" {
		t.Errorf("devices.json = %s, want two hashed devices", data)
	}
}

func TestMiddlewareTLSAdminAndExchange(t *testing.T) {
	ts, _ := NewTokenStore(t.TempDir())
	ts.AdminSecret = "s3cret"
	var got authctx.Principal
	var reached bool
	h := ts.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		got = authctx.From(r)
	}))
	do := func(remote, method, path string, tlsOn bool, headers map[string]string) int {
		reached, got = false, authctx.Principal{}
		req := httptest.NewRequest(method, path, nil)
		req.RemoteAddr = remote
		req.Host = "127.0.0.1:11535"
		if tlsOn {
			req.TLS = &tls.ConnectionState{}
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	_, token, _ := ts.Issue("phone")
	if code := do("192.168.1.50:1", "GET", "/api/tags", false, map[string]string{"Authorization": "Bearer " + token}); code != http.StatusForbidden || reached {
		t.Errorf("plain HTTP from the LAN with a valid token: status %d reached %v, want 403", code, reached)
	}
	do("192.168.1.50:1", "GET", "/api/tags", true, map[string]string{"Authorization": "Bearer " + token})
	if !reached || got.DeviceName != "phone" || got.Admin {
		t.Errorf("TLS + token: reached %v principal %+v", reached, got)
	}

	do("127.0.0.1:1", "GET", "/api/tags", false, nil)
	if !reached || !got.Local || got.Admin {
		t.Errorf("loopback without the admin secret: principal %+v, want Local but not Admin", got)
	}
	do("127.0.0.1:1", "GET", "/api/tags", false, map[string]string{"X-Runyx-Admin": "wrong"})
	if got.Admin {
		t.Error("a wrong admin secret was accepted")
	}
	do("127.0.0.1:1", "GET", "/api/tags", false, map[string]string{"X-Runyx-Admin": "s3cret"})
	if !got.Admin {
		t.Error("the right admin secret was not accepted")
	}

	do("192.168.1.50:1", "POST", "/api/runyx/pairing/exchange", true, nil)
	if !reached || got.DeviceID != "" {
		t.Errorf("pairing exchange without a token must reach its handler unauthenticated: reached %v principal %+v", reached, got)
	}
	if code := do("192.168.1.50:1", "GET", "/api/runyx/pairing/exchange", true, nil); code != http.StatusUnauthorized {
		t.Errorf("only POST to the exchange route skips the token: GET got %d", code)
	}
}

func TestAdminSecretFile(t *testing.T) {
	dir := t.TempDir()
	secret, err := writeAdminSecret(dir)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ReadAdminSecret(dir)
	if err != nil || again != secret || len(secret) != 64 {
		t.Fatalf("ReadAdminSecret = %q, %v; want %q", again, err, secret)
	}
	if info, _ := os.Stat(AdminSecretPath(dir)); info.Mode().Perm() != 0o600 {
		t.Errorf("admin.token mode = %v, want 0600", info.Mode().Perm())
	}
	if next, _ := writeAdminSecret(dir); next == secret {
		t.Error("a new boot must get a new admin secret")
	}
	if u := AdminURL("http://127.0.0.1:11535/", "abc"); u != "http://127.0.0.1:11535/#admin=abc" {
		t.Errorf("AdminURL = %q", u)
	}
}
