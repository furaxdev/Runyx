//go:build linux

package desktopcontrol

// Pure Go, no cgo: talks the X11 wire protocol directly (github.com/
// jezek/xgb) for screen capture (GetImage against the root window) and
// input injection (the XTEST extension's FakeInput). This only works
// against a real X server -- Wayland compositors have no equivalent
// global, unprivileged input-injection protocol by design, so a
// Wayland session (no $DISPLAY) reports ErrUnsupported rather than
// silently doing nothing. See docs/BLOCKED.md: verified for real
// against a virtual X server (Xvfb) in CI (see
// controller_linux_test.go), not against a real desktop anywhere in
// this repository's sandbox.
//
// TypeText only covers Latin-1 (U+0000-U+00FF, which covers ASCII plus
// every accented character French needs -- é, è, à, ç, ù, ...): X11
// assigns Latin-1 code points the identical keysym value, so this
// package only needs a character's keycode to already exist somewhere
// in the live keyboard layout, found via GetKeyboardMapping. A
// character outside Latin-1, or one simply absent from the current
// layout, fails with a clear error rather than silently typing nothing
// or the wrong thing -- a full fix (temporarily remapping a spare
// keycode via ChangeKeyboardMapping, the way `xdotool type` handles
// arbitrary Unicode) is a documented follow-up.
import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"os"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

const (
	xkShiftL    = 0xFFE1
	xkReturn    = 0xFF0D
	xkTab       = 0xFF09
	xkEscape    = 0xFF1B
	xkBackSpace = 0xFF08
	xkSpace     = 0x0020
	xkLeft      = 0xFF51
	xkUp        = 0xFF52
	xkRight     = 0xFF53
	xkDown      = 0xFF54

	motionAbsolute = 0 // XTEST FakeInput's MotionNotify "detail": False = absolute
	buttonLeft     = 1 // X11's button numbering: 1=left, 2=middle, 3=right, 4/5=wheel up/down
	buttonMiddle   = 2
	buttonRight    = 3
	wheelUp        = 4
	wheelDown      = 5
)

type linuxController struct {
	conn   *xgb.Conn
	root   xproto.Window
	width  uint16
	height uint16

	minKeycode     byte
	keysymsPerCode byte
	keysyms        []xproto.Keysym // flattened: (keycode-minKeycode)*keysymsPerCode + column
}

func newPlatformController() (Controller, error) {
	if os.Getenv("DISPLAY") == "" {
		return nil, fmt.Errorf("%w: no X11 $DISPLAY set (Wayland sessions and headless servers have no global input-injection API this package can use)", ErrUnsupported)
	}
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("connect to the X server: %w", err)
	}
	if err := xtest.Init(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("%w: XTEST extension unavailable: %v", ErrUnsupported, err)
	}

	setup := xproto.Setup(conn)
	screen := setup.DefaultScreen(conn)

	count := byte(int(setup.MaxKeycode) - int(setup.MinKeycode) + 1)
	mapping, err := xproto.GetKeyboardMapping(conn, setup.MinKeycode, count).Reply()
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("fetch the keyboard mapping: %w", err)
	}

	return &linuxController{
		conn:           conn,
		root:           screen.Root,
		width:          screen.WidthInPixels,
		height:         screen.HeightInPixels,
		minKeycode:     byte(setup.MinKeycode),
		keysymsPerCode: mapping.KeysymsPerKeycode,
		keysyms:        mapping.Keysyms,
	}, nil
}

// findKeycode returns the keycode and shift-level column that produce
// keysym in the live keyboard layout.
func (c *linuxController) findKeycode(keysym xproto.Keysym) (keycode byte, col byte, found bool) {
	for i, ks := range c.keysyms {
		if ks == keysym {
			perCode := int(c.keysymsPerCode)
			return c.minKeycode + byte(i/perCode), byte(i % perCode), true
		}
	}
	return 0, 0, false
}

func (c *linuxController) sendKey(keycode byte, press bool) error {
	typ := byte(xproto.KeyPress)
	if !press {
		typ = byte(xproto.KeyRelease)
	}
	return xtest.FakeInputChecked(c.conn, typ, keycode, 0, c.root, 0, 0, 0).Check()
}

func (c *linuxController) pressKeysym(keysym xproto.Keysym) error {
	keycode, col, found := c.findKeycode(keysym)
	if !found {
		return fmt.Errorf("no key on this keyboard layout produces keysym 0x%X", uint32(keysym))
	}
	shifted := col%2 == 1
	if shifted {
		shiftCode, _, ok := c.findKeycode(xkShiftL)
		if !ok {
			return fmt.Errorf("keysym 0x%X needs Shift, but this keyboard layout has no Shift key", uint32(keysym))
		}
		if err := c.sendKey(shiftCode, true); err != nil {
			return err
		}
		defer c.sendKey(shiftCode, false)
	}
	if err := c.sendKey(keycode, true); err != nil {
		return err
	}
	return c.sendKey(keycode, false)
}

func (c *linuxController) Screenshot() ([]byte, error) {
	reply, err := xproto.GetImage(
		c.conn, xproto.ImageFormatZPixmap, xproto.Drawable(c.root),
		0, 0, c.width, c.height, 0xFFFFFFFF,
	).Reply()
	if err != nil {
		return nil, fmt.Errorf("GetImage: %w", err)
	}
	if reply.Depth != 24 && reply.Depth != 32 {
		return nil, fmt.Errorf("unsupported screen depth %d (only 24/32bpp TrueColor is supported)", reply.Depth)
	}

	w, h := int(c.width), int(c.height)
	if len(reply.Data) < w*h*4 {
		return nil, fmt.Errorf("GetImage returned %d bytes, want at least %d for a %dx%d 32bpp capture", len(reply.Data), w*h*4, w, h)
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h; i++ {
		b, g, r := reply.Data[i*4], reply.Data[i*4+1], reply.Data[i*4+2]
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = r, g, b, 0xFF
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode screenshot as PNG: %w", err)
	}
	return out.Bytes(), nil
}

func (c *linuxController) MoveMouse(x, y int) error {
	return xtest.FakeInputChecked(c.conn, xproto.MotionNotify, motionAbsolute, 0, c.root, int16(x), int16(y), 0).Check()
}

func (c *linuxController) Click(button string) error {
	var b byte
	switch button {
	case "left", "":
		b = buttonLeft
	case "middle":
		b = buttonMiddle
	case "right":
		b = buttonRight
	default:
		return fmt.Errorf("unknown mouse button %q", button)
	}
	if err := xtest.FakeInputChecked(c.conn, xproto.ButtonPress, b, 0, c.root, 0, 0, 0).Check(); err != nil {
		return err
	}
	return xtest.FakeInputChecked(c.conn, xproto.ButtonRelease, b, 0, c.root, 0, 0, 0).Check()
}

func (c *linuxController) Scroll(dy int) error {
	button := byte(wheelUp)
	notches := dy
	if dy < 0 {
		button = wheelDown
		notches = -dy
	}
	for i := 0; i < notches; i++ {
		if err := xtest.FakeInputChecked(c.conn, xproto.ButtonPress, button, 0, c.root, 0, 0, 0).Check(); err != nil {
			return err
		}
		if err := xtest.FakeInputChecked(c.conn, xproto.ButtonRelease, button, 0, c.root, 0, 0, 0).Check(); err != nil {
			return err
		}
	}
	return nil
}

func (c *linuxController) TypeText(text string) error {
	for _, r := range text {
		if r > 0xFF {
			return fmt.Errorf("typing %q: characters beyond Latin-1 (U+0000-U+00FF) aren't supported yet on Linux (see docs/BLOCKED.md)", r)
		}
		if err := c.pressKeysym(xproto.Keysym(r)); err != nil {
			return fmt.Errorf("typing %q: %w", r, err)
		}
	}
	return nil
}

func (c *linuxController) PressKey(key string) error {
	keysym, ok := namedKeyKeysym(key)
	if !ok {
		return fmt.Errorf("unknown key %q", key)
	}
	return c.pressKeysym(keysym)
}

func namedKeyKeysym(key string) (xproto.Keysym, bool) {
	switch key {
	case "enter":
		return xkReturn, true
	case "tab":
		return xkTab, true
	case "escape":
		return xkEscape, true
	case "space":
		return xkSpace, true
	case "backspace":
		return xkBackSpace, true
	case "left":
		return xkLeft, true
	case "up":
		return xkUp, true
	case "right":
		return xkRight, true
	case "down":
		return xkDown, true
	default:
		return 0, false
	}
}
