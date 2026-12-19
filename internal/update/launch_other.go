//go:build !windows

// Reused from QuotaDock (https://github.com/jungdosa/QuotaDock), MIT License — Copyright (c) 2026 jungdosa.

package update

import "errors"

type ProcessLauncher struct{}

func (ProcessLauncher) Launch(string, string) error {
	return errors.New("automatic update installation is only supported on Windows")
}
