package wailsapp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ensureUserPath extends PATH with the per-user bin directories a Finder- or
// Spotlight-launched .app does not inherit from the shell. Providers locate
// their CLIs (codex, claude, agy, ...) with exec.LookPath, so without this the
// widget claims the CLIs are missing just because it was not started from a
// terminal.
func ensureUserPath() {
	if runtime.GOOS != "darwin" {
		return
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	extras := []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin", "/bin"}
	if home != "" {
		extras = append(extras,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, "go", "bin"),
		)
		if matches, err := filepath.Glob(filepath.Join(home, ".hermes", "tools", "pnpm-*")); err == nil {
			extras = append(extras, matches...)
		}
	}
	seen := make(map[string]bool)
	parts := make([]string, 0, len(extras)+8)
	for _, dir := range append(extras, filepath.SplitList(os.Getenv("PATH"))...) {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		parts = append(parts, dir)
	}
	_ = os.Setenv("PATH", strings.Join(parts, string(os.PathListSeparator)))
}
