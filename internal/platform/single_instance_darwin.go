//go:build darwin

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// SingleInstanceGuard holds an exclusive advisory lock on a file in the user's
// cache directory. The kernel releases the lock when the process exits, so a
// crash never leaves a stale guard behind the way a leftover lock file would.
type SingleInstanceGuard struct {
	file *os.File
}

func lockPath() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "QuotaVault", "instance.lock"), nil
}

func AcquireSingleInstance() (*SingleInstanceGuard, bool, error) {
	path, err := lockPath()
	if err != nil {
		return &SingleInstanceGuard{}, false, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return &SingleInstanceGuard{}, false, nil
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		// A missing guard must not keep the widget from starting; without the
		// lock the app simply runs without duplicate detection.
		return &SingleInstanceGuard{}, false, nil
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = file.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, true, nil
		}
		return &SingleInstanceGuard{}, false, nil
	}
	return &SingleInstanceGuard{file: file}, false, nil
}

func (g *SingleInstanceGuard) Close() {
	if g == nil || g.file == nil {
		return
	}
	_ = syscall.Flock(int(g.file.Fd()), syscall.LOCK_UN)
	_ = g.file.Close()
	g.file = nil
}

// RegisterMainWindow is a Windows window-property trick; Cocoa already owns a
// single NSWindow per Fyne window.
func RegisterMainWindow(uintptr) bool { return true }

// ActivateExistingWindow cannot reach another process's NSWindow without an
// IPC channel. Launching a second copy is a no-op instead of opening a second
// widget.
func ActivateExistingWindow() bool { return false }
