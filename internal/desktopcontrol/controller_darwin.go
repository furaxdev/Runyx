//go:build darwin && cgo

package desktopcontrol

// cgo + Quartz/Core Graphics (CGEvent*) + ScreenCaptureKit --
// macOS has no pure-Go syscall equivalent for these, unlike Windows'
// GDI/user32 calls, so this only builds where cgo is enabled: the
// native darwin-release job (a real macos-26 runner), not the
// CGO_ENABLED=0 darwin cross-compile leg (see controller_stub.go's
// `darwin && !cgo` fallback there). Not run against a real display
// anywhere in this repository's sandbox or CI -- darwin-release builds
// and smoke-tests `runyx version`, nothing GUI-interactive -- see
// docs/BLOCKED.md.
//
// TypeText uses CGEventKeyboardSetUnicodeString, which (unlike the
// Linux/Windows backends) accepts any Unicode code point directly, no
// per-character keycode lookup needed.
import (
	"errors"
	"fmt"
	"unicode/utf16"
	"unsafe"
)

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework ApplicationServices -framework ImageIO -framework CoreFoundation -framework Foundation -framework ScreenCaptureKit

#import <ApplicationServices/ApplicationServices.h>
#import <Foundation/Foundation.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#include <stdlib.h>

typedef struct {
	void   *data;
	size_t  length;
} runyx_png_result;

// CGDisplayCreateImage is obsoleted (a hard compile error, not just a
// deprecation warning) in the macOS 15+ SDK, so capture goes through
// ScreenCaptureKit's one-shot SCScreenshotManager (macOS 14+) instead,
// made synchronous with a semaphore since the Go side wants a plain
// blocking call. Needs the Screen Recording permission (System
// Settings > Privacy & Security); without it the completion handler
// reports an error and this returns NULL.
static CGImageRef runyx_capture_main_display(void) {
	if (@available(macOS 14.0, *)) {
		__block CGImageRef captured = NULL;
		dispatch_semaphore_t sem = dispatch_semaphore_create(0);
		[SCShareableContent getShareableContentWithCompletionHandler:^(SCShareableContent *content, NSError *error) {
			if (error != nil || content.displays.count == 0) {
				dispatch_semaphore_signal(sem);
				return;
			}
			SCDisplay *display = content.displays.firstObject;
			for (SCDisplay *d in content.displays) {
				if (d.displayID == CGMainDisplayID()) {
					display = d;
					break;
				}
			}
			SCContentFilter *filter = [[SCContentFilter alloc] initWithDisplay:display excludingWindows:@[]];
			SCStreamConfiguration *config = [[SCStreamConfiguration alloc] init];
			config.width = display.width;
			config.height = display.height;
			[SCScreenshotManager captureImageWithFilter:filter configuration:config completionHandler:^(CGImageRef image, NSError *captureError) {
				if (image != NULL && captureError == nil) {
					captured = CGImageRetain(image);
				}
				dispatch_semaphore_signal(sem);
			}];
		}];
		if (dispatch_semaphore_wait(sem, dispatch_time(DISPATCH_TIME_NOW, 10 * NSEC_PER_SEC)) != 0) {
			return NULL;
		}
		return captured;
	}
	return NULL;
}

static runyx_png_result runyx_capture_screen_png(void) {
	runyx_png_result result = {NULL, 0};
	CGImageRef image = runyx_capture_main_display();
	if (!image) {
		return result;
	}
	CFMutableDataRef data = CFDataCreateMutable(NULL, 0);
	CGImageDestinationRef dest = CGImageDestinationCreateWithData(data, CFSTR("public.png"), 1, NULL);
	if (!dest) {
		CGImageRelease(image);
		CFRelease(data);
		return result;
	}
	CGImageDestinationAddImage(dest, image, NULL);
	bool ok = CGImageDestinationFinalize(dest);
	CGImageRelease(image);
	CFRelease(dest);
	if (!ok) {
		CFRelease(data);
		return result;
	}
	CFIndex len = CFDataGetLength(data);
	void *buf = malloc((size_t)len);
	CFDataGetBytes(data, CFRangeMake(0, len), buf);
	CFRelease(data);
	result.data = buf;
	result.length = (size_t)len;
	return result;
}

static void runyx_move_mouse(double x, double y) {
	CGWarpMouseCursorPosition(CGPointMake(x, y));
	CGAssociateMouseAndMouseCursorPosition(true);
}

static CGPoint runyx_current_mouse_location(void) {
	CGEventRef event = CGEventCreate(NULL);
	CGPoint p = CGEventGetLocation(event);
	CFRelease(event);
	return p;
}

static void runyx_click(CGMouseButton button, CGEventType down, CGEventType up) {
	CGPoint p = runyx_current_mouse_location();
	CGEventRef downEvent = CGEventCreateMouseEvent(NULL, down, p, button);
	CGEventRef upEvent = CGEventCreateMouseEvent(NULL, up, p, button);
	CGEventPost(kCGHIDEventTap, downEvent);
	CGEventPost(kCGHIDEventTap, upEvent);
	CFRelease(downEvent);
	CFRelease(upEvent);
}

static void runyx_scroll(int32_t dy) {
	CGEventRef event = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 1, dy);
	CGEventPost(kCGHIDEventTap, event);
	CFRelease(event);
}

static void runyx_type_unicode(UniChar *units, UniCharCount count) {
	CGEventRef down = CGEventCreateKeyboardEvent(NULL, 0, true);
	CGEventKeyboardSetUnicodeString(down, count, units);
	CGEventRef up = CGEventCreateKeyboardEvent(NULL, 0, false);
	CGEventKeyboardSetUnicodeString(up, count, units);
	CGEventPost(kCGHIDEventTap, down);
	CGEventPost(kCGHIDEventTap, up);
	CFRelease(down);
	CFRelease(up);
}

static void runyx_press_keycode(CGKeyCode code) {
	CGEventRef down = CGEventCreateKeyboardEvent(NULL, code, true);
	CGEventRef up = CGEventCreateKeyboardEvent(NULL, code, false);
	CGEventPost(kCGHIDEventTap, down);
	CGEventPost(kCGHIDEventTap, up);
	CFRelease(down);
	CFRelease(up);
}
*/
import "C"

// macOS virtual keycodes (HIToolbox's Events.h constants, hardcoded
// here to avoid pulling in the separate Carbon/HIToolbox header just
// for nine integers).
const (
	vkReturnMac     = 0x24
	vkTabMac        = 0x30
	vkSpaceMac      = 0x31
	vkDeleteMac     = 0x33 // Backspace
	vkEscapeMac     = 0x35
	vkLeftArrowMac  = 0x7B
	vkRightArrowMac = 0x7C
	vkDownArrowMac  = 0x7D
	vkUpArrowMac    = 0x7E
)

type darwinController struct{}

func newPlatformController() (Controller, error) {
	return darwinController{}, nil
}

func (darwinController) Screenshot() ([]byte, error) {
	result := C.runyx_capture_screen_png()
	if result.data == nil {
		return nil, errors.New("ScreenCaptureKit could not capture the screen (is Screen Recording allowed for Runyx in System Settings > Privacy & Security?)")
	}
	defer C.free(result.data)
	return C.GoBytes(result.data, C.int(result.length)), nil
}

func (darwinController) MoveMouse(x, y int) error {
	C.runyx_move_mouse(C.double(x), C.double(y))
	return nil
}

func (darwinController) Click(button string) error {
	var cgButton C.CGMouseButton
	var down, up C.CGEventType
	switch button {
	case "left", "":
		cgButton, down, up = C.kCGMouseButtonLeft, C.kCGEventLeftMouseDown, C.kCGEventLeftMouseUp
	case "right":
		cgButton, down, up = C.kCGMouseButtonRight, C.kCGEventRightMouseDown, C.kCGEventRightMouseUp
	case "middle":
		cgButton, down, up = C.kCGMouseButtonCenter, C.kCGEventOtherMouseDown, C.kCGEventOtherMouseUp
	default:
		return fmt.Errorf("unknown mouse button %q", button)
	}
	C.runyx_click(cgButton, down, up)
	return nil
}

func (darwinController) Scroll(dy int) error {
	C.runyx_scroll(C.int32_t(dy))
	return nil
}

func (darwinController) TypeText(text string) error {
	units := utf16Units(text)
	if len(units) == 0 {
		return nil
	}
	C.runyx_type_unicode((*C.UniChar)(unsafe.Pointer(&units[0])), C.UniCharCount(len(units)))
	return nil
}

func (darwinController) PressKey(key string) error {
	code, ok := namedKeyCode(key)
	if !ok {
		return fmt.Errorf("unknown key %q", key)
	}
	C.runyx_press_keycode(C.CGKeyCode(code))
	return nil
}

func utf16Units(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

func namedKeyCode(key string) (int, bool) {
	switch key {
	case "enter":
		return vkReturnMac, true
	case "tab":
		return vkTabMac, true
	case "escape":
		return vkEscapeMac, true
	case "space":
		return vkSpaceMac, true
	case "backspace":
		return vkDeleteMac, true
	case "left":
		return vkLeftArrowMac, true
	case "up":
		return vkUpArrowMac, true
	case "right":
		return vkRightArrowMac, true
	case "down":
		return vkDownArrowMac, true
	default:
		return 0, false
	}
}
