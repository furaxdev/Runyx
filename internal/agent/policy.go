// Package agent implements the safe shell agent (item 21): commands
// proposed by a model run only inside a designated working directory,
// only after approval, with every run diffed and logged, and undoable
// via git snapshots. This is the one place in Runyx that executes
// arbitrary commands, so every rule here is deliberately conservative
// and some are non-negotiable per the project's §7 security rules.
package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ApprovalScope says how long an approval decision is remembered.
type ApprovalScope string

const (
	ApprovalOnce    ApprovalScope = "once"    // this single command only
	ApprovalSession ApprovalScope = "session" // this exact command (and args, workdir), for this process's lifetime
	ApprovalAlways  ApprovalScope = "always"  // persisted; matching commands never ask again
	ApprovalDenied  ApprovalScope = "denied"  // user said no
)

// Request describes one command proposal awaiting approval.
type Request struct {
	Command string
	Args    []string
	WorkDir string
	Reason  string // why the model wants to run this, shown to the user
	// Risky is set when the command runs inline interpreter code (see
	// RiskOf); RiskReason says why, for the approval prompt.
	Risky      bool
	RiskReason string
}

func (r Request) String() string {
	return strings.TrimSpace(r.Command + " " + strings.Join(r.Args, " "))
}

// ApprovalFunc is asked, for a command not already covered by a
// standing "always" approval, whether to run it and for how long to
// remember the answer. Implemented by the UI/CLI — this package never
// assumes consent. ctx is the same context Execute was called with: an
// implementation that blocks waiting for a human (e.g. an async
// approval queue) must respect ctx.Done() rather than waiting forever
// after the original request (e.g. the HTTP client) has gone away.
type ApprovalFunc func(ctx context.Context, req Request) (allow bool, scope ApprovalScope)

// Policy configures what the agent may ever consider running, before
// approval is even asked.
type Policy struct {
	// WorkDir is the only directory tree commands may touch. Required.
	WorkDir string
	// AllowPrefixes, if non-empty, restricts commands to those whose
	// first word (the executable) is in this list. Empty means "any
	// command not explicitly denied", i.e. DenyPrefixes alone decides.
	AllowPrefixes []string
	// DenyPrefixes blocks commands whose first word matches, regardless
	// of AllowPrefixes — e.g. "rm", "sudo", "curl" if not wanted.
	DenyPrefixes []string
}

// nonNegotiableDenyPrefixes can never be removed from a Policy by
// configuration: no privilege escalation, ever, matching §7 -- Runyx
// refuses it outright rather than offering an approval prompt for it.
var nonNegotiableDenyPrefixes = []string{"sudo", "doas", "su", "pkexec", "run0"}

// launchers run their arguments as another command, so the deny-list
// must also look at what they launch.
var launchers = []string{"env", "nice", "nohup", "timeout", "xargs", "stdbuf", "busybox", "setsid", "ionice", "chrt", "taskset", "time", "command", "exec", "flock"}

var shells = []string{"sh", "bash", "zsh", "dash", "ksh", "fish"}

// Validate checks a request against the policy and path-escape rules,
// before any approval is asked. Returns a non-nil error describing
// exactly why a command is refused. The human approval remains the
// main control; this only refuses what is never acceptable.
func (p Policy) Validate(req Request) error {
	if p.WorkDir == "" {
		return fmt.Errorf("agent policy has no WorkDir configured")
	}
	absWorkDir, err := filepath.Abs(p.WorkDir)
	if err != nil {
		return fmt.Errorf("resolve work dir: %w", err)
	}
	root := resolvePath(absWorkDir)

	exe := req.Command
	allDeny := append(append([]string{}, nonNegotiableDenyPrefixes...), p.DenyPrefixes...)
	if matchesDenied(exe, allDeny) {
		return fmt.Errorf("command %q is never allowed", exe)
	}
	if len(p.AllowPrefixes) > 0 && !contains(p.AllowPrefixes, exe) {
		return fmt.Errorf("command %q is not in the allowed list", exe)
	}
	if err := checkLaunched(exe, req.Args, allDeny); err != nil {
		return err
	}
	if matchesDenied(exe, []string{"git"}) {
		if err := checkGitGlobalOptions(req.Args); err != nil {
			return err
		}
	}

	for _, a := range req.Args {
		candidates := []string{a}
		if i := strings.Index(a, "="); i >= 0 {
			candidates = append(candidates, a[i+1:])
		}
		for _, c := range candidates {
			if err := checkContained(root, absWorkDir, c); err != nil {
				return fmt.Errorf("argument %q: %w", a, err)
			}
		}
	}
	return nil
}

// checkLaunched refuses a launcher (env, nohup, xargs, ...) or a shell
// -c script that would run a denied command.
func checkLaunched(exe string, args []string, deny []string) error {
	if matchesDenied(exe, launchers) {
		for _, a := range args {
			if matchesDenied(a, deny) {
				return fmt.Errorf("command %q would launch %q, which is never allowed", exe, a)
			}
			if name, _, ok := strings.Cut(a, "="); ok && !strings.HasPrefix(name, "-") &&
				(strings.HasPrefix(name, "GIT_CONFIG") || name == "GIT_EXEC_PATH" || strings.HasPrefix(name, "LD_") || strings.HasPrefix(name, "DYLD_")) {
				return fmt.Errorf("setting %s through %q is not allowed", name, exe)
			}
		}
	}
	if matchesDenied(exe, shells) || matchesDenied(exe, launchers) {
		for _, a := range args {
			for _, word := range strings.FieldsFunc(a, isShellSeparator) {
				if matchesDenied(word, deny) {
					return fmt.Errorf("command %q would run %q, which is never allowed", exe, word)
				}
			}
		}
	}
	return nil
}

func isShellSeparator(r rune) bool {
	switch r {
	case ' ', '\t', '\n', ';', '&', '|', '(', ')', '`', '$', '{', '}', '<', '>', '"', '\'', '!':
		return true
	}
	return false
}

// checkGitGlobalOptions refuses git's options that run arbitrary
// programs through configuration (-c core.pager=..., --exec-path, ...).
func checkGitGlobalOptions(args []string) error {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "-") {
			return nil // subcommand reached; its own flags are not global options
		}
		switch {
		case strings.HasPrefix(a, "-c"), strings.HasPrefix(a, "--config-env"), strings.HasPrefix(a, "--exec-path"):
			return fmt.Errorf("git option %q is not allowed", a)
		case a == "-C" || a == "--git-dir" || a == "--work-tree" || a == "--namespace" || a == "--super-prefix":
			i++ // skip its value
		}
	}
	return nil
}

// checkContained refuses an argument that names a path outside root
// (absolute, ~, "..", or a symlink inside the workdir pointing out).
func checkContained(root, absWorkDir, arg string) error {
	if arg == "" {
		return nil
	}
	var path string
	switch {
	case arg == "~" || strings.HasPrefix(arg, "~/") || strings.HasPrefix(arg, "~"+string(filepath.Separator)):
		home, err := os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("cannot resolve ~")
		}
		path = filepath.Join(home, arg[1:])
	case strings.HasPrefix(arg, "~"):
		return fmt.Errorf("~user paths are not allowed")
	case filepath.IsAbs(arg):
		path = arg
	default:
		path = filepath.Join(absWorkDir, arg)
	}
	if !within(root, resolvePath(filepath.Clean(path))) {
		return fmt.Errorf("points outside the working directory")
	}
	return nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolvePath resolves symlinks in the longest existing prefix of path,
// so a not-yet-created file under a symlinked directory still resolves
// to where it would really be written.
func resolvePath(path string) string {
	rest := ""
	for p := path; ; {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(p)
		if parent == p {
			return path
		}
		rest = filepath.Join(filepath.Base(p), rest)
		p = parent
	}
}

// RiskOf returns a non-empty reason when req runs inline code through an
// interpreter (sh -c, python -c, node -e, ...), whose effects the
// argument checks above cannot see. Such commands are flagged for the
// approver, not refused.
func RiskOf(req Request) string {
	exe, args := req.Command, req.Args
	if matchesDenied(exe, launchers) {
		for i, a := range args {
			if interpreterKind(a) != "" {
				exe, args = a, args[i+1:]
				break
			}
		}
	}
	kind := interpreterKind(exe)
	if kind == "" {
		return ""
	}
	for _, a := range args {
		if a == "--eval" || a == "--print" || strings.HasPrefix(a, "--eval=") {
			return fmt.Sprintf("runs inline code via %s %s", filepath.Base(exe), a)
		}
		if len(a) < 2 || a[0] != '-' || a[1] == '-' {
			continue
		}
		if strings.ContainsAny(a[1:], kind) {
			return fmt.Sprintf("runs inline code via %s %s", filepath.Base(exe), a)
		}
	}
	return ""
}

// interpreterKind returns the short flags meaning "inline code" for exe,
// or "" if exe is not a known interpreter.
func interpreterKind(exe string) string {
	base := strings.ToLower(filepath.Base(exe))
	base = strings.TrimSuffix(base, ".exe")
	switch {
	case contains(shells, base):
		return "c"
	case strings.HasPrefix(base, "python"), strings.HasPrefix(base, "pypy"):
		return "c"
	case base == "node" || base == "nodejs" || base == "deno" || base == "bun":
		return "ep"
	case strings.HasPrefix(base, "perl"), strings.HasPrefix(base, "ruby"), strings.HasPrefix(base, "php"):
		return "erE"
	}
	return ""
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// matchesDenied reports whether exe names one of deny, checked against
// the *base name* of exe (case-insensitively), not its raw literal
// string. A plain `exe == deny` check -- what this replaces -- is
// trivially bypassed: "/bin/sudo", "./sudo", or on Windows "SUDO.EXE"
// all name the exact same program as "sudo" but would never match it
// literally, letting a categorically-refused command (no sudo, ever --
// see nonNegotiableDenyPrefixes) through to the approval prompt instead
// of being refused outright. filepath.Base handles both "/bin/sudo"
// and "./sudo"; the .exe/.bat/.cmd/.com suffix strip only ever changes
// behavior on an actual Windows PATHEXT-style executable name, so it
// can't cause a false match on POSIX (no such suffix there) or hide a
// real POSIX binary literally named e.g. "sudo.exe".
func matchesDenied(exe string, deny []string) bool {
	base := strings.ToLower(filepath.Base(exe))
	for _, ext := range []string{".exe", ".bat", ".cmd", ".com"} {
		base = strings.TrimSuffix(base, ext)
	}
	for _, d := range deny {
		if base == strings.ToLower(d) {
			return true
		}
	}
	return false
}
