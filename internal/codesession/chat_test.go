package codesession

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPChatSendsToolsAndParsesToolCalls(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		// llama-server sends content: null alongside tool_calls.
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":null,"tool_calls":[{"id":"c1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"a\"}"}}]}}]}`)
	}))
	defer srv.Close()

	chat := HTTPChat(srv.Client(), func(context.Context, string) (string, error) { return srv.URL, nil })
	m, _, _, _, _ := setup(t)
	reply, err := chat(context.Background(), "m", []Message{{Role: "user", Content: "hi"}}, m.registry("x", t.TempDir(), "m", nil).Defs())
	if err != nil {
		t.Fatal(err)
	}
	if len(reply.ToolCalls) != 1 || reply.ToolCalls[0].Function.Name != "read_file" || reply.Content != "" {
		t.Fatalf("reply = %+v", reply)
	}
	if got["stream"] != false || got["model"] != "m" {
		t.Fatalf("request = %v", got)
	}
	tools, _ := got["tools"].([]any)
	if len(tools) != 4 {
		t.Fatalf("sent %d tools, want 4", len(tools))
	}
}

func TestHTTPChatReportsModelErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	chat := HTTPChat(srv.Client(), func(context.Context, string) (string, error) { return srv.URL, nil })
	if _, err := chat(context.Background(), "m", nil, nil); err == nil || !strings.Contains(err.Error(), "500") {
		t.Fatalf("err = %v", err)
	}
}
