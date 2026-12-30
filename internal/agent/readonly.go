package agent

import (
	"path/filepath"
	"strings"
)

// readOnlyCommands is the deliberately short list the "auto" permission
// mode may run without asking. Each one only reads, whatever its
// arguments. Notably absent: git (repo config such as core.fsmonitor or
// diff.external can run code), find (-exec/-delete), sort/tree/file
// (options that write files), test runners (they execute code), and any
// interpreter.
var readOnlyCommands = map[string]bool{
	"ls": true, "pwd": true, "cat": true, "head": true, "tail": true,
	"wc": true, "stat": true, "du": true, "df": true, "which": true,
	"whoami": true, "echo": true, "grep": true, "diff": true, "uname": true,
}

// IsReadOnly reports whether command (with args) is on readOnlyCommands.
// The workdir confinement in Policy.Validate still applies on top.
func IsReadOnly(command string, args []string) bool {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(command)), ".exe")
	if !readOnlyCommands[base] {
		return false
	}
	for _, a := range args {
		if strings.ContainsAny(a, "\x00\r\n") {
			return false
		}
	}
	return true
}
