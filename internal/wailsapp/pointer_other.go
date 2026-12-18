//go:build !darwin || !cgo

package wailsapp

func cursorPosition() (float64, float64, bool) {
	return 0, 0, false
}

func commandHeld() bool {
	return false
}
