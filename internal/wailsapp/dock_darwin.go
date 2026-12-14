//go:build darwin

package wailsapp

/*
#cgo darwin CFLAGS: -x objective-c
#cgo darwin LDFLAGS: -framework Cocoa

#include <Cocoa/Cocoa.h>

static void qv_set_dock_visible(int visible) {
	[NSApp setActivationPolicy: visible ? NSApplicationActivationPolicyRegular
	                                     : NSApplicationActivationPolicyAccessory];
}
*/
import "C"

// setDockVisible shows or hides the Dock icon at runtime. Wails only reads the
// activation policy at launch, so a settings change needs this direct Cocoa
// call; callers must marshal it to the main thread.
func setDockVisible(visible bool) {
	if visible {
		C.qv_set_dock_visible(1)
		return
	}
	C.qv_set_dock_visible(0)
}
