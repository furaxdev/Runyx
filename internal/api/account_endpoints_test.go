package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/furaxdev/runyx/internal/account"
	"github.com/furaxdev/runyx/internal/authctx"
)

func TestAccountRoutes(t *testing.T) {
	acct, err := account.Open(account.Config{}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(&AccountExtras{Account: acct}).RegisterAccount(mux)
	do := func(method, path, body string, p authctx.Principal) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req = req.WithContext(authctx.With(req.Context(), p))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	phone := authctx.Principal{DeviceID: "d1"}
	pc := authctx.Principal{Local: true, Admin: true}

	if rec := do("GET", "/api/runyx/account", "", phone); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"plan":"free"`) || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("status for a phone = %d %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"/api/runyx/account/code", "/api/runyx/account/verify", "/api/runyx/account/logout", "/api/runyx/account/checkout", "/api/runyx/account/enable"} {
		if rec := do("POST", path, `{}`, phone); rec.Code != http.StatusForbidden {
			t.Errorf("%s from a phone = %d, want 403", path, rec.Code)
		}
	}
	if rec := do("POST", "/api/runyx/account/code", `{"email":"me@example.com"}`, pc); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code with cloud disabled = %d %s", rec.Code, rec.Body)
	}
}
