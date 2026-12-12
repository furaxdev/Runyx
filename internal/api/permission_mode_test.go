package api

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/furaxdev/runyx/internal/approval"
)

func TestPermissionModeOnlyChangeableFromThePC(t *testing.T) {
	modes, err := approval.OpenModeStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(&PermissionModeExtras{Modes: modes}).RegisterPermissionMode(mux)

	if rec := doJSONAsDevice(t, mux, "PUT", "/api/runyx/permission-mode", map[string]string{"Mode": "bypass"}); rec.Code != http.StatusForbidden {
		t.Fatalf("a paired device setting bypass: status %d, want 403", rec.Code)
	}
	if got := modes.Get().Mode; got != approval.ModeAsk {
		t.Fatalf("mode after a refused device request = %s, want ask", got)
	}

	rec := doJSONAsDevice(t, mux, "GET", "/api/runyx/permission-mode", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("a paired device reading the mode: status %d, want 200", rec.Code)
	}

	rec = doJSON(t, mux, "PUT", "/api/runyx/permission-mode", map[string]string{"Mode": "auto"})
	if rec.Code != http.StatusOK {
		t.Fatalf("the PC setting auto: status %d, body %s", rec.Code, rec.Body.String())
	}
	var st approval.ModeState
	json.Unmarshal(rec.Body.Bytes(), &st)
	if st.Mode != approval.ModeAuto {
		t.Errorf("response mode = %s, want auto", st.Mode)
	}
	if rec := doJSON(t, mux, "PUT", "/api/runyx/permission-mode", map[string]string{"Mode": "root"}); rec.Code != http.StatusBadRequest {
		t.Errorf("unknown mode: status %d, want 400", rec.Code)
	}
}
