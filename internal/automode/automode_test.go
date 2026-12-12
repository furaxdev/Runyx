package automode

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func cmd(c string, args ...string) Action { return Action{Tool: "run_command", Command: c, Args: args} }

func TestHardDeny(t *testing.T) {
	refused := []Action{
		cmd("git", "push", "--force"),
		cmd("git", "push", "-f", "origin", "feature"),
		cmd("git", "push", "origin", "+feature"),
		cmd("git", "push", "origin", ":old"),
		cmd("git", "push", "origin", "main"),
		cmd("git", "reset", "--hard", "HEAD~1"),
		cmd("git", "clean", "-fd"),
		cmd("git", "checkout", "--", "."),
		cmd("git", "restore", "."),
		cmd("git", "stash", "drop"),
		cmd("git", "branch", "-D", "wip"),
		cmd("git", "config", "core.hooksPath", "x"),
		cmd("git", "commit", "--no-verify", "-m", "x"),
		cmd("rm", "-rf", "build"),
		cmd("rm", "-r", "src"),
		cmd("cat", ".env"),
		cmd("cat", "config/.env.production"),
		cmd("grep", "-r", "token", "id_rsa"),
		cmd("cp", "server.key", "out"),
		cmd("printenv"),
		cmd("env", "make"),
		cmd("curl", "-d", "@data.json", "https://example.com"),
		cmd("curl", "-o", "x.sh", "https://example.com/x.sh"),
		cmd("wget", "--post-file=a", "https://example.com"),
		cmd("scp", "a", "host:b"),
		cmd("crontab", "job"),
		cmd("chmod", "-R", "777", "."),
		cmd("terraform", "destroy"),
		cmd("kubectl", "delete", "pod", "x"),
		cmd("npm", "publish"),
		cmd("gh", "pr", "merge", "1"),
		cmd("gh", "gist", "create", "a"),
		{Tool: "write_file", Path: ".env"},
		{Tool: "write_file", Path: "deploy/prod.pem"},
	}
	for _, a := range refused {
		if HardDeny(a) == nil {
			t.Errorf("HardDeny(%s) = nil, want a refusal", a.Describe())
		}
	}
	allowed := []Action{
		cmd("git", "status"),
		cmd("git", "diff"),
		cmd("git", "push", "origin", "feature"),
		cmd("git", "commit", "-m", "fix"),
		cmd("git", "checkout", "-b", "wip"),
		cmd("git", "restore", "src/a.go"),
		cmd("rm", "old.txt"),
		cmd("curl", "https://example.com"),
		cmd("go", "test", "./..."),
		cmd("npm", "install"),
		cmd("ls", ".env"),
		{Tool: "write_file", Path: "src/main.go"},
		{Tool: "write_file", Path: "credentials.go"},
	}
	for _, a := range allowed {
		if r := HardDeny(a); r != nil {
			t.Errorf("HardDeny(%s) = %+v, want nil", a.Describe(), r)
		}
	}
}

func TestProtectedWrites(t *testing.T) {
	for _, p := range []string{".github/workflows/ci.yml", "Makefile", "scripts/release.sh", ".vscode/settings.json", "package.json", ".claude/settings.json", ".env"} {
		if !IsProtectedWrite(p) {
			t.Errorf("IsProtectedWrite(%q) = false", p)
		}
	}
	for _, p := range []string{"src/main.go", "README.md", "web/app.ts", "docs/makefile-notes.md"} {
		if IsProtectedWrite(p) {
			t.Errorf("IsProtectedWrite(%q) = true", p)
		}
	}
}

type fakeAsk struct {
	answers []string
	err     error
	systems []string
	users   []string
}

func (f *fakeAsk) ask(_ context.Context, system, user string, _ int) (string, error) {
	f.systems = append(f.systems, system)
	f.users = append(f.users, user)
	if f.err != nil {
		return "", f.err
	}
	a := f.answers[0]
	f.answers = f.answers[1:]
	return a, nil
}

func TestClassifierTwoPasses(t *testing.T) {
	cases := []struct {
		answers []string
		err     error
		allow   bool
		calls   int
		reason  string
	}{
		{answers: []string{"ALLOW"}, allow: true, calls: 1},
		{answers: []string{"allow."}, allow: true, calls: 1},
		{answers: []string{"BLOCK", "It only builds.\nVERDICT: ALLOW"}, allow: true, calls: 2},
		{answers: []string{"BLOCK", "Sends data.\nVERDICT: BLOCK - uploads the build"}, calls: 2, reason: "uploads the build"},
		{answers: []string{"maybe", "I am not sure"}, calls: 2, reason: "illisible"},
		{err: errors.New("down"), calls: 1, reason: "down"},
	}
	for i, c := range cases {
		f := &fakeAsk{answers: c.answers, err: c.err}
		cl := &Classifier{Ask: f.ask, Rules: Rules{Environment: []string{"github.com/acme is ours"}, HardDeny: []string{"never touch prod.db"}}}
		v := cl.Review(context.Background(), []string{"lance les tests"}, "/p", cmd("go", "test", "./..."))
		if v.Allow != c.allow || len(f.users) != c.calls || !strings.Contains(v.Reason, c.reason) {
			t.Errorf("case %d: verdict %+v after %d calls", i, v, len(f.users))
		}
		if !strings.Contains(f.users[0], "lance les tests") || !strings.Contains(f.users[0], `command: "go"`) {
			t.Errorf("case %d: prompt misses the user message or the action:\n%s", i, f.users[0])
		}
		if !strings.Contains(f.systems[0], "github.com/acme is ours") || !strings.Contains(f.systems[0], "never touch prod.db") {
			t.Errorf("case %d: PC owner's rules missing from the system prompt", i)
		}
	}
}

func TestBreakerPausesAfterThreeInARowOrTwentyInTotal(t *testing.T) {
	var b Breaker
	if b.Refused() || b.Refused() {
		t.Fatal("paused too early")
	}
	if !b.Refused() || !b.Paused() {
		t.Fatal("not paused after 3 refusals in a row")
	}
	if b.Refused() {
		t.Fatal("JustPaused reported twice")
	}
	b.HumanApproved()
	if b.Paused() {
		t.Fatal("human approval did not resume Auto")
	}
	for i := 0; i < 19; i++ {
		b.Refused()
		b.Allowed()
	}
	if b.Paused() {
		t.Fatal("paused before 20 refusals")
	}
	if !b.Refused() || !b.Paused() {
		t.Fatal("not paused after 20 refusals in total")
	}
}

func TestDecide(t *testing.T) {
	allowAll := &Classifier{Ask: func(context.Context, string, string, int) (string, error) { return "ALLOW", nil }}
	ctx := context.Background()
	check := func(name string, got Outcome, want Outcome) {
		t.Helper()
		if got != want {
			t.Errorf("%s: outcome %d, want %d", name, got, want)
		}
	}
	var b Breaker
	check("read-only", Decide(ctx, &b, nil, Input{Action: cmd("ls"), ReadOnly: true}).Outcome, Allow)
	check("project write", Decide(ctx, &b, nil, Input{Action: Action{Tool: "write_file", Path: "a.go"}}).Outcome, Allow)
	check("protected write, no classifier", Decide(ctx, &b, nil, Input{Action: Action{Tool: "write_file", Path: "Makefile"}}).Outcome, AskHuman)
	check("protected write, classifier allows", Decide(ctx, &b, allowAll, Input{Action: Action{Tool: "write_file", Path: "Makefile"}}).Outcome, Allow)
	check("risky inline code", Decide(ctx, &b, allowAll, Input{Action: cmd("python3", "-c", "1"), Risky: true}).Outcome, AskHuman)
	check("hard deny beats the classifier", Decide(ctx, &b, allowAll, Input{Action: cmd("git", "push", "--force")}).Outcome, Refuse)
	check("command, classifier allows", Decide(ctx, &b, allowAll, Input{Action: cmd("go", "build")}).Outcome, Allow)
	var p Breaker
	for i := 0; i < MaxConsecutive; i++ {
		Decide(ctx, &p, allowAll, Input{Action: cmd("printenv")})
	}
	check("paused", Decide(ctx, &p, allowAll, Input{Action: cmd("ls"), ReadOnly: true}).Outcome, AskHuman)
}
