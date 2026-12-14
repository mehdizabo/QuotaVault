//go:build !darwin && !windows

package clipboard

import "errors"

// Write puts text on the clipboard.
func Write(string) error { return errors.New("clipboard: unsupported platform") }
