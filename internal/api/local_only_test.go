package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/desktopcontrol"
)

// TestPairedDeviceCannotSelfApprove reproduces the audit's critical
// finding: a paired device requests Desktop Control, then tries to
// list and decide its own pending approval. Both must be refused, and
// the request must stay pending until the human at the PC decides.
func TestPairedDeviceCannotSelfApprove(t *testing.T) {
	q := approval.NewQueue()
	mux := http.NewServeMux()
	(&AgentExtras{Approvals: q}).RegisterAgent(mux)
	(&DesktopExtras{Manager: desktopcontrol.NewManager(&stubController{}, q)}).RegisterDesktop(mux)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go q.Submit(ctx, approval.NewRequest("desktop_control", "phone wants control", "detail"))
	deadline := time.Now().Add(2 * time.Second)
	for len(q.List()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	pending := q.List()
	if len(pending) != 1 {
		t.Fatalf("expected one pending request, got %d", len(pending))
	}

	if rec := doJSONAsDevice(t, mux, "GET", "/api/runyx/approvals", nil); rec.Code != http.StatusForbidden {
		t.Errorf("device listing approvals: status %d, want 403", rec.Code)
	}
	rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/approvals/"+pending[0].ID+"/decide", map[string]any{"Hash": pending[0].Hash, "Allow": true})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("device deciding an approval: status %d, want 403", rec.Code)
	}
	if len(q.List()) != 1 {
		t.Fatal("the request was resolved by a paired device; it must stay pending for the human at the PC")
	}

	rec = doJSON(t, mux, "POST", "/api/runyx/approvals/"+pending[0].ID+"/decide", map[string]any{"Hash": pending[0].Hash, "Allow": false})
	if rec.Code != http.StatusOK {
		t.Errorf("the human at the PC deciding: status %d, want 200", rec.Code)
	}
}

func TestPairedDeviceCannotManageDevicesOrPairing(t *testing.T) {
	mux := http.NewServeMux()
	(&PermissionsCenter{}).RegisterPermissions(mux)
	(&VoiceExtras{PairHost: "192.168.1.10", PairPort: 11535, IssuePairingCode: func(string) (string, error) { return "t", nil }}).RegisterVoice(mux)

	for _, c := range []struct{ method, path string }{
		{"GET", "/api/runyx/permissions"},
		{"DELETE", "/api/runyx/permissions/devices/some-id"},
		{"POST", "/api/runyx/pairing/qrcode"},
		{"POST", "/api/runyx/pairing/qrcode-matrix"},
	} {
		if rec := doJSONAsDevice(t, mux, c.method, c.path, map[string]string{"DeviceName": "x"}); rec.Code != http.StatusForbidden {
			t.Errorf("%s %s from a paired device: status %d, want 403", c.method, c.path, rec.Code)
		}
	}
}

func TestPairedDeviceCannotDeleteConversations(t *testing.T) {
	mux, hist := newTestMux(t)
	conv, err := hist.NewConversation("keep me", "m", "")
	if err != nil {
		t.Fatal(err)
	}
	if rec := doJSONAsDevice(t, mux, "DELETE", "/api/runyx/conversations/"+conv.ID, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("a paired device deleting a conversation: status %d, want 403", rec.Code)
	}
	if rec := doJSON(t, mux, "DELETE", "/api/runyx/conversations/"+conv.ID, nil); rec.Code != http.StatusNoContent {
		t.Errorf("the PC deleting a conversation: status %d, want 204", rec.Code)
	}
}
