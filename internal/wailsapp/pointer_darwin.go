//go:build darwin && cgo

package wailsapp

/*
#cgo darwin LDFLAGS: -framework CoreGraphics
#include <CoreGraphics/CoreGraphics.h>

static int qvCursorPosition(double *x, double *y) {
	CGEventRef event = CGEventCreate(NULL);
	if (event == NULL) {
		return 0;
	}
	CGPoint point = CGEventGetLocation(event);
	CFRelease(event);
	*x = (double)point.x;
	*y = (double)point.y;
	return 1;
}

static int qvCommandHeld(void) {
	CGEventFlags flags = CGEventSourceFlagsState(kCGEventSourceStateHIDSystemState);
	return (flags & kCGEventFlagMaskCommand) != 0 ? 1 : 0;
}
*/
import "C"

func cursorPosition() (float64, float64, bool) {
	var x, y C.double
	if C.qvCursorPosition(&x, &y) == 0 {
		return 0, 0, false
	}
	return float64(x), float64(y), true
}

func commandHeld() bool {
	return C.qvCommandHeld() != 0
}
