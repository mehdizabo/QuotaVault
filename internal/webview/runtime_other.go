//go:build !darwin

package webview

// DetectRuntime always reports absent off macOS.
func DetectRuntime() Availability { return Availability{} }
