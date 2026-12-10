package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestLoadSaveRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.ListenAddr != "127.0.0.1:11535" {
		t.Errorf("ListenAddr = %q, want loopback default", cfg.ListenAddr)
	}
	if cfg.Telemetry {
		t.Error("Telemetry must default to false")
	}
	if cfg.GPUSaverEnabled {
		t.Error("GPUSaverEnabled must default to false")
	}
	if cfg.UpdateCheck {
		t.Error("UpdateCheck must default to false: no network request unless opted in")
	}

	path, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("expected config file at %s: %v", path, err)
	}

	cfg.Telemetry = true // should be forced back to false on next Load
	cfg.VRAMBudgetMB = 4096
	cfg.GPUSaverEnabled = true
	if err := Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := Load()
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if reloaded.Telemetry {
		t.Error("Telemetry must never load as true")
	}
	if reloaded.VRAMBudgetMB != 4096 {
		t.Errorf("VRAMBudgetMB = %d, want 4096", reloaded.VRAMBudgetMB)
	}
	if !reloaded.GPUSaverEnabled {
		t.Error("GPUSaverEnabled = false after Save(true), want it to round-trip")
	}
}

func TestEnsureDirs(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		ModelsDir:   filepath.Join(dir, "models"),
		BackendsDir: filepath.Join(dir, "backends"),
		DataDir:     filepath.Join(dir, "data"),
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	for _, d := range []string{cfg.ModelsDir, cfg.BackendsDir, cfg.DataDir} {
		if info, err := os.Stat(d); err != nil || !info.IsDir() {
			t.Errorf("expected dir %s to exist", d)
		}
	}
}

func TestPortableModeKeepsEverythingNextToBinary(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("RUNYX_PORTABLE", "1")

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	want := filepath.Join(filepath.Dir(exe), "runyx-data")
	if got := PortableDir(); got != want {
		t.Fatalf("PortableDir() = %q, want %q", got, want)
	}
	dir, err := Dir()
	if err != nil || dir != want {
		t.Errorf("Dir() = %q, %v; want %q", dir, err, want)
	}
	cfg := Default()
	for name, p := range map[string]string{"data": cfg.DataDir, "models": cfg.ModelsDir, "backends": cfg.BackendsDir} {
		if !strings.HasPrefix(p, want) {
			t.Errorf("%s dir %q not under portable dir %q", name, p, want)
		}
	}

	t.Setenv("RUNYX_PORTABLE", "")
	if PortableDir() != "" {
		t.Error("PortableDir() must be empty without RUNYX_PORTABLE=1")
	}
	if strings.HasPrefix(Default().DataDir, want) {
		t.Error("non-portable Default() must not use the portable dir")
	}
}

func TestPrivateDirPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permissions only")
	}
	dir := t.TempDir()
	cfg := Config{
		ModelsDir:   filepath.Join(dir, "models"),
		BackendsDir: filepath.Join(dir, "backends"),
		DataDir:     filepath.Join(dir, "data"),
	}
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatalf("EnsureDirs: %v", err)
	}
	if info, _ := os.Stat(cfg.DataDir); info.Mode().Perm() != 0o700 {
		t.Errorf("existing data dir perm = %o, want 700", info.Mode().Perm())
	}

	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := Save(Default()); err != nil {
		t.Fatal(err)
	}
	path, _ := Path()
	if info, _ := os.Stat(filepath.Dir(path)); info.Mode().Perm() != 0o700 {
		t.Errorf("config dir perm = %o, want 700", info.Mode().Perm())
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("config file perm = %o, want 600", info.Mode().Perm())
	}
}
