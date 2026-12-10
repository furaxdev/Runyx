//go:build windows

package desktopcontrol

// Pure Go, no cgo: GDI (gdi32.dll) for screen capture via BitBlt +
// GetDIBits, and user32.dll for input. Mouse clicks/wheel and named
// keys use the older mouse_event/keybd_event calls (plain scalar
// arguments, no struct marshaling) rather than SendInput's MOUSEINPUT
// union, specifically because this file's INPUT-struct layout can't be
// exercised against a real Windows machine anywhere in this
// repository's sandbox -- the one place a struct layout bug would
// actually matter (SendInput's KEYBDINPUT, needed for Unicode text
// typing, which keybd_event's single-byte virtual-key code can't
// express) gets the documented, standard C layout below instead of
// being avoided altogether. See docs/BLOCKED.md: this file compiles in
// CI's windows-release cross-compile leg but has not been run against
// a real display.
import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modUser32 = windows.NewLazySystemDLL("user32.dll")
	modGdi32  = windows.NewLazySystemDLL("gdi32.dll")

	procGetDC            = modUser32.NewProc("GetDC")
	procReleaseDC        = modUser32.NewProc("ReleaseDC")
	procGetSystemMetrics = modUser32.NewProc("GetSystemMetrics")
	procSetCursorPos     = modUser32.NewProc("SetCursorPos")
	procMouseEvent       = modUser32.NewProc("mouse_event")
	procKeybdEvent       = modUser32.NewProc("keybd_event")
	procSendInput        = modUser32.NewProc("SendInput")

	procCreateCompatibleDC     = modGdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = modGdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = modGdi32.NewProc("SelectObject")
	procBitBlt                 = modGdi32.NewProc("BitBlt")
	procGetDIBits              = modGdi32.NewProc("GetDIBits")
	procDeleteObject           = modGdi32.NewProc("DeleteObject")
	procDeleteDC               = modGdi32.NewProc("DeleteDC")
)

const (
	smCXScreen = 0
	smCYScreen = 1

	srcCopy = 0x00CC0020
	biRGB   = 0

	dibRGBColors = 0

	mouseeventfLeftDown   = 0x0002
	mouseeventfLeftUp     = 0x0004
	mouseeventfRightDown  = 0x0008
	mouseeventfRightUp    = 0x0010
	mouseeventfMiddleDown = 0x0020
	mouseeventfMiddleUp   = 0x0040
	mouseeventfWheel      = 0x0800

	keyeventfKeyUp   = 0x0002
	keyeventfUnicode = 0x0004

	inputKeyboard = 1

	vkReturn = 0x0D
	vkTab    = 0x09
	vkEscape = 0x1B
	vkSpace  = 0x20
	vkBack   = 0x08
	vkLeft   = 0x25
	vkUp     = 0x26
	vkRight  = 0x27
	vkDown   = 0x28
)

type windowsController struct{}

func newPlatformController() (Controller, error) {
	return windowsController{}, nil
}

// bitmapInfoHeader mirrors Win32's BITMAPINFOHEADER exactly: every
// field is 2 or 4 bytes, so Go's natural struct layout already matches
// the C one with no manual padding needed.
type bitmapInfoHeader struct {
	size          uint32
	width         int32
	height        int32
	planes        uint16
	bitCount      uint16
	compression   uint32
	sizeImage     uint32
	xPelsPerMeter int32
	yPelsPerMeter int32
	clrUsed       uint32
	clrImportant  uint32
}

// bitmapInfo mirrors BITMAPINFO; bmiColors is unused for 32bpp BI_RGB
// but GetDIBits still expects the field to be addressable.
type bitmapInfo struct {
	header bitmapInfoHeader
	colors [1]uint32
}

func (windowsController) Screenshot() ([]byte, error) {
	widthR, _, _ := procGetSystemMetrics.Call(uintptr(smCXScreen))
	heightR, _, _ := procGetSystemMetrics.Call(uintptr(smCYScreen))
	w, h := int32(widthR), int32(heightR)
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("GetSystemMetrics returned an invalid screen size (%dx%d)", w, h)
	}

	hdcScreen, _, _ := procGetDC.Call(0)
	if hdcScreen == 0 {
		return nil, errors.New("GetDC(NULL) failed")
	}
	defer procReleaseDC.Call(0, hdcScreen)

	hdcMem, _, _ := procCreateCompatibleDC.Call(hdcScreen)
	if hdcMem == 0 {
		return nil, errors.New("CreateCompatibleDC failed")
	}
	defer procDeleteDC.Call(hdcMem)

	hBitmap, _, _ := procCreateCompatibleBitmap.Call(hdcScreen, uintptr(w), uintptr(h))
	if hBitmap == 0 {
		return nil, errors.New("CreateCompatibleBitmap failed")
	}
	defer procDeleteObject.Call(hBitmap)

	oldObj, _, _ := procSelectObject.Call(hdcMem, hBitmap)
	defer procSelectObject.Call(hdcMem, oldObj)

	ok, _, _ := procBitBlt.Call(hdcMem, 0, 0, uintptr(w), uintptr(h), hdcScreen, 0, 0, uintptr(srcCopy))
	if ok == 0 {
		return nil, errors.New("BitBlt failed")
	}

	var bi bitmapInfo
	bi.header.size = uint32(unsafe.Sizeof(bi.header))
	bi.header.width = w
	bi.header.height = -h // negative: a top-down DIB, so row 0 is the top of the screen
	bi.header.planes = 1
	bi.header.bitCount = 32
	bi.header.compression = biRGB

	buf := make([]byte, int(w)*int(h)*4)
	lines, _, _ := procGetDIBits.Call(
		hdcMem, hBitmap, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		uintptr(dibRGBColors),
	)
	if lines == 0 {
		return nil, errors.New("GetDIBits failed")
	}

	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	for i := 0; i < int(w)*int(h); i++ {
		b, g, r := buf[i*4], buf[i*4+1], buf[i*4+2]
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = r, g, b, 0xFF
	}

	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, fmt.Errorf("encode screenshot as PNG: %w", err)
	}
	return out.Bytes(), nil
}

func (windowsController) MoveMouse(x, y int) error {
	ok, _, _ := procSetCursorPos.Call(uintptr(int32(x)), uintptr(int32(y)))
	if ok == 0 {
		return errors.New("SetCursorPos failed")
	}
	return nil
}

func (windowsController) Click(button string) error {
	var down, up uintptr
	switch button {
	case "left", "":
		down, up = mouseeventfLeftDown, mouseeventfLeftUp
	case "right":
		down, up = mouseeventfRightDown, mouseeventfRightUp
	case "middle":
		down, up = mouseeventfMiddleDown, mouseeventfMiddleUp
	default:
		return fmt.Errorf("unknown mouse button %q", button)
	}
	procMouseEvent.Call(down, 0, 0, 0, 0)
	procMouseEvent.Call(up, 0, 0, 0, 0)
	return nil
}

func (windowsController) Scroll(dy int) error {
	const wheelDelta = 120
	procMouseEvent.Call(uintptr(mouseeventfWheel), 0, 0, uintptr(uint32(int32(dy*wheelDelta))), 0)
	return nil
}

// keybdInput mirrors Win32's KEYBDINPUT. Its only 8-byte-aligned field
// is dwExtraInfo (a uintptr, naturally pointer-sized in Go too), so Go
// inserts the same alignment padding before it that the C compiler
// does -- no manual padding field needed here, same reasoning for
// input below.
type keybdInput struct {
	wVk         uint16
	wScan       uint16
	dwFlags     uint32
	time        uint32
	dwExtraInfo uintptr
}

// input mirrors Win32's INPUT with only its ki (KEYBDINPUT) union arm
// populated -- the only one this package ever sends.
type input struct {
	typ uint32
	ki  keybdInput
}

func (windowsController) TypeText(text string) error {
	for _, r := range text {
		for _, unit := range utf16.Encode([]rune{r}) {
			if err := sendUnicodeKey(unit); err != nil {
				return err
			}
		}
	}
	return nil
}

func sendUnicodeKey(unit uint16) error {
	events := [2]input{
		{typ: inputKeyboard, ki: keybdInput{wScan: unit, dwFlags: keyeventfUnicode}},
		{typ: inputKeyboard, ki: keybdInput{wScan: unit, dwFlags: keyeventfUnicode | keyeventfKeyUp}},
	}
	n, _, _ := procSendInput.Call(uintptr(len(events)), uintptr(unsafe.Pointer(&events[0])), unsafe.Sizeof(events[0]))
	if n != uintptr(len(events)) {
		return errors.New("SendInput did not accept the synthesized key events")
	}
	return nil
}

func (windowsController) PressKey(key string) error {
	vk, ok := namedKeyVK(key)
	if !ok {
		return fmt.Errorf("unknown key %q", key)
	}
	procKeybdEvent.Call(uintptr(vk), 0, 0, 0)
	procKeybdEvent.Call(uintptr(vk), 0, uintptr(keyeventfKeyUp), 0)
	return nil
}

func namedKeyVK(key string) (byte, bool) {
	switch key {
	case "enter":
		return vkReturn, true
	case "tab":
		return vkTab, true
	case "escape":
		return vkEscape, true
	case "space":
		return vkSpace, true
	case "backspace":
		return vkBack, true
	case "left":
		return vkLeft, true
	case "up":
		return vkUp, true
	case "right":
		return vkRight, true
	case "down":
		return vkDown, true
	default:
		return 0, false
	}
}
