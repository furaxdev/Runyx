package agent

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMatchesDeniedCatchesPathVariants guards the actual vulnerability
// fixed here: a plain `exe == deny` string comparison lets "sudo" be
// refused while "/bin/sudo", "./sudo", and "SUDO.EXE" -- the exact
// same program -- sail through to the approval prompt, defeating the
// "no sudo, ever, no prompt" guarantee nonNegotiableDenyPrefixes exists
// to give.
func TestMatchesDeniedCatchesPathVariants(t *testing.T) {
	deny := []string{"sudo", "doas", "su"}
	mustDeny := []string{"sudo", "/bin/sudo", "/usr/bin/sudo", "./sudo", "../sudo", "SUDO", "Sudo.exe", "sudo.exe", "doas", "/sbin/doas", "su", "/bin/su"}
	for _, exe := range mustDeny {
		if !matchesDenied(exe, deny) {
			t.Errorf("matchesDenied(%q) = false, want true (bypasses the deny-list)", exe)
		}
	}
}

func TestMatchesDeniedAllowsUnrelatedCommands(t *testing.T) {
	deny := []string{"sudo", "doas", "su"}
	mustAllow := []string{"echo", "git", "sudoku", "subversion", "sue", "ls"}
	for _, exe := range mustAllow {
		if matchesDenied(exe, deny) {
			t.Errorf("matchesDenied(%q) = true, want false (not actually denied, just shares a prefix)", exe)
		}
	}
}

func TestPolicyValidateRefusesSudoPathVariant(t *testing.T) {
	p := Policy{WorkDir: t.TempDir()}
	cases := []string{"/bin/sudo", "./sudo", "SUDO.EXE"}
	for _, exe := range cases {
		if err := p.Validate(Request{Command: exe, WorkDir: p.WorkDir}); err == nil {
			t.Errorf("Validate(%q): expected refusal, got nil error", exe)
		}
	}
}

func TestPolicyValidateRefusesConfiguredDenyPathVariant(t *testing.T) {
	p := Policy{WorkDir: t.TempDir(), DenyPrefixes: []string{"curl"}}
	if err := p.Validate(Request{Command: "/usr/bin/curl", WorkDir: p.WorkDir}); err == nil {
		t.Error("expected a configured deny prefix to also catch an absolute-path variant")
	}
}

func TestPolicyValidateRefusesEscapes(t *testing.T) {
	parent := t.TempDir()
	work := filepath.Join(parent, "work")
	evil := filepath.Join(parent, "workevil")
	for _, d := range []string{work, evil} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(evil, filepath.Join(work, "link")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	p := Policy{WorkDir: work}
	cases := []Request{
		{Command: "cat", Args: []string{filepath.Join(evil, "secret")}},
		{Command: "cat", Args: []string{"/etc/passwd"}},
		{Command: "cat", Args: []string{"../workevil/secret"}},
		{Command: "cp", Args: []string{"a", "--target-directory=/etc"}},
		{Command: "cp", Args: []string{"a", "--target-directory=../workevil"}},
		{Command: "cat", Args: []string{"~/.ssh/id_rsa"}},
		{Command: "cat", Args: []string{"~"}},
		{Command: "cat", Args: []string{"~root/.bashrc"}},
		{Command: "cat", Args: []string{"link/secret"}},
		{Command: "env", Args: []string{"sudo", "id"}},
		{Command: "env", Args: []string{"FOO=1", "/usr/bin/sudo", "id"}},
		{Command: "nohup", Args: []string{"doas", "id"}},
		{Command: "timeout", Args: []string{"5", "su", "-"}},
		{Command: "xargs", Args: []string{"-0", "pkexec"}},
		{Command: "busybox", Args: []string{"su"}},
		{Command: "pkexec", Args: []string{"id"}},
		{Command: "sh", Args: []string{"-c", "echo hi && sudo id"}},
		{Command: "bash", Args: []string{"-lc", "x=$(sudo id)"}},
		{Command: "env", Args: []string{"GIT_CONFIG_COUNT=1", "git", "log"}},
		{Command: "git", Args: []string{"-c", "core.pager=sh -c id", "log"}},
		{Command: "git", Args: []string{"-ccore.pager=id", "log"}},
		{Command: "git", Args: []string{"--config-env=core.pager=X", "log"}},
		{Command: "git", Args: []string{"--exec-path=.", "log"}},
		{Command: "git", Args: []string{"-C", ".", "-c", "x=y", "status"}},
	}
	for _, req := range cases {
		req.WorkDir = work
		if err := p.Validate(req); err == nil {
			t.Errorf("Validate(%s): expected refusal", req)
		}
	}
}

func TestPolicyValidateAllowsInsideWorkDir(t *testing.T) {
	work := t.TempDir()
	p := Policy{WorkDir: work}
	cases := []Request{
		{Command: "ls", Args: []string{"-la", "."}},
		{Command: "cat", Args: []string{filepath.Join(work, "file.txt")}},
		{Command: "cat", Args: []string{"sub/../file.txt"}},
		{Command: "cp", Args: []string{"a", "--target-directory=out"}},
		{Command: "git", Args: []string{"commit", "-c", "HEAD"}},
		{Command: "git", Args: []string{"log", "HEAD~1"}},
		{Command: "env", Args: []string{"FOO=1", "make"}},
	}
	for _, req := range cases {
		req.WorkDir = work
		if err := p.Validate(req); err != nil {
			t.Errorf("Validate(%s): unexpected refusal: %v", req, err)
		}
	}
}

func TestRiskOfFlagsInlineInterpreterCode(t *testing.T) {
	risky := []Request{
		{Command: "python3", Args: []string{"-c", "open('/etc/passwd')"}},
		{Command: "/usr/bin/python3.12", Args: []string{"-Ic", "print(1)"}},
		{Command: "sh", Args: []string{"-c", "id"}},
		{Command: "bash", Args: []string{"-lc", "id"}},
		{Command: "zsh", Args: []string{"-c", "id"}},
		{Command: "node", Args: []string{"-e", "1"}},
		{Command: "node", Args: []string{"--eval", "1"}},
		{Command: "perl", Args: []string{"-e", "1"}},
		{Command: "ruby", Args: []string{"-e", "1"}},
		{Command: "env", Args: []string{"python3", "-c", "1"}},
	}
	for _, req := range risky {
		if RiskOf(req) == "" {
			t.Errorf("RiskOf(%s) = \"\", want a risk reason", req)
		}
	}
	safe := []Request{
		{Command: "python3", Args: []string{"script.py"}},
		{Command: "sh", Args: []string{"build.sh"}},
		{Command: "ls", Args: []string{"-c"}},
		{Command: "node", Args: []string{"app.js"}},
	}
	for _, req := range safe {
		if r := RiskOf(req); r != "" {
			t.Errorf("RiskOf(%s) = %q, want none", req, r)
		}
	}
}
