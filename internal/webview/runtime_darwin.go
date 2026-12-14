//go:build darwin

package webview

/*
#cgo darwin CFLAGS: -fobjc-arc
#cgo darwin LDFLAGS: -framework Cocoa -framework WebKit -framework Foundation

#include <stdlib.h>
#include "webview_darwin.h"
*/
import "C"
import "unsafe"

// DetectRuntime reports whether macOS WKWebView is available on this machine.
func DetectRuntime() Availability {
	cver := C.qv_wkwebview_version()
	if cver == nil {
		return Availability{}
	}
	defer C.free(unsafe.Pointer(cver))
	return Availability{
		Present: true,
		Version: C.GoString(cver),
	}
}
