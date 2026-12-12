//go:build windows

package windows

import (
	"sync"
	"syscall"
	"unsafe"
)

const monitorInfoFlagPrimary = 0x00000001

type winRect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	Size          uint32
	Monitor, Work winRect
	Flags         uint32
}

var (
	monitorUser32       = syscall.NewLazyDLL("user32.dll")
	enumDisplayMonitors = monitorUser32.NewProc("EnumDisplayMonitors")
	getMonitorInfo      = monitorUser32.NewProc("GetMonitorInfoW")
)

var (
	monitorAreasMu      sync.Mutex
	monitorAreas        []Rect
	monitorEnumOnce     sync.Once
	monitorEnumCallback uintptr
)

// MonitorWorkAreas reports each display's work area in virtual screen
// coordinates, primary monitor first.
func MonitorWorkAreas() []Rect {
	monitorAreasMu.Lock()
	defer monitorAreasMu.Unlock()
	monitorEnumOnce.Do(func() {
		monitorEnumCallback = syscall.NewCallback(func(monitor, hdc, raw, data uintptr) uintptr {
			info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
			ok, _, _ := getMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
			if ok != 0 {
				r := info.Work
				area := Rect{X: int(r.Left), Y: int(r.Top), Width: int(r.Right - r.Left), Height: int(r.Bottom - r.Top)}
				if info.Flags&monitorInfoFlagPrimary != 0 {
					monitorAreas = append([]Rect{area}, monitorAreas...)
				} else {
					monitorAreas = append(monitorAreas, area)
				}
			}
			return 1
		})
	})
	monitorAreas = monitorAreas[:0]
	enumDisplayMonitors.Call(0, 0, monitorEnumCallback, 0)
	return append([]Rect{}, monitorAreas...)
}
