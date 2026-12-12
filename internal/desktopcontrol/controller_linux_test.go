//go:build linux

package desktopcontrol

// A real integration test against a real X server -- not a fake, not
// a mock -- skipped when none is reachable (true in this repository's
// own sandbox, which has no X server at all) and run for real in CI
// under a virtual one (Xvfb; see .github/workflows/ci.yml's
// build-test-lint job). It can't verify pixel-perfect input behavior
// (no window manager, no app to click into), but it does prove the raw
// X11/XTEST wire-protocol code in controller_linux.go is genuinely
// correct against a real server: GetImage returns a well-formed,
// correctly-sized frame, and every FakeInput call the server would
// reject on malformed input is accepted.
import (
	"bytes"
	"image/png"
	"os"
	"strings"
	"testing"
)

func TestLinuxControllerAgainstRealXServer(t *testing.T) {
	if os.Getenv("DISPLAY") == "" {
		t.Skip("no X11 $DISPLAY set -- this test needs a real (or Xvfb virtual) X server")
	}

	ctrl, err := newPlatformController()
	if err != nil {
		t.Fatalf("newPlatformController: %v", err)
	}
	lc := ctrl.(*linuxController)

	shot, err := ctrl.Screenshot()
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(shot))
	if err != nil {
		t.Fatalf("decode screenshot as PNG: %v", err)
	}
	if cfg.Width != int(lc.width) || cfg.Height != int(lc.height) {
		t.Errorf("screenshot is %dx%d, want %dx%d (the server's own reported screen size)", cfg.Width, cfg.Height, lc.width, lc.height)
	}

	if err := ctrl.MoveMouse(5, 5); err != nil {
		t.Errorf("MoveMouse: %v", err)
	}
	if err := ctrl.Click("left"); err != nil {
		t.Errorf("Click(left): %v", err)
	}
	if err := ctrl.Scroll(1); err != nil {
		t.Errorf("Scroll: %v", err)
	}
	if err := ctrl.TypeText("Bonjour !"); err != nil {
		t.Errorf("TypeText with accented-free ASCII: %v", err)
	}
	// A bare-bones X server (Xvfb's own default keymap, with no
	// xkbcomp layout loaded) may simply have no key bound to an
	// accented character at all -- that's the documented, honest
	// "not in this layout" error this package is supposed to give,
	// not a bug, so only an unexpected kind of failure fails the test.
	if err := ctrl.TypeText("café"); err != nil && !strings.Contains(err.Error(), "no key on this keyboard layout produces") {
		t.Errorf("TypeText with a Latin-1 accented character: %v", err)
	}
	if err := ctrl.PressKey("enter"); err != nil {
		t.Errorf("PressKey(enter): %v", err)
	}
	if err := ctrl.PressKey("not-a-real-key"); err == nil {
		t.Error("PressKey with an unknown key: got nil error, want one")
	}
}
