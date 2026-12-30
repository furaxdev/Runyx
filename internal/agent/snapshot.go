package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// snapshotRepo is a private git repository whose git dir lives under
// the agent's own data directory and whose work tree is WorkDir. It
// never reads or writes a repository the user owns (an enclosing repo,
// or a .git inside WorkDir), and never runs hooks, fsmonitor or
// signing programs: every invocation disables them and ignores the
// user's global/system git config.
type snapshotRepo struct {
	gitDir  string
	workDir string
}

// newSnapshotRepo returns the snapshot repository for workDir, kept
// under baseDir/snapshots/<hash of workDir>.
func newSnapshotRepo(baseDir, workDir string) snapshotRepo {
	sum := sha256.Sum256([]byte(workDir))
	return snapshotRepo{
		gitDir:  filepath.Join(baseDir, "snapshots", hex.EncodeToString(sum[:16])),
		workDir: workDir,
	}
}

func (s snapshotRepo) command(ctx context.Context, args ...string) *exec.Cmd {
	full := append([]string{
		"-c", "core.hooksPath=" + os.DevNull,
		"-c", "core.fsmonitor=false",
		"-c", "commit.gpgsign=false",
		"-c", "user.name=Runyx Agent",
		"-c", "user.email=runyx@localhost",
	}, args...)
	cmd := exec.CommandContext(ctx, "git", full...)
	cmd.Dir = s.workDir
	env := []string{}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "GIT_") {
			env = append(env, kv)
		}
	}
	cmd.Env = append(env,
		"GIT_DIR="+s.gitDir,
		"GIT_WORK_TREE="+s.workDir,
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
	)
	return cmd
}

func (s snapshotRepo) run(ctx context.Context, args ...string) error {
	out, err := s.command(ctx, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (s snapshotRepo) output(ctx context.Context, args ...string) (string, error) {
	cmd := s.command(ctx, args...)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func (s snapshotRepo) ensure(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(s.gitDir, "HEAD")); err == nil {
		return nil
	}
	if err := os.MkdirAll(s.gitDir, 0o700); err != nil {
		return err
	}
	if err := s.run(ctx, "init", "--quiet"); err != nil {
		return fmt.Errorf("git init: %w", err)
	}
	if rel, err := filepath.Rel(s.workDir, s.gitDir); err == nil && within(s.workDir, s.gitDir) {
		exclude := "/" + filepath.ToSlash(rel) + "/\n"
		_ = os.WriteFile(filepath.Join(s.gitDir, "info", "exclude"), []byte(exclude), 0o600)
	}
	return nil
}

// Snapshot commits the working tree's current state (including
// untracked files) under a label, returning the commit hash so a later
// Undo can target it precisely.
func (s snapshotRepo) Snapshot(ctx context.Context, label string) (string, error) {
	if err := s.ensure(ctx); err != nil {
		return "", err
	}
	if err := s.run(ctx, "add", "-A"); err != nil {
		return "", err
	}
	if err := s.run(ctx, "commit", "--quiet", "--no-verify", "--allow-empty", "-m", "runyx snapshot: "+label); err != nil {
		return "", err
	}
	return s.output(ctx, "rev-parse", "HEAD")
}

// Diff returns the working tree's changes since a prior snapshot commit
// (or since HEAD if since is empty).
func (s snapshotRepo) Diff(ctx context.Context, since string) (string, error) {
	if since == "" {
		since = "HEAD"
	}
	if err := s.run(ctx, "add", "-A"); err != nil {
		return "", err
	}
	out, err := s.output(ctx, "diff", "--no-ext-diff", "--no-textconv", "--cached", since)
	if err != nil {
		return "", err
	}
	_ = s.run(ctx, "reset", "--quiet")
	return out, nil
}

var commitHashRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// Undo hard-resets the working tree to a prior snapshot commit.
func (s snapshotRepo) Undo(ctx context.Context, commitHash string) error {
	if !commitHashRe.MatchString(commitHash) {
		return fmt.Errorf("invalid snapshot id %q", commitHash)
	}
	return s.run(ctx, "reset", "--quiet", "--hard", commitHash)
}

func gitAvailable() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// mustAbs returns path as a clean absolute directory path, with
// symlinks resolved so the snapshot repo key is stable.
func mustAbs(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if info, err := os.Stat(abs); err != nil || !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", abs)
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	return abs, nil
}
