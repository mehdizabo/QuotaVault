//go:build !darwin

package wailsapp

// setDockVisible is a no-op outside macOS: the activation policy is set at
// launch by the platform backend.
func setDockVisible(bool) {}
