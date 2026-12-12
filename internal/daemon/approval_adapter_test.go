package daemon

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/furaxdev/runyx/internal/agent"
	"github.com/furaxdev/runyx/internal/approval"
)

func TestApprovalAdapterQuotesDetail(t *testing.T) {
	q := approval.NewQueue()
	modes, _ := approval.OpenModeStore(t.TempDir())
	ask := approvalAdapter(q, modes)
	done := make(chan bool, 1)
	go func() {
		ok, _ := ask(context.Background(), agent.Request{
			Command: "rm",
			Args:    []string{"-rf", "build\nworkdir: /safe", "a b", "evil‮txt.exe", "zero​width"},
			WorkDir: "/home/u/proj",
			Reason:  "clean\nreason: harmless",
		})
		done <- ok
	}()

	var reqs []approval.Request
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if reqs = q.List(); len(reqs) == 1 {
			break
		}
	}
	if len(reqs) != 1 {
		t.Fatal("approval request never appeared")
	}
	detail := reqs[0].Detail
	want := "command: \"rm\"\n" +
		"args: [\"-rf\", \"build\\nworkdir: /safe\", \"a b\", \"evil\\u202etxt.exe\", \"zero\\u200bwidth\"]\n" +
		"workdir: \"/home/u/proj\"\n" +
		"reason: \"clean\\nreason: harmless\""
	if detail != want {
		t.Errorf("detail =\n%s\nwant\n%s", detail, want)
	}
	if n := strings.Count(detail, "\n"); n != 3 {
		t.Errorf("detail has %d line breaks, want exactly 3 (one per field)", n)
	}
	if strings.ContainsAny(detail, "‮​") {
		t.Error("invisible/bidi characters must be escaped, not passed through")
	}

	if err := q.Resolve(reqs[0].ID, reqs[0].Hash, approval.Decision{Allow: false, Scope: approval.ScopeDenied}); err != nil {
		t.Fatal(err)
	}
	if <-done {
		t.Error("denied request must not be allowed")
	}
}
