package wailsapp

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const (
	tailscaleProbeTimeout     = 5 * time.Second
	tailscaleActionTimeout    = 20 * time.Second
	tailscaleLinkWait         = 2 * time.Second
	tailscaleDaemonWait       = 3 * time.Second
	tailscaleFunnelRetryEvery = 3 * time.Second
	tailscaleFunnelRetryFor   = 3 * time.Minute
	tailscaleDownloadTimeout  = 10 * time.Minute
	tailscaleDownloadLimit    = 200 << 20

	tailscaleLatestPkgURL  = "https://pkgs.tailscale.com/stable/Tailscale-latest-macos.pkg"
	tailscaleAppBundlePath = "/Applications/Tailscale.app"

	tailscaleStepInstall = "install"
	tailscaleStepConnect = "connect"
	tailscaleStepFunnel  = "funnel"
	tailscaleStepReady   = "ready"
)

var (
	errTailscaleMissing = errors.New("tailscale is not installed")
	tailscaleLinkRe     = regexp.MustCompile(`https://login\.tailscale\.com/[^\s"']+`)
)

// TailscaleSetupDTO is the state of the guided Tailscale setup: which step the
// user is on, whether Funnel exposes the mobile web app and the QR code for
// the phone.
type TailscaleSetupDTO struct {
	Step         string `json:"step"`
	Installed    bool   `json:"installed"`
	BackendState string `json:"backendState,omitempty"`
	Busy         bool   `json:"busy"`
	DNSName      string `json:"dnsName,omitempty"`
	FunnelActive bool   `json:"funnelActive"`
	URL          string `json:"url,omitempty"`
	PendingURL   string `json:"pendingURL,omitempty"`
	CanInstall   bool   `json:"canInstall"`
	QRDataURL    string `json:"qrDataURL,omitempty"`
	Error        string `json:"error,omitempty"`
}

// tailscaleSetup drives the guided Tailscale install / sign-in / Funnel flow.
// Only one action runs at a time; Restart cancels it and re-probes the system
// without touching any saved configuration.
type tailscaleSetup struct {
	mu         sync.Mutex
	port       func() int
	findBinary func() (string, error)
	run        func(ctx context.Context, bin string, onLine func(string), args ...string) (string, error)
	openPath   func(path string) error
	download   func(ctx context.Context, rawURL, destDir string) (string, error)

	retryEvery time.Duration
	retryFor   time.Duration

	busy       bool
	actionSeq  uint64
	cancel     context.CancelFunc
	pendingURL string
	lastError  string
	qrURL      string
	qrData     string
}

func newTailscaleSetup() *tailscaleSetup {
	return &tailscaleSetup{
		port:       mobileWebPortNumber,
		findBinary: defaultTailscaleBinary,
		run:        runTailscaleCommand,
		openPath:   openLocalPath,
		download:   downloadTailscaleInstaller,
		retryEvery: tailscaleFunnelRetryEvery,
		retryFor:   tailscaleFunnelRetryFor,
	}
}

func defaultTailscaleBinary() (string, error) {
	env := rebuildPathEnv(os.Environ())
	if path, err := lookPathIn("tailscale", env); err == nil {
		return path, nil
	}
	bundle := filepath.Join(tailscaleAppBundlePath, "Contents", "MacOS", "Tailscale")
	if info, err := os.Stat(bundle); err == nil && !info.IsDir() {
		return bundle, nil
	}
	return "", errTailscaleMissing
}

func openLocalPath(path string) error {
	return exec.Command("open", path).Run()
}

// runTailscaleCommand streams the combined output line by line so a blocking
// command (`tailscale up`) can surface its login link before it exits.
func runTailscaleCommand(ctx context.Context, bin string, onLine func(string), args ...string) (string, error) {
	command := exec.CommandContext(ctx, bin, args...)
	reader, writer := io.Pipe()
	command.Stdout = writer
	command.Stderr = writer
	if err := command.Start(); err != nil {
		_ = writer.Close()
		_ = reader.Close()
		return "", err
	}
	var (
		mu  sync.Mutex
		out strings.Builder
		wg  sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		scanner := bufio.NewScanner(reader)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			mu.Lock()
			out.WriteString(line)
			out.WriteString("\n")
			mu.Unlock()
			if onLine != nil {
				onLine(line)
			}
		}
		_ = reader.Close()
	}()
	err := command.Wait()
	_ = writer.Close()
	wg.Wait()
	mu.Lock()
	text := out.String()
	mu.Unlock()
	return text, err
}

func tailscaleDownloadDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate home directory: %w", err)
	}
	dir := filepath.Join(home, "Downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// downloadTailscaleInstaller fetches the official standalone macOS installer.
// The URL is a fixed constant, so no caller-supplied address reaches the
// network here.
func downloadTailscaleInstaller(ctx context.Context, rawURL, destDir string) (string, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	client := &http.Client{Timeout: tailscaleDownloadTimeout}
	response, err := client.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed: %s", response.Status)
	}
	name := "Tailscale.pkg"
	if response.Request != nil && response.Request.URL != nil {
		base := filepath.Base(response.Request.URL.Path)
		if strings.HasPrefix(strings.ToLower(base), "tailscale") && strings.HasSuffix(strings.ToLower(base), ".pkg") {
			name = base
		}
	}
	tmp, err := os.CreateTemp(destDir, "tailscale-*.pkg")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	written, copyErr := io.Copy(tmp, io.LimitReader(response.Body, tailscaleDownloadLimit+1))
	closeErr := tmp.Close()
	if copyErr != nil || closeErr != nil {
		_ = os.Remove(tmpPath)
		if copyErr != nil {
			return "", copyErr
		}
		return "", closeErr
	}
	if written > tailscaleDownloadLimit {
		_ = os.Remove(tmpPath)
		return "", errors.New("installer too large")
	}
	dest := filepath.Join(destDir, name)
	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return dest, nil
}

// ---------------------------------------------------------------------------
// State

func (t *tailscaleSetup) snapshot() TailscaleSetupDTO {
	dto := TailscaleSetupDTO{
		Step:       tailscaleStepInstall,
		CanInstall: runtime.GOOS == "darwin",
	}
	t.mu.Lock()
	dto.Busy = t.busy
	dto.PendingURL = t.pendingURL
	dto.Error = t.lastError
	t.mu.Unlock()

	bin, err := t.findBinary()
	if err != nil {
		return dto
	}
	dto.Installed = true
	dto.Step = tailscaleStepConnect

	ctx, cancel := context.WithTimeout(context.Background(), tailscaleProbeTimeout)
	out, err := t.run(ctx, bin, nil, "status", "--json")
	cancel()
	if err == nil {
		var status struct {
			BackendState string `json:"BackendState"`
			AuthURL      string `json:"AuthURL"`
			Self         struct {
				DNSName string `json:"DNSName"`
			} `json:"Self"`
		}
		if json.Unmarshal([]byte(out), &status) == nil {
			dto.BackendState = status.BackendState
			dto.DNSName = strings.TrimSuffix(strings.TrimSpace(status.Self.DNSName), ".")
			if dto.PendingURL == "" && status.AuthURL != "" && status.BackendState != "Running" {
				dto.PendingURL = status.AuthURL
			}
		}
	}
	if dto.BackendState == "Running" {
		dto.Step = tailscaleStepFunnel
		if t.funnelActive(bin) {
			dto.FunnelActive = true
			dto.Step = tailscaleStepReady
			if dto.DNSName != "" {
				dto.URL = "https://" + dto.DNSName
				dto.QRDataURL = t.qrCode(dto.URL)
			}
		}
	}
	return dto
}

func (t *tailscaleSetup) funnelActive(bin string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), tailscaleProbeTimeout)
	defer cancel()
	out, err := t.run(ctx, bin, nil, "funnel", "status", "--json")
	if err != nil {
		return false
	}
	var status struct {
		Web map[string]struct {
			Handlers map[string]struct {
				Proxy string `json:"Proxy"`
			} `json:"Handlers"`
		} `json:"Web"`
	}
	if json.Unmarshal([]byte(out), &status) != nil {
		return false
	}
	port := t.port()
	targets := []string{
		fmt.Sprintf("http://127.0.0.1:%d", port),
		fmt.Sprintf("http://localhost:%d", port),
	}
	for _, site := range status.Web {
		for _, handler := range site.Handlers {
			proxy := strings.TrimSuffix(strings.TrimSpace(handler.Proxy), "/")
			for _, target := range targets {
				if proxy == target {
					return true
				}
			}
		}
	}
	return false
}

func (t *tailscaleSetup) qrCode(link string) string {
	t.mu.Lock()
	if t.qrURL == link && t.qrData != "" {
		data := t.qrData
		t.mu.Unlock()
		return data
	}
	t.mu.Unlock()
	png, err := qrcode.Encode(link, qrcode.Medium, 512)
	if err != nil {
		return ""
	}
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
	t.mu.Lock()
	t.qrURL, t.qrData = link, data
	t.mu.Unlock()
	return data
}

// ---------------------------------------------------------------------------
// Actions

// start reserves the single action slot. It reports false when an action is
// already running.
func (t *tailscaleSetup) start() (context.Context, func(), bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.busy {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.busy = true
	t.actionSeq++
	seq := t.actionSeq
	t.cancel = cancel
	t.pendingURL = ""
	t.lastError = ""
	done := func() {
		t.mu.Lock()
		if t.actionSeq == seq {
			t.busy = false
			t.cancel = nil
		}
		t.mu.Unlock()
		cancel()
	}
	return ctx, done, true
}

func (t *tailscaleSetup) setPending(link string) {
	t.mu.Lock()
	if t.busy {
		t.pendingURL = link
	}
	t.mu.Unlock()
}

func (t *tailscaleSetup) clearPending() {
	t.mu.Lock()
	t.pendingURL = ""
	t.mu.Unlock()
}

func (t *tailscaleSetup) setError(message string) {
	message = strings.TrimSpace(message)
	if message == "" {
		message = "tailscale command failed"
	}
	t.mu.Lock()
	t.lastError = message
	t.mu.Unlock()
}

func (t *tailscaleSetup) pendingAndBusy() (string, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.pendingURL, t.busy
}

func findTailscaleLink(text string) string {
	return tailscaleLinkRe.FindString(text)
}

func (t *tailscaleSetup) funnelRetryEvery() time.Duration {
	if t.retryEvery > 0 {
		return t.retryEvery
	}
	return tailscaleFunnelRetryEvery
}

func (t *tailscaleSetup) funnelRetryFor() time.Duration {
	if t.retryFor > 0 {
		return t.retryFor
	}
	return tailscaleFunnelRetryFor
}

func firstMeaningfulLine(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			return line
		}
	}
	return ""
}

// install downloads the official installer and opens it. Completion is picked
// up by polling: once the binary exists the wizard moves on by itself.
func (t *tailscaleSetup) install() TailscaleSetupDTO {
	if _, err := t.findBinary(); err == nil {
		return t.snapshot()
	}
	if runtime.GOOS != "darwin" {
		t.setError("tailscale installation is only automated on macOS")
		return t.snapshot()
	}
	ctx, done, started := t.start()
	if !started {
		return t.snapshot()
	}
	go func() {
		defer done()
		dir, err := tailscaleDownloadDir()
		if err != nil {
			t.setError(err.Error())
			return
		}
		path, err := t.download(ctx, tailscaleLatestPkgURL, dir)
		if err != nil {
			if ctx.Err() == nil {
				t.setError(err.Error())
			}
			return
		}
		if err := t.openPath(path); err != nil && ctx.Err() == nil {
			t.setError(err.Error())
		}
	}()
	return t.snapshot()
}

// ensureDaemon launches the Tailscale app when its local daemon is not
// answering yet (fresh install, app never opened).
func (t *tailscaleSetup) ensureDaemon(bin string) {
	ctx, cancel := context.WithTimeout(context.Background(), tailscaleProbeTimeout)
	_, err := t.run(ctx, bin, nil, "status", "--json")
	cancel()
	if err == nil {
		return
	}
	info, statErr := os.Stat(tailscaleAppBundlePath)
	if statErr != nil || !info.IsDir() {
		return
	}
	_ = t.openPath(tailscaleAppBundlePath)
	time.Sleep(tailscaleDaemonWait)
}

// connect runs `tailscale up`. The command blocks until the browser sign-in
// completes, so it runs in the background and its login link is surfaced as
// PendingURL while it waits.
func (t *tailscaleSetup) connect() TailscaleSetupDTO {
	bin, err := t.findBinary()
	if err != nil {
		return t.snapshot()
	}
	if current := t.snapshot(); current.BackendState == "Running" {
		return current
	}
	ctx, done, started := t.start()
	if !started {
		return t.snapshot()
	}
	go func() {
		defer done()
		t.ensureDaemon(bin)
		out, err := t.run(ctx, bin, func(line string) {
			if link := findTailscaleLink(line); link != "" {
				t.setPending(link)
			}
		}, "up")
		if err != nil {
			if ctx.Err() == nil {
				t.setError(firstMeaningfulLine(out))
			}
			return
		}
		if ctx.Err() == nil {
			t.clearPending()
		}
	}()
	deadline := time.Now().Add(tailscaleLinkWait)
	for time.Now().Before(deadline) {
		if link, busy := t.pendingAndBusy(); link != "" || !busy {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return t.snapshot()
}

// enableFunnel exposes the mobile web port through Tailscale Funnel. When
// Funnel is not enabled on the tailnet the CLI returns a one-time link; the
// action keeps retrying in the background until the user confirms it.
func (t *tailscaleSetup) enableFunnel() TailscaleSetupDTO {
	bin, err := t.findBinary()
	if err != nil {
		return t.snapshot()
	}
	current := t.snapshot()
	if current.BackendState != "Running" {
		return current
	}
	if current.FunnelActive {
		return current
	}
	ctx, done, started := t.start()
	if !started {
		return t.snapshot()
	}
	go func() {
		defer done()
		t.runFunnel(ctx, bin)
	}()
	deadline := time.Now().Add(tailscaleLinkWait + time.Second)
	for time.Now().Before(deadline) {
		if link, busy := t.pendingAndBusy(); link != "" || !busy {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return t.snapshot()
}

func (t *tailscaleSetup) runFunnel(ctx context.Context, bin string) {
	port := strconv.Itoa(t.port())
	out, err := t.run(ctx, bin, func(line string) {
		if link := findTailscaleLink(line); link != "" {
			t.setPending(link)
		}
	}, "funnel", "--bg", port)
	if ctx.Err() != nil {
		return
	}
	if t.funnelActive(bin) {
		return
	}
	if link, _ := t.pendingAndBusy(); link == "" {
		if err != nil {
			t.setError(firstMeaningfulLine(out))
		}
		// Without a pending link there is nothing to wait for; let the poller
		// show the real state and the user can retry.
		return
	}
	ticker := time.NewTicker(t.funnelRetryEvery())
	defer ticker.Stop()
	deadline := time.NewTimer(t.funnelRetryFor())
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-deadline.C:
			t.setError("funnel is still disabled on the tailnet")
			return
		case <-ticker.C:
			if t.funnelActive(bin) {
				t.setPending("")
				return
			}
			retryCtx, cancel := context.WithTimeout(ctx, tailscaleActionTimeout)
			_, _ = t.run(retryCtx, bin, nil, "funnel", "--bg", port)
			cancel()
			if t.funnelActive(bin) {
				t.setPending("")
				return
			}
		}
	}
}

// restart cancels any running action and clears the wizard's transient state
// (pending links, errors). It never changes Tailscale configuration, the
// access key or registered passkeys: it only makes the procedure start over.
func (t *tailscaleSetup) restart() TailscaleSetupDTO {
	t.mu.Lock()
	cancel := t.cancel
	t.cancel = nil
	t.actionSeq++
	t.busy = false
	t.pendingURL = ""
	t.lastError = ""
	t.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return t.snapshot()
}

// ---------------------------------------------------------------------------
// Bound Service methods

// GetTailscaleSetup reports the current step of the guided phone-access setup.
func (s *Service) GetTailscaleSetup() TailscaleSetupDTO {
	return s.tailscaleManager().snapshot()
}

// InstallTailscale downloads the official installer and opens it.
func (s *Service) InstallTailscale() TailscaleSetupDTO {
	dto := s.tailscaleManager().install()
	slog.Info("tailscale setup: install", "step", dto.Step, "busy", dto.Busy)
	return dto
}

// ConnectTailscale starts `tailscale up` and surfaces the login link.
func (s *Service) ConnectTailscale() TailscaleSetupDTO {
	dto := s.tailscaleManager().connect()
	slog.Info("tailscale setup: connect", "step", dto.Step, "state", dto.BackendState, "busy", dto.Busy)
	return dto
}

// EnableTailscaleFunnel exposes the mobile web port through Funnel.
func (s *Service) EnableTailscaleFunnel() TailscaleSetupDTO {
	dto := s.tailscaleManager().enableFunnel()
	slog.Info("tailscale setup: funnel", "step", dto.Step, "active", dto.FunnelActive, "busy", dto.Busy)
	return dto
}

// RestartTailscaleSetup restarts the guided procedure without touching any
// saved data.
func (s *Service) RestartTailscaleSetup() TailscaleSetupDTO {
	return s.tailscaleManager().restart()
}

func (s *Service) tailscaleManager() *tailscaleSetup {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tailscale == nil {
		s.tailscale = newTailscaleSetup()
	}
	return s.tailscale
}
