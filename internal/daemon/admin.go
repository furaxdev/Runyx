package daemon

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// adminSecretFile holds this boot's admin secret, readable only by the
// user running the daemon (0600): Runyx's own window, `runyx open` and
// `runyx tui` read it to act as the human at this PC. Other OS users on
// a shared machine can reach 127.0.0.1 but not this file.
const adminSecretFile = "admin.token"

// AdminSecretPath is where the daemon for dataDir keeps its admin secret.
func AdminSecretPath(dataDir string) string {
	return filepath.Join(dataDir, adminSecretFile)
}

// writeAdminSecret generates a fresh secret and stores it, replacing any
// left over from a previous boot.
func writeAdminSecret(dataDir string) (string, error) {
	secret, err := randomHex(32)
	if err != nil {
		return "", err
	}
	path := AdminSecretPath(dataDir)
	_ = os.Remove(path)
	if err := os.WriteFile(path, []byte(secret), 0o600); err != nil {
		return "", fmt.Errorf("write admin secret: %w", err)
	}
	return secret, os.Chmod(path, 0o600)
}

// ReadAdminSecret returns the running daemon's admin secret for dataDir.
func ReadAdminSecret(dataDir string) (string, error) {
	data, err := os.ReadFile(AdminSecretPath(dataDir))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// AdminURL is the address of the web UI with the admin secret in the
// fragment: browsers never send a fragment to the server or in a
// Referer, and the UI moves it into session storage and strips it from
// the address bar on load.
func AdminURL(baseURL, secret string) string {
	return strings.TrimRight(baseURL, "/") + "/#admin=" + secret
}
