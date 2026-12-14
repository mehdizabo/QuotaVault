//go:build darwin

package antigravity

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/process"
)

var sharedCLIClient = &cliClient{prepare: prepareAGY, run: runAGY, now: time.Now}

func defaultCLIClient() *cliClient { return sharedCLIClient }

func prepareAGY() (process.CommandSpec, error) {
	path, err := findAGYExecutable(os.Getenv, exec.LookPath)
	if err != nil {
		return process.CommandSpec{}, err
	}
	dir, err := agyProbeDirectory()
	if err != nil {
		return process.CommandSpec{}, err
	}
	return process.CommandSpec{Name: path, Dir: dir, Env: cliEnvironmentDarwin(os.Getenv)}, nil
}

// findAGYExecutable accepts only the documented per-user install location.
// PATH is consulted first, but a binary found elsewhere is never trusted.
func findAGYExecutable(getenv func(string) string, lookPath func(string) (string, error)) (string, error) {
	home := getenv("HOME")
	if !filepath.IsAbs(home) {
		return "", errCLIUnavailable
	}
	candidate := filepath.Join(home, ".local", "bin", "agy")
	allowed := func(path string) bool {
		return filepath.IsAbs(path) && filepath.Clean(path) == candidate && regularUnredirectedFile(candidate)
	}
	if path, err := lookPath("agy"); err == nil && allowed(path) {
		return filepath.Clean(path), nil
	}
	if allowed(candidate) {
		return candidate, nil
	}
	return "", errCLIUnavailable
}

// regularUnredirectedFile rejects symlinked candidates and symlinked ancestors
// so a planted link cannot redirect the probe to a different binary.
func regularUnredirectedFile(path string) bool {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	for current := filepath.Dir(path); ; current = filepath.Dir(current) {
		info, err := os.Lstat(current)
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return false
		}
		if filepath.Dir(current) == current {
			return true
		}
	}
}

func agyProbeDirectory() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(cache) {
		return "", errCLIUnavailable
	}
	dir := filepath.Join(cache, "QuotaVault", "agy-probe")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", errCLIUnavailable
	}
	if err := emptyAGYProbe(dir); err != nil {
		return "", err
	}
	return dir, nil
}

func emptyAGYProbe(dir string) error {
	entries, err := os.ReadDir(dir)
	// Never delete unexpected files: refuse to run in a contaminated directory.
	if err != nil || len(entries) != 0 {
		return errCLIUnavailable
	}
	return nil
}

func runAGY(ctx context.Context, spec process.CommandSpec, log process.LogFunc) ([]byte, error) {
	if err := emptyAGYProbe(spec.Dir); err != nil {
		return nil, err
	}
	runner := process.Runner{Timeout: cliUsageTimeout, MaxOutputBytes: cliOutputLimit, MaxStderrBytes: cliOutputLimit, Log: log}
	return runner.RunOutput(ctx, spec)
}

func cliEnvironmentDarwin(getenv func(string) string) []string {
	// An explicit environment prevents inheriting provider credentials.
	env := make([]string, 0, 12)
	for _, name := range []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "XDG_CONFIG_HOME"} {
		if value := getenv(name); value != "" {
			env = append(env, name+"="+value)
		}
	}
	// A quota probe must not start agy's self-updater.
	return append(env, "AGY_CLI_DISABLE_AUTO_UPDATE=true")
}
