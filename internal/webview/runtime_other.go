//go:build !windows && !darwin

package webview

// DetectRuntime always reports absent off Windows and macOS.
func DetectRuntime() Availability { return Availability{} }
