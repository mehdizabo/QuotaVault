package wailsapp

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	fakeTSStatusNeedsLogin = `{"BackendState":"NeedsLogin","AuthURL":"https://login.tailscale.com/a/start123","Self":{"DNSName":""}}`
	fakeTSStatusRunning    = `{"BackendState":"Running","Self":{"DNSName":"host.tailnet.ts.net."}}`
	fakeTSFunnelInactive   = `{"TCP":{},"Web":{},"AllowFunnel":{}}`
	fakeTSFunnelActive     = `{"TCP":{"443":{"HTTPS":true}},"Web":{"host.tailnet.ts.net:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:4318"}}}},"AllowFunnel":{"host.tailnet.ts.net:443":true}}`
)

type fakeTailscaleBackend struct {
	mu           sync.Mutex
	installed    bool
	calls        []string
	outputs      map[string]string
	failures     map[string]error
	opened       []string
	downloads    []string
	downloadPath string
	blockKey     string
	blockCh      chan struct{}
}

func newFakeTailscaleBackend() *fakeTailscaleBackend {
	return &fakeTailscaleBackend{
		installed: true,
		outputs:   map[string]string{},
		failures:  map[string]error{},
	}
}

func (f *fakeTailscaleBackend) findBinary() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.installed {
		return "", errTailscaleMissing
	}
	return "/fake/tailscale", nil
}

func (f *fakeTailscaleBackend) run(ctx context.Context, _ string, onLine func(string), args ...string) (string, error) {
	key := strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, key)
	out := f.outputs[key]
	failure := f.failures[key]
	block := key == f.blockKey
	ch := f.blockCh
	f.mu.Unlock()
	if onLine != nil {
		for _, line := range strings.Split(out, "\n") {
			onLine(line)
		}
	}
	if block {
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-ch:
		}
	}
	return out, failure
}

func (f *fakeTailscaleBackend) openPath(path string) error {
	f.mu.Lock()
	f.opened = append(f.opened, path)
	f.mu.Unlock()
	return nil
}

func (f *fakeTailscaleBackend) download(_ context.Context, rawURL, _ string) (string, error) {
	f.mu.Lock()
	f.downloads = append(f.downloads, rawURL)
	path := f.downloadPath
	f.mu.Unlock()
	if path == "" {
		path = "/tmp/Tailscale.pkg"
	}
	return path, nil
}

func (f *fakeTailscaleBackend) set(key, output string, err error) {
	f.mu.Lock()
	f.outputs[key] = output
	if err != nil {
		f.failures[key] = err
	} else {
		delete(f.failures, key)
	}
	f.mu.Unlock()
}

func (f *fakeTailscaleBackend) recordedCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeTailscaleBackend) openedPaths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.opened...)
}

func newFakeTailscaleSetup() (*tailscaleSetup, *fakeTailscaleBackend) {
	backend := newFakeTailscaleBackend()
	setup := &tailscaleSetup{
		port:       func() int { return 4318 },
		findBinary: backend.findBinary,
		run:        backend.run,
		openPath:   backend.openPath,
		download:   backend.download,
		retryEvery: 10 * time.Millisecond,
		retryFor:   2 * time.Second,
	}
	return setup, backend
}

func waitTailscaleIdle(t *testing.T, setup *tailscaleSetup) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		setup.mu.Lock()
		busy := setup.busy
		setup.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("tailscale action did not finish")
}

func TestTailscaleSetupSteps(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		setup, backend := newFakeTailscaleSetup()
		backend.installed = false
		dto := setup.snapshot()
		if dto.Step != tailscaleStepInstall || dto.Installed || !dto.CanInstall {
			t.Fatalf("missing state = %+v", dto)
		}
	})

	t.Run("needs login", func(t *testing.T) {
		setup, backend := newFakeTailscaleSetup()
		backend.set("status --json", fakeTSStatusNeedsLogin, nil)
		dto := setup.snapshot()
		if dto.Step != tailscaleStepConnect || dto.BackendState != "NeedsLogin" || !dto.Installed {
			t.Fatalf("needs login state = %+v", dto)
		}
		if dto.PendingURL != "https://login.tailscale.com/a/start123" {
			t.Fatalf("pending login link = %q", dto.PendingURL)
		}
	})

	t.Run("running without funnel", func(t *testing.T) {
		setup, backend := newFakeTailscaleSetup()
		backend.set("status --json", fakeTSStatusRunning, nil)
		backend.set("funnel status --json", fakeTSFunnelInactive, nil)
		dto := setup.snapshot()
		if dto.Step != tailscaleStepFunnel || dto.BackendState != "Running" || dto.FunnelActive || dto.DNSName != "host.tailnet.ts.net" {
			t.Fatalf("running state = %+v", dto)
		}
	})

	t.Run("ready with qr", func(t *testing.T) {
		setup, backend := newFakeTailscaleSetup()
		backend.set("status --json", fakeTSStatusRunning, nil)
		backend.set("funnel status --json", fakeTSFunnelActive, nil)
		dto := setup.snapshot()
		if dto.Step != tailscaleStepReady || !dto.FunnelActive || dto.URL != "https://host.tailnet.ts.net" {
			t.Fatalf("ready state = %+v", dto)
		}
		if !strings.HasPrefix(dto.QRDataURL, "data:image/png;base64,") || len(dto.QRDataURL) < 200 {
			t.Fatalf("qr data url = %q", dto.QRDataURL)
		}
		again := setup.snapshot()
		if again.QRDataURL != dto.QRDataURL {
			t.Fatal("qr code should be cached for the same url")
		}
	})
}

func TestTailscaleSetupFunnelActiveMatching(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.set("funnel status --json", `{"Web":{"h:443":{"Handlers":{"/":{"Proxy":"http://localhost:4318/"}}}}}`, nil)
	if !setup.funnelActive("/fake/tailscale") {
		t.Fatal("localhost proxy should count as active")
	}
	backend.set("funnel status --json", `{"Web":{"h:443":{"Handlers":{"/":{"Proxy":"http://127.0.0.1:4319"}}}}}`, nil)
	if setup.funnelActive("/fake/tailscale") {
		t.Fatal("another port must not count as active")
	}
	backend.set("funnel status --json", "not json", nil)
	if setup.funnelActive("/fake/tailscale") {
		t.Fatal("unparsable funnel status must be inactive")
	}
}

func TestTailscaleSetupConnectSurfacesLoginLink(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.set("status --json", fakeTSStatusNeedsLogin, nil)
	backend.set("up", "To authenticate, visit:\n\n\thttps://login.tailscale.com/a/abc123\n", nil)
	backend.blockKey = "up"
	backend.blockCh = make(chan struct{})

	dto := setup.connect()
	if dto.Step != tailscaleStepConnect || !dto.Busy {
		t.Fatalf("connect state = %+v", dto)
	}
	if dto.PendingURL != "https://login.tailscale.com/a/abc123" {
		t.Fatalf("connect pending link = %q", dto.PendingURL)
	}
	// While `tailscale up` is waiting, another action is refused.
	second := setup.connect()
	if !second.Busy {
		t.Fatalf("second connect should report busy: %+v", second)
	}

	// Login completes: the command exits and the state turns Running.
	backend.set("status --json", fakeTSStatusRunning, nil)
	backend.set("funnel status --json", fakeTSFunnelInactive, nil)
	close(backend.blockCh)
	waitTailscaleIdle(t, setup)

	final := setup.snapshot()
	if final.BackendState != "Running" || final.Step != tailscaleStepFunnel || final.PendingURL != "" || final.Busy {
		t.Fatalf("after login = %+v", final)
	}
	calls := strings.Join(backend.recordedCalls(), ";")
	if !strings.Contains(calls, "up") || !strings.Contains(calls, "status --json") {
		t.Fatalf("calls = %s", calls)
	}
}

func TestTailscaleSetupInstallDownloadsAndOpens(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.installed = false
	backend.downloadPath = "/Users/x/Downloads/Tailscale-1.2.3-macos.pkg"

	dto := setup.install()
	if dto.Installed {
		t.Fatalf("install must not claim installed yet: %+v", dto)
	}
	waitTailscaleIdle(t, setup)

	backend.mu.Lock()
	downloads := append([]string(nil), backend.downloads...)
	backend.mu.Unlock()
	if len(downloads) != 1 || downloads[0] != tailscaleLatestPkgURL {
		t.Fatalf("downloads = %v", downloads)
	}
	opened := backend.openedPaths()
	if len(opened) != 1 || opened[0] != "/Users/x/Downloads/Tailscale-1.2.3-macos.pkg" {
		t.Fatalf("opened = %v", opened)
	}

	// Once the installer finishes, the binary appears and the wizard advances.
	backend.mu.Lock()
	backend.installed = true
	backend.mu.Unlock()
	backend.set("status --json", fakeTSStatusNeedsLogin, nil)
	if next := setup.snapshot(); next.Step != tailscaleStepConnect || !next.Installed {
		t.Fatalf("after install = %+v", next)
	}
}

func TestTailscaleSetupInstallReportsDownloadFailure(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.installed = false
	setup.download = func(context.Context, string, string) (string, error) {
		return "", errors.New("network down")
	}
	setup.install()
	waitTailscaleIdle(t, setup)
	if dto := setup.snapshot(); dto.Error == "" {
		t.Fatalf("download failure must surface an error: %+v", dto)
	}
}

func TestTailscaleSetupFunnelPendingThenRetry(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.set("status --json", fakeTSStatusRunning, nil)
	backend.set("funnel status --json", fakeTSFunnelInactive, nil)
	backend.set("funnel --bg 4318", "Funnel is not enabled on your tailnet.\n\nTo enable, visit:\n\n\thttps://login.tailscale.com/f/funnel?node=xyz\n", errors.New("exit status 1"))

	dto := setup.enableFunnel()
	if dto.Step != tailscaleStepFunnel || !dto.Busy {
		t.Fatalf("enable funnel state = %+v", dto)
	}
	if dto.PendingURL != "https://login.tailscale.com/f/funnel?node=xyz" {
		t.Fatalf("funnel pending link = %q", dto.PendingURL)
	}

	// The user confirms in the browser; the retry loop notices Funnel is on.
	backend.set("funnel status --json", fakeTSFunnelActive, nil)
	waitTailscaleIdle(t, setup)

	final := setup.snapshot()
	if final.Step != tailscaleStepReady || !final.FunnelActive || final.URL != "https://host.tailnet.ts.net" || final.PendingURL != "" || final.Error != "" {
		t.Fatalf("after funnel confirmation = %+v", final)
	}
	calls := strings.Join(backend.recordedCalls(), ";")
	if !strings.Contains(calls, "funnel --bg 4318") {
		t.Fatalf("calls = %s", calls)
	}
}

func TestTailscaleSetupRestartCancelsAndKeepsSavedState(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.set("status --json", `{"BackendState":"NeedsLogin","Self":{"DNSName":""}}`, nil)
	backend.set("up", "To authenticate, visit:\n	https://login.tailscale.com/a/abc123\n", nil)
	backend.blockKey = "up"
	backend.blockCh = make(chan struct{})

	if dto := setup.connect(); !dto.Busy || dto.PendingURL == "" {
		t.Fatalf("connect state = %+v", dto)
	}

	// Restart aborts the pending login attempt and clears transient state.
	dto := setup.restart()
	if dto.Busy || dto.PendingURL != "" || dto.Error != "" {
		t.Fatalf("after restart = %+v", dto)
	}
	close(backend.blockCh)

	// Restart never runs destructive Tailscale commands.
	for _, call := range backend.recordedCalls() {
		for _, forbidden := range []string{"reset", "down", "logout"} {
			if strings.Contains(call, forbidden) {
				t.Fatalf("restart ran a destructive command %q (all: %s)", call, strings.Join(backend.recordedCalls(), ";"))
			}
		}
	}
	if len(backend.openedPaths()) != 0 {
		t.Fatalf("restart opened paths: %v", backend.openedPaths())
	}

	// With Funnel already active the restarted wizard lands on the ready step.
	backend.set("status --json", fakeTSStatusRunning, nil)
	backend.set("funnel status --json", fakeTSFunnelActive, nil)
	if ready := setup.restart(); ready.Step != tailscaleStepReady || !ready.FunnelActive {
		t.Fatalf("restart on configured node = %+v", ready)
	}
}

func TestTailscaleSetupRestartAllowsNewActionAfterCancel(t *testing.T) {
	setup, backend := newFakeTailscaleSetup()
	backend.set("status --json", fakeTSStatusNeedsLogin, nil)
	backend.set("up", "https://login.tailscale.com/a/first\n", nil)
	backend.blockKey = "up"
	backend.blockCh = make(chan struct{})
	setup.connect()
	dto := setup.restart()
	if dto.Busy {
		t.Fatalf("restart should clear busy: %+v", dto)
	}
	// A fresh action can start right away.
	backend.mu.Lock()
	backend.blockKey = ""
	backend.mu.Unlock()
	if again := setup.connect(); !again.Busy && again.Step == tailscaleStepConnect && again.PendingURL == "" {
		t.Fatalf("second connect after restart = %+v", again)
	}
	close(backend.blockCh)
	waitTailscaleIdle(t, setup)
}

func TestServiceTailscaleSetupDelegates(t *testing.T) {
	service := newDemoService(t)
	setup, backend := newFakeTailscaleSetup()
	backend.installed = false
	service.tailscale = setup

	if dto := service.GetTailscaleSetup(); dto.Step != tailscaleStepInstall {
		t.Fatalf("service status = %+v", dto)
	}
	if dto := service.RestartTailscaleSetup(); dto.Step != tailscaleStepInstall || dto.Error != "" {
		t.Fatalf("service restart = %+v", dto)
	}
}
