package wailsapp

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const devRepoEnvVar = "QUOTAVAULT_DEV_DIR"

// releaseBuild is set to "true" via -ldflags in scripts/build-release.sh so a
// distributed binary can never enter Live Dev Mode even if env vars or flags
// are passed.
var releaseBuild = "false"

// isReleaseBuild reports whether this binary was compiled as a standalone
// distribution build with dev surfaces permanently disabled.
func isReleaseBuild() bool {
	return strings.EqualFold(strings.TrimSpace(releaseBuild), "true")
}

// resolveDevRepoDir finds the source checkout linked to a live-dev app bundle.
// Precedence: explicit --dev-dir flag, QUOTAVAULT_DEV_DIR env var, then
// Contents/Resources/dev-repo.txt next to the running macOS app binary.
func resolveDevRepoDir(flagVal string) string {
	if isReleaseBuild() {
		return ""
	}
	candidates := []string{
		strings.TrimSpace(flagVal),
		strings.TrimSpace(os.Getenv(devRepoEnvVar)),
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		marker := filepath.Join(filepath.Dir(exe), "..", "Resources", "dev-repo.txt")
		if raw, err := os.ReadFile(marker); err == nil {
			candidates = append(candidates, strings.TrimSpace(string(raw)))
		}
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		cleaned := filepath.Clean(candidate)
		if isValidDevRepo(cleaned) {
			return cleaned
		}
	}
	return ""
}

func isValidDevRepo(dir string) bool {
	if !fileExists(filepath.Join(dir, "go.mod")) {
		return false
	}
	if !fileExists(filepath.Join(dir, "frontend", "package.json")) {
		return false
	}
	return true
}

// noCacheHandler prevents WKWebView from serving stale assets when frontend/dist
// is served live from disk in dev mode.
func noCacheHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
		next.ServeHTTP(w, r)
	})
}

// appBundlePath returns the enclosing .app directory when exePath lives inside
// a macOS bundle (Something.app/Contents/MacOS/Binary), or "" otherwise.
func appBundlePath(exePath string) string {
	dir := filepath.Dir(exePath)
	if filepath.Base(dir) != "MacOS" {
		return ""
	}
	contents := filepath.Dir(dir)
	if filepath.Base(contents) != "Contents" {
		return ""
	}
	bundle := filepath.Dir(contents)
	if !strings.HasSuffix(bundle, ".app") {
		return ""
	}
	return bundle
}

// rebuildPathEnv prepends standard macOS / Homebrew / Go / pnpm directories to
// PATH so a Finder-launched .app bundle can still find pnpm and go.
func rebuildPathEnv(base []string) []string {
	home, _ := os.UserHomeDir()
	extra := []string{
		"/opt/homebrew/bin",
		"/usr/local/bin",
		"/usr/bin",
		"/bin",
	}
	if home != "" {
		extra = append(extra,
			filepath.Join(home, ".hermes", "tools", "pnpm-12.15.0-darwin-arm64"),
			filepath.Join(home, "Library", "pnpm"),
			filepath.Join(home, ".local", "share", "pnpm"),
			filepath.Join(home, "go", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, ".volta", "bin"),
			filepath.Join(home, ".nvm", "current", "bin"),
		)
	}
	// Also pick up any pnpm directory under ~/.hermes/tools/ if versioned.
	if home != "" {
		if matches, err := filepath.Glob(filepath.Join(home, ".hermes", "tools", "pnpm-*")); err == nil {
			extra = append(extra, matches...)
		}
	}

	existingPath := ""
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if strings.HasPrefix(entry, "PATH=") {
			existingPath = strings.TrimPrefix(entry, "PATH=")
			continue
		}
		out = append(out, entry)
	}

	seen := map[string]bool{}
	parts := make([]string, 0, len(extra)+8)
	for _, dir := range extra {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		parts = append(parts, dir)
	}
	for _, dir := range filepath.SplitList(existingPath) {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		parts = append(parts, dir)
	}
	out = append(out, "PATH="+strings.Join(parts, string(os.PathListSeparator)))
	return out
}

// lookPathIn resolves an executable against an explicit environment instead of
// the current process PATH: exec.Command would otherwise resolve the name with
// the app's own (minimal, Finder-launched) PATH before cmd.Env is consulted.
func lookPathIn(name string, env []string) (string, error) {
	path := ""
	for _, entry := range env {
		if strings.HasPrefix(entry, "PATH=") {
			path = strings.TrimPrefix(entry, "PATH=")
			break
		}
	}
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, name)
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("%q not found in PATH", name)
}

func runBuildCommand(ctx context.Context, dir string, env []string, name string, args ...string) error {
	resolved, err := lookPathIn(name, env)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, resolved, args...)
	cmd.Dir = dir
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(output))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		if msg != "" {
			return fmt.Errorf("%s %s failed: %v\n%s", name, strings.Join(args, " "), err, msg)
		}
		return fmt.Errorf("%s %s failed: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

// rebuildAndRelaunch builds frontend/dist and the Go binary from devDir,
// atomically replaces the current executable, schedules a relaunch after the
// current PID exits, and quits the running instance.
func rebuildAndRelaunch(ctx context.Context, devDir string, emit func(RebuildStatusDTO), quit func()) error {
	report := func(status RebuildStatusDTO) {
		if emit != nil {
			emit(status)
		}
	}

	exePath, err := os.Executable()
	if err != nil {
		report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
		return err
	}
	if resolved, err := filepath.EvalSymlinks(exePath); err == nil {
		exePath = resolved
	}

	env := rebuildPathEnv(os.Environ())
	buildCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()

	report(RebuildStatusDTO{Running: true, Phase: "frontend", Message: "Building frontend..."})
	if err := runBuildCommand(buildCtx, filepath.Join(devDir, "frontend"), env, "pnpm", "build"); err != nil {
		slog.Warn("dev rebuild frontend failed", "error", err)
		report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
		return err
	}

	report(RebuildStatusDTO{Running: true, Phase: "backend", Message: "Compiling Go binary..."})
	tmpBin := exePath + ".rebuild.tmp"
	if err := runBuildCommand(buildCtx, devDir, env, "go", "build", "-tags=production", "-o", tmpBin, "./cmd/quotavault"); err != nil {
		_ = os.Remove(tmpBin)
		slog.Warn("dev rebuild backend failed", "error", err)
		report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
		return err
	}
	if err := os.Chmod(tmpBin, 0o755); err != nil {
		_ = os.Remove(tmpBin)
		report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
		return err
	}
	if err := os.Rename(tmpBin, exePath); err != nil {
		_ = os.Remove(tmpBin)
		report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
		return err
	}

	report(RebuildStatusDTO{Running: true, Phase: "restarting", Message: "Restarting QuotaVault..."})

	pidStr := strconv.Itoa(os.Getpid())
	if runtime.GOOS == "darwin" {
		if bundle := appBundlePath(exePath); bundle != "" {
			script := `i=0; while kill -0 "$2" 2>/dev/null && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done; sleep 0.15; open -n "$1"`
			cmd := exec.Command("/bin/sh", "-c", script, "relaunch", bundle, pidStr)
			if err := cmd.Start(); err != nil {
				report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
				return err
			}
		} else {
			script := `i=0; while kill -0 "$2" 2>/dev/null && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done; sleep 0.15; "$1" >/dev/null 2>&1 &`
			cmd := exec.Command("/bin/sh", "-c", script, "relaunch", exePath, pidStr)
			if err := cmd.Start(); err != nil {
				report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
				return err
			}
		}
	} else {
		script := `i=0; while kill -0 "$2" 2>/dev/null && [ $i -lt 50 ]; do sleep 0.1; i=$((i+1)); done; sleep 0.15; "$1" >/dev/null 2>&1 &`
		cmd := exec.Command("/bin/sh", "-c", script, "relaunch", exePath, pidStr)
		if err := cmd.Start(); err != nil {
			report(RebuildStatusDTO{Running: false, Phase: "error", Error: err.Error()})
			return err
		}
	}

	// Give the frontend a brief moment to paint the "Restarting..." status before exiting.
	time.Sleep(150 * time.Millisecond)
	if quit != nil {
		quit()
	}
	return nil
}
