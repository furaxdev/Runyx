package daemon

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestChain(t *testing.T) http.Handler {
	t.Helper()
	ts, err := NewTokenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusRequestEntityTooLarge)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	return securityHeaders(limitRequestBody(ts.Middleware(inner)))
}

func localRequest(method, path string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, path, body)
	req.RemoteAddr = "127.0.0.1:54321"
	req.Host = "127.0.0.1:11535"
	return req
}

func TestSecurityHeadersOnEveryResponse(t *testing.T) {
	h := newTestChain(t)
	ok := localRequest("GET", "/", nil)
	denied := httptest.NewRequest("GET", "/api/tags", nil)
	denied.RemoteAddr = "192.168.1.5:5000"
	for _, req := range []*http.Request{ok, denied} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		want := map[string]string{
			"Content-Security-Policy":    contentSecurityPolicy,
			"X-Frame-Options":            "DENY",
			"X-Content-Type-Options":     "nosniff",
			"Referrer-Policy":            "no-referrer",
			"Cross-Origin-Opener-Policy": "same-origin",
		}
		for k, v := range want {
			if got := rec.Header().Get(k); got != v {
				t.Errorf("%s (status %d): %s = %q, want %q", req.RemoteAddr, rec.Code, k, got, v)
			}
		}
	}
	if !strings.Contains(contentSecurityPolicy, "frame-ancestors 'none'") {
		t.Error("CSP must forbid framing")
	}
}

func TestRequestBodyLimits(t *testing.T) {
	h := newTestChain(t)
	big := strings.Repeat("a", maxRequestBody+1)
	cases := []struct {
		name, path string
		chunked    bool
		want       int
	}{
		{"default route, declared length", "/api/chat", false, http.StatusRequestEntityTooLarge},
		{"default route, chunked", "/api/chat", true, http.StatusRequestEntityTooLarge},
		{"upload route", "/api/runyx/attachments", false, http.StatusOK},
		{"voice upload route", "/api/runyx/voice/transcribe", true, http.StatusOK},
	}
	for _, c := range cases {
		req := localRequest("POST", c.path, strings.NewReader(big))
		if c.chunked {
			req.ContentLength = -1
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: status = %d, want %d", c.name, rec.Code, c.want)
		}
	}

	req := localRequest("POST", "/api/runyx/attachments", nil)
	req.ContentLength = maxUploadBody + 1
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("upload over the upload cap: status = %d, want 413", rec.Code)
	}
}
