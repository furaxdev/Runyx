//go:build !unix

package interpreter

import "os/exec"

// killTree is a no-op here: exec.CommandContext already kills the
// process itself on cancellation.
func killTree(cmd *exec.Cmd) {}
