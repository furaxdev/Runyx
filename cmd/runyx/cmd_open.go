package main

import (
	"fmt"

	"github.com/furaxdev/runyx/internal/config"
	"github.com/furaxdev/runyx/internal/daemon"
	"github.com/furaxdev/runyx/internal/guiwindow"
)

// cmdOpen opens the web UI of an already-running daemon as the human at
// this PC: with this boot's admin secret, which only the user running
// the daemon can read (see daemon.AdminSecretPath). Useful with
// `runyx serve`, whose plain http://127.0.0.1 address can chat but not
// answer approvals.
func cmdOpen(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	secret, err := daemon.ReadAdminSecret(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("Runyx doesn't seem to be running (no admin secret at %s); start it with `runyx` or `runyx serve`", daemon.AdminSecretPath(cfg.DataDir))
	}
	return guiwindow.Open(daemon.AdminURL("http://"+cfg.ListenAddr, secret), "Runyx")
}

// adminEnv returns the environment entry that hands the running
// daemon's admin secret to a child (the TUI), or nil if none is running.
func adminEnv(cfg config.Config) []string {
	secret, err := daemon.ReadAdminSecret(cfg.DataDir)
	if err != nil || secret == "" {
		return nil
	}
	return []string{"RUNYX_ADMIN_TOKEN=" + secret}
}
