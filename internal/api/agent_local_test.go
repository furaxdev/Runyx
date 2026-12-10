package api

import (
	"context"
	"net/http"
	"os/exec"
	"testing"

	"github.com/furaxdev/runyx/internal/agent"
	"github.com/furaxdev/runyx/internal/interpreter"
)

func TestUndoAndInterpreterRequireLocal(t *testing.T) {
	ag := agent.New(agent.Policy{WorkDir: t.TempDir()}, nil)
	mux := http.NewServeMux()
	(&AgentExtras{Agent: ag, Interpreter: &interpreter.Interpreter{WorkDir: t.TempDir()}}).RegisterAgent(mux)

	if rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/agent/undo", map[string]string{"SnapshotID": "HEAD"}); rec.Code != http.StatusForbidden {
		t.Errorf("undo from device: status = %d, want 403", rec.Code)
	}
	if rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/interpreter/run", map[string]string{"Code": "print(1)"}); rec.Code != http.StatusForbidden {
		t.Errorf("interpreter/run from device: status = %d, want 403", rec.Code)
	}
}

func TestUndoRefusesUnknownSnapshot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	ag := agent.New(agent.Policy{WorkDir: t.TempDir()}, func(context.Context, agent.Request) (bool, agent.ApprovalScope) {
		return true, agent.ApprovalOnce
	})
	mux := http.NewServeMux()
	(&AgentExtras{Agent: ag}).RegisterAgent(mux)
	if rec := doJSON(t, mux, "POST", "/api/runyx/agent/undo", map[string]string{"SnapshotID": "HEAD~1"}); rec.Code != http.StatusBadRequest {
		t.Errorf("undo of unknown ref: status = %d, want 400", rec.Code)
	}
}
