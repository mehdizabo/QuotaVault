//go:build !windows && !darwin

package windows

// MonitorWorkAreas returns nil on platforms without a native display enumerator.
func MonitorWorkAreas() []Rect { return nil }
