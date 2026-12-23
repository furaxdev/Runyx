package api

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/approval"
	"github.com/furaxdev/runyx/internal/codesession"
	"github.com/furaxdev/runyx/internal/tools"
)

func codeMux(t *testing.T, reply codesession.Message) (*http.ServeMux, *approval.Queue) {
	t.Helper()
	root := t.TempDir()
	_ = os.Mkdir(filepath.Join(root, "app"), 0o755)
	q := approval.NewQueue()
	sent := false
	chat := func(context.Context, string, []codesession.Message, []tools.Def) (codesession.Message, error) {
		if !sent {
			sent = true
			return reply, nil
		}
		return codesession.Message{Role: "assistant", Content: "ok"}, nil
	}
	m, err := codesession.Open(root, t.TempDir(), chat, q, nil)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	(&CodeExtras{Manager: m, Approvals: q}).RegisterCode(mux)
	return mux, q
}

func waitSettled(t *testing.T, mux *http.ServeMux, id string) {
	t.Helper()
	for i := 0; i < 500; i++ {
		var s codesession.Session
		rec := doJSON(t, mux, "GET", "/api/runyx/code/sessions/"+id, nil)
		_ = json.Unmarshal(rec.Body.Bytes(), &s)
		if s.Status == codesession.StatusIdle || s.Status == codesession.StatusError {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session never settled")
}

func toolCall(name, args string) codesession.Message {
	var c tools.ToolCall
	c.ID, c.Type = "c1", "function"
	c.Function.Name, c.Function.Arguments = name, args
	return codesession.Message{Role: "assistant", ToolCalls: []tools.ToolCall{c}}
}

func pendingOf(t *testing.T, q *approval.Queue) approval.Request {
	t.Helper()
	for i := 0; i < 500; i++ {
		if l := q.List(); len(l) > 0 {
			return l[0]
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no pending approval")
	return approval.Request{}
}

func TestCodeSessionPhoneCanApproveAWrite(t *testing.T) {
	mux, q := codeMux(t, toolCall("write_file", `{"path":"a.txt","content":"x"}`))
	rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions", map[string]string{"project": "app", "model": "m", "prompt": "go"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	var s codesession.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	if s.Origin != "Test phone" {
		t.Fatalf("origin = %q", s.Origin)
	}
	req := pendingOf(t, q)
	rec = doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions/"+s.ID+"/approvals/"+req.ID, map[string]bool{"allow": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body)
	}
	rec = doJSONAsDevice(t, mux, "GET", "/api/runyx/code/sessions/"+s.ID+"/approvals/"+req.ID, nil)
	if rec.Code == http.StatusOK {
		t.Fatal("GET on the decide route should not exist")
	}
	waitSettled(t, mux, s.ID)
}

func TestCodeSessionPhoneCannotApproveRiskyCode(t *testing.T) {
	mux, q := codeMux(t, toolCall("run_command", `{"command":"python3","args":["-c","print(1)"]}`))
	rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions", map[string]string{"project": "app", "model": "m", "prompt": "go"})
	var s codesession.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	req := pendingOf(t, q)
	rec = doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions/"+s.ID+"/approvals/"+req.ID, map[string]bool{"allow": true})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("phone approved risky code: %d %s", rec.Code, rec.Body)
	}
	// Refusing is always allowed, from anywhere.
	rec = doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions/"+s.ID+"/approvals/"+req.ID, map[string]bool{"allow": false})
	if rec.Code != http.StatusOK {
		t.Fatalf("phone refusal = %d %s", rec.Code, rec.Body)
	}
	waitSettled(t, mux, s.ID)
}

func TestCodeSessionApprovalMustBelongToTheSession(t *testing.T) {
	mux, q := codeMux(t, toolCall("write_file", `{"path":"a.txt","content":"x"}`))
	rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions", map[string]string{"project": "app", "model": "m", "prompt": "go"})
	var s codesession.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	rec = doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions/"+s.ID+"/approvals/not-in-this-session", map[string]bool{"allow": true})
	if rec.Code == http.StatusOK {
		t.Fatal("approved an id that is not this session's")
	}
	req := pendingOf(t, q)
	_ = q.Resolve(req.ID, req.Hash, approval.Decision{Allow: false, Scope: approval.ScopeDenied})
	waitSettled(t, mux, s.ID)
}

func TestCodeOffAnswers503(t *testing.T) {
	mux := http.NewServeMux()
	(&CodeExtras{}).RegisterCode(mux)
	if rec := doJSON(t, mux, "GET", "/api/runyx/code/sessions", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("sessions = %d", rec.Code)
	}
	rec := doJSON(t, mux, "GET", "/api/runyx/code/status", nil)
	if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("status = %d", rec.Code)
	}
}

func TestCodeSessionLongPollWakesOnChange(t *testing.T) {
	mux, q := codeMux(t, toolCall("write_file", `{"path":"a.txt","content":"x"}`))
	rec := doJSONAsDevice(t, mux, "POST", "/api/runyx/code/sessions", map[string]string{"project": "app", "model": "m", "prompt": "go"})
	var s codesession.Session
	_ = json.Unmarshal(rec.Body.Bytes(), &s)
	req := pendingOf(t, q)
	rec = doJSONAsDevice(t, mux, "GET", "/api/runyx/code/sessions/"+s.ID, nil)
	_ = json.Unmarshal(rec.Body.Bytes(), &s)

	done := make(chan codesession.Session, 1)
	go func() {
		var got codesession.Session
		r := doJSONAsDevice(t, mux, "GET", "/api/runyx/code/sessions/"+s.ID+"?wait=1&version="+strconv.Itoa(s.Version), nil)
		_ = json.Unmarshal(r.Body.Bytes(), &got)
		done <- got
	}()
	select {
	case <-done:
		t.Fatal("long poll returned before anything changed")
	case <-time.After(200 * time.Millisecond):
	}
	_ = q.Resolve(req.ID, req.Hash, approval.Decision{Allow: true, Scope: approval.ScopeOnce})
	select {
	case got := <-done:
		if got.Version <= s.Version {
			t.Fatalf("version %d not newer than %d", got.Version, s.Version)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("long poll did not wake up")
	}
	waitSettled(t, mux, s.ID)
}
