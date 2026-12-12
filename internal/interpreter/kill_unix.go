//go:build unix

package interpreter

import (
	"os/exec"
	"syscall"
)

// killTree runs cmd in its own process group and, on cancellation,
// kills the whole group so children the script spawned die with it.
func killTree(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
