//go:build !windows

// Reused from QuotaDock (https://github.com/jungdosa/QuotaDock), MIT License — Copyright (c) 2026 jungdosa.

package process

import "os/exec"

func configureCommand(*exec.Cmd) {}
