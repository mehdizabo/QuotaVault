//go:build darwin

package antigravity

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func darwinTempHome(t *testing.T) string {
	t.Helper()
	// /var is a symlink on macOS; HOME in production is canonical, and the
	// finder rejects symlinked ancestors on purpose.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func TestFindAGYExecutableDarwin(t *testing.T) {
	home := darwinTempHome(t)
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	agy := filepath.Join(bin, "agy")
	if err := os.WriteFile(agy, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	getenv := func(name string) string {
		if name == "HOME" {
			return home
		}
		return ""
	}
	lookPath := func(string) (string, error) { return "", errors.New("not found") }
	if got, err := findAGYExecutable(getenv, lookPath); err != nil || got != agy {
		t.Fatalf("found %q, %v", got, err)
	}
	// A PATH hit somewhere else must not authorize a different binary.
	elsewhere := filepath.Join(t.TempDir(), "agy")
	if err := os.WriteFile(elsewhere, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	hijacked := func(string) (string, error) { return elsewhere, nil }
	if got, err := findAGYExecutable(getenv, hijacked); err != nil || got != agy {
		t.Fatalf("hijacked PATH found %q, %v", got, err)
	}
	// Without the documented install location nothing is accepted.
	if _, err := findAGYExecutable(func(string) string { return t.TempDir() }, hijacked); !errors.Is(err, errCLIUnavailable) {
		t.Fatalf("missing agy error = %v", err)
	}
}

func TestFindAGYExecutableRejectsSymlink(t *testing.T) {
	home := darwinTempHome(t)
	bin := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "agy-real")
	if err := os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(bin, "agy")); err != nil {
		t.Fatal(err)
	}
	getenv := func(name string) string {
		if name == "HOME" {
			return home
		}
		return ""
	}
	if _, err := findAGYExecutable(getenv, func(string) (string, error) { return "", errors.New("not found") }); !errors.Is(err, errCLIUnavailable) {
		t.Fatalf("symlinked agy error = %v", err)
	}
}

func TestAGYProbeDirectoryDarwin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir, err := agyProbeDirectory()
	if err != nil {
		t.Fatal(err)
	}
	if dir != filepath.Join(home, "Library", "Caches", "QuotaVault", "agy-probe") {
		t.Fatalf("probe dir = %q", dir)
	}
	if err := os.WriteFile(filepath.Join(dir, "leftover"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := agyProbeDirectory(); !errors.Is(err, errCLIUnavailable) {
		t.Fatalf("contaminated probe dir error = %v", err)
	}
}

func TestDefaultCLIClientDarwin(t *testing.T) {
	if defaultCLIClient() == nil || NewLocalClient().cli == nil {
		t.Fatal("CLI disabled on darwin")
	}
}

func TestCLIEnvironmentDarwinAllowlist(t *testing.T) {
	want := []string{"PATH", "HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG", "LC_ALL", "XDG_CONFIG_HOME"}
	var requested []string
	env := cliEnvironmentDarwin(func(key string) string { requested = append(requested, key); return "fake" })
	if len(requested) != len(want) || len(env) != len(want)+1 {
		t.Fatal("child environment allowlist changed")
	}
	for index, key := range want {
		if requested[index] != key || env[index] != key+"=fake" {
			t.Fatalf("entry %d = %q, want %q", index, requested[index], key)
		}
	}
	for _, entry := range env {
		for _, prefix := range []string{"ANTIGRAVITY_", "GEMINI_", "GOOGLE_"} {
			if strings.HasPrefix(entry, prefix) {
				t.Fatal("credential environment leaked")
			}
		}
	}
	if empty := cliEnvironmentDarwin(func(string) string { return "" }); !reflect.DeepEqual(empty, []string{"AGY_CLI_DISABLE_AUTO_UPDATE=true"}) {
		t.Fatal("empty parent environment lost the fixed background-update guard")
	}
}

func TestLiveAGYCLIQuota(t *testing.T) {
	if os.Getenv("QUOTAVAULT_LIVE_ANTIGRAVITY_CLI") != "1" {
		t.Skip("set QUOTAVAULT_LIVE_ANTIGRAVITY_CLI=1 to probe the installed agy CLI")
	}
	ctx, cancel := context.WithTimeout(context.Background(), cliUsageTimeout)
	defer cancel()
	raw, err := defaultCLIClient().fetch(ctx)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := NormalizeQuota(raw, time.Now())
	if err != nil || len(snapshot.Limits) == 0 {
		t.Fatalf("normalized %d limits, %v", len(snapshot.Limits), err)
	}
	t.Logf("agy CLI quota: plan=%s limits=%d", snapshot.Plan, len(snapshot.Limits))
}
