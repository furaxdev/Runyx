//go:build unix

package interpreter

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestTimeoutKillsSpawnedChildren(t *testing.T) {
	requirePython(t)
	dir := t.TempDir()
	interp := &Interpreter{WorkDir: dir, Timeout: 500 * time.Millisecond}
	result, err := interp.Run(context.Background(), `
import subprocess, time
p = subprocess.Popen(["sleep", "60"])
open("child.pid", "w").write(str(p.pid))
time.sleep(60)
`)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !result.TimedOut {
		t.Fatal("expected TimedOut")
	}
	data, err := os.ReadFile(filepath.Join(dir, "child.pid"))
	if err != nil {
		t.Fatalf("child pid not written: %v", err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	deadline := time.Now().Add(3 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatalf("child %d still alive after timeout", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}
