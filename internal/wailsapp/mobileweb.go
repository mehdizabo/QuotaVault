package wailsapp

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/settings"
)

const (
	// mobileWebPort is the fixed loopback port Tailscale Funnel forwards to.
	mobileWebPort = 4318

	mobileWebEnvPort = "QUOTAVAULT_WEB_PORT"

	webKeyFileName     = "web-key.txt"
	webKeyCookieName   = "qv_web_key"
	webKeyCookieMaxAge = 31536000

	webLoginFailureDelay = 200 * time.Millisecond
	webKeyBytes          = 16

	tailscaleStatusTimeout = 2 * time.Second

	mobileWebCSP = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'"

	mobileFallbackColor = "#8b9bb4"
)

//go:embed webui/*
var webuiAssets embed.FS

// paletteHex mirrors the --qv-palette-* dark palette in
// frontend/src/styles/theme.css. Provider colours are palette ids in settings,
// while the mobile snapshot needs concrete hex values.
var paletteHex = map[string]string{
	"white":   "#f4f7fb",
	"slate":   "#7e8fa6",
	"gray":    "#9aa7b7",
	"red":     "#e0656c",
	"orange":  "#dd9a63",
	"amber":   "#e0a94e",
	"yellow":  "#d7bd5a",
	"lime":    "#9bbe67",
	"green":   "#5fb88a",
	"emerald": "#4fb397",
	"teal":    "#45a9a5",
	"cyan":    "#4fa6c1",
	"sky":     "#5b9ccb",
	"blue":    "#5b8def",
	"indigo":  "#7c8aed",
	"violet":  "#9b8cec",
	"purple":  "#a78bd8",
}

// ---------------------------------------------------------------------------
// Web key persistence

func webKeyPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("locate user config: %w", err)
	}
	return filepath.Join(dir, "QuotaVault", webKeyFileName), nil
}

// ensureWebKey returns the persistent mobile web key, creating it on first
// use. The file is 0600 and the key is 16 random bytes base32-encoded without
// padding (26 uppercase characters).
func ensureWebKey() (string, error) {
	path, err := webKeyPath()
	if err != nil {
		return "", err
	}
	if key := readWebKey(); key != "" {
		return key, nil
	}
	raw := make([]byte, webKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate web key: %w", err)
	}
	key := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", fmt.Errorf("create config dir: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("write web key: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("chmod web key: %w", err)
	}
	if _, err := file.WriteString(key + "\n"); err != nil {
		_ = file.Close()
		return "", fmt.Errorf("write web key: %w", err)
	}
	if err := file.Close(); err != nil {
		return "", fmt.Errorf("close web key: %w", err)
	}
	return key, nil
}

// readWebKey reads the stored key, returning an empty string when the file is
// missing or unreadable.
func readWebKey() string {
	path, err := webKeyPath()
	if err != nil {
		return ""
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// ---------------------------------------------------------------------------
// Bound GetWebAccess

func mobileWebPortNumber() int {
	if raw := strings.TrimSpace(os.Getenv(mobileWebEnvPort)); raw != "" {
		if port, err := strconv.Atoi(raw); err == nil && port > 0 && port <= 65535 {
			return port
		}
	}
	return mobileWebPort
}

// GetWebAccess reports the embedded mobile web server's local address, public
// Tailscale URL (when detectable), port and key.
func (s *Service) GetWebAccess() WebAccessDTO {
	port := mobileWebPortNumber()
	return WebAccessDTO{
		URL:      tailscalePublicURL(),
		LocalURL: fmt.Sprintf("http://127.0.0.1:%d", port),
		Key:      readWebKey(),
		Port:     port,
	}
}

// tailscalePublicURL asks the local Tailscale daemon for this node's DNS name
// and reports the HTTPS endpoint the funnel serves. Any failure yields "".
func tailscalePublicURL() string {
	env := rebuildPathEnv(os.Environ())
	return tailscalePublicURLFor(env)
}

func tailscalePublicURLFor(env []string) string {
	path, err := lookPathIn("tailscale", env)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), tailscaleStatusTimeout)
	defer cancel()
	output, err := runTailscaleStatus(ctx, path, env)
	if err != nil {
		return ""
	}
	return tailscaleURLFromStatus(output)
}

func runTailscaleStatus(ctx context.Context, path string, env []string) ([]byte, error) {
	command := exec.CommandContext(ctx, path, "status", "--json")
	command.Env = env
	return command.Output()
}

func tailscaleURLFromStatus(output []byte) string {
	var status struct {
		Self struct {
			DNSName string `json:"DNSName"`
		} `json:"Self"`
	}
	if err := json.Unmarshal(output, &status); err != nil {
		return ""
	}
	return tailscaleURLFromDNSName(status.Self.DNSName)
}

func tailscaleURLFromDNSName(raw string) string {
	dns := strings.TrimSuffix(strings.TrimSpace(raw), ".")
	if dns == "" || strings.ContainsAny(dns, " /\\") {
		return ""
	}
	return "https://" + dns
}

// ---------------------------------------------------------------------------
// Mobile snapshot DTOs

// MobileLabelsDTO carries the localized strings the mobile UI needs.
type MobileLabelsDTO struct {
	Remaining string `json:"remaining"`
	Used      string `json:"used"`
	Wallet    string `json:"wallet"`
	Updated   string `json:"updated"`
	Refresh   string `json:"refresh"`
	Error     string `json:"error"`
}

// MobileWindowDTO is one sanitized usage window.
type MobileWindowDTO struct {
	Label     string   `json:"label"`
	Percent   *float64 `json:"percent"`
	Unknown   bool     `json:"unknown"`
	Countdown string   `json:"countdown"`
	Severity  string   `json:"severity"`
}

// MobileProviderDTO is one visible, connected provider card.
type MobileProviderDTO struct {
	ID      string            `json:"id"`
	Name    string            `json:"name"`
	Plan    string            `json:"plan"`
	Status  string            `json:"status"`
	Color   string            `json:"color"`
	Windows []MobileWindowDTO `json:"windows"`
}

// MobileWalletEntryDTO is one saved wallet key's sanitized balance.
type MobileWalletEntryDTO struct {
	Label   string `json:"label"`
	Balance string `json:"balance"`
	Muted   bool   `json:"muted"`
}

// MobileWalletDTO is the wallet block: total plus per-entry balances.
type MobileWalletDTO struct {
	Total   string                 `json:"total"`
	Entries []MobileWalletEntryDTO `json:"entries"`
}

// MobileSnapshotDTO is the sanitized payload served to the mobile web app. It
// never carries secrets, wallet endpoints/previews or the full config.
type MobileSnapshotDTO struct {
	GeneratedAt string              `json:"generatedAt"`
	UsageMode   string              `json:"usageMode"`
	Labels      MobileLabelsDTO     `json:"labels"`
	Providers   []MobileProviderDTO `json:"providers"`
	Wallet      MobileWalletDTO     `json:"wallet"`
}

func (s *Service) mobileSnapshot() MobileSnapshotDTO {
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	return s.mobileSnapshotFrom(s.snapshot(), now)
}

func (s *Service) mobileSnapshotFrom(snapshot AppSnapshot, now time.Time) MobileSnapshotDTO {
	return buildMobileSnapshot(snapshot, now)
}

func buildMobileSnapshot(snapshot AppSnapshot, now time.Time) MobileSnapshotDTO {
	config := snapshot.Config
	labels := MobileLabelsDTO{
		Remaining: snapshotText(snapshot.Strings, "settings.usage_remaining", "Remaining"),
		Used:      snapshotText(snapshot.Strings, "settings.usage_used", "Used"),
		Wallet:    snapshotText(snapshot.Strings, "settings.tab.wallet", "Wallet"),
		Updated:   "Updated",
		Refresh:   snapshotText(snapshot.Strings, "action.refresh", "Refresh"),
		Error:     "Connection error",
	}
	providers := buildMobileProviders(snapshot, config)
	wallet := buildMobileWallet(snapshot, config)
	return MobileSnapshotDTO{
		GeneratedAt: now.UTC().Format(time.RFC3339),
		UsageMode:   string(config.UsageMode),
		Labels:      labels,
		Providers:   providers,
		Wallet:      wallet,
	}
}

func snapshotText(stringsMap map[string]string, key, fallback string) string {
	if value, ok := stringsMap[key]; ok && strings.TrimSpace(value) != "" {
		return value
	}
	return fallback
}

func buildMobileProviders(snapshot AppSnapshot, config settings.Config) []MobileProviderDTO {
	providers := make([]MobileProviderDTO, 0)
	for _, lane := range snapshot.Lanes {
		if lane.Provider == "wallet" || !lane.Visible || lane.Status != "connected" {
			continue
		}
		if lane.Provider == "antigravity" {
			gemini := make([]UsageRowDTO, 0)
			claude := make([]UsageRowDTO, 0)
			for _, row := range lane.Rows {
				if row.Group == "gemini" || strings.Contains(strings.ToLower(row.Label), "gemini") {
					gemini = append(gemini, row)
				} else {
					claude = append(claude, row)
				}
			}
			if config.ShowAGGemini {
				providers = append(providers, MobileProviderDTO{
					ID:      "antigravity-gemini",
					Name:    "AG Gemini",
					Plan:    lane.Plan,
					Status:  lane.Status,
					Color:   resolveProviderColor("antigravity-gemini", config.ProviderColors),
					Windows: mobileWindows(gemini),
				})
			}
			if config.ShowAGClaude {
				providers = append(providers, MobileProviderDTO{
					ID:      "antigravity-claude",
					Name:    "AG Claude",
					Plan:    lane.Plan,
					Status:  lane.Status,
					Color:   resolveProviderColor("antigravity", config.ProviderColors),
					Windows: mobileWindows(claude),
				})
			}
			continue
		}
		name := lane.DisplayName
		if name == "" {
			name = lane.Name
		}
		colorKey := lane.ColorKey
		if colorKey == "" {
			colorKey = lane.Provider
		}
		providers = append(providers, MobileProviderDTO{
			ID:      lane.Provider,
			Name:    name,
			Plan:    lane.Plan,
			Status:  lane.Status,
			Color:   resolveProviderColor(colorKey, config.ProviderColors),
			Windows: mobileWindows(lane.Rows),
		})
	}
	return providers
}

func mobileWindows(rows []UsageRowDTO) []MobileWindowDTO {
	windows := make([]MobileWindowDTO, 0, len(rows))
	for _, row := range rows {
		label := row.DisplayLabel
		if label == "" {
			label = row.Label
		}
		window := MobileWindowDTO{
			Label:     label,
			Unknown:   row.UsageUnknown,
			Countdown: row.Countdown,
			Severity:  row.Severity,
		}
		if !row.UsageUnknown {
			percent := row.DisplayPercent
			window.Percent = &percent
		}
		windows = append(windows, window)
	}
	return windows
}

func resolveProviderColor(colorKey string, providerColors map[string]string) string {
	if colorKey != "" {
		if hex, ok := paletteHex[colorKey]; ok {
			return hex
		}
		if mapped := providerColors[colorKey]; mapped != "" {
			if hex, ok := paletteHex[mapped]; ok {
				return hex
			}
			if isHexColor(mapped) {
				return mapped
			}
		}
	}
	return mobileFallbackColor
}

func isHexColor(value string) bool {
	if len(value) != 4 && len(value) != 7 {
		return false
	}
	if value[0] != '#' {
		return false
	}
	for _, r := range value[1:] {
		if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
			return false
		}
	}
	return true
}

func buildMobileWallet(snapshot AppSnapshot, config settings.Config) MobileWalletDTO {
	total := ""
	for _, lane := range snapshot.Lanes {
		if lane.Provider != "wallet" {
			continue
		}
		if lane.Credits != nil && lane.Credits.Show && lane.Credits.BalanceText != "" {
			total = lane.Credits.BalanceText
			break
		}
	}
	if total == "" {
		total = mobileWalletTotal(snapshot, config)
	}
	entries := make([]MobileWalletEntryDTO, 0, len(config.WalletEntries))
	for _, entry := range config.WalletEntries {
		balance := snapshot.WalletBalances[entry.ID]
		text := balance.Text
		if text == "" {
			text = "—"
		}
		label := entry.Label
		if label == "" {
			label = entry.ID
		}
		entries = append(entries, MobileWalletEntryDTO{
			Label:   label,
			Balance: text,
			Muted:   text == "—" || balance.Error != "",
		})
	}
	return MobileWalletDTO{Total: total, Entries: entries}
}

func mobileWalletTotal(snapshot AppSnapshot, config settings.Config) string {
	sums := make(map[string]float64)
	for _, entry := range config.WalletEntries {
		balance, ok := snapshot.WalletBalances[entry.ID]
		if !ok || balance.Error != "" || math.IsNaN(balance.Amount) || math.IsInf(balance.Amount, 0) {
			continue
		}
		currency := balance.Currency
		if currency == "" {
			currency = "USD"
		}
		sums[currency] += balance.Amount
	}
	if len(sums) == 0 {
		return "—"
	}
	currencies := make([]string, 0, len(sums))
	for currency := range sums {
		currencies = append(currencies, currency)
	}
	sort.Strings(currencies)
	parts := make([]string, 0, len(currencies))
	for _, currency := range currencies {
		parts = append(parts, formatMobileAmount(sums[currency], currency))
	}
	return strings.Join(parts, " · ")
}

func formatMobileAmount(amount float64, currency string) string {
	decimals := 2
	if amount > 0 && amount < 0.01 {
		decimals = 4
	}
	if currency == "" || currency == "USD" {
		return fmt.Sprintf("$%.*f", decimals, amount)
	}
	return fmt.Sprintf("%.*f %s", decimals, amount, currency)
}

// ---------------------------------------------------------------------------
// HTTP server

// startMobileWeb binds the embedded mobile web server on 127.0.0.1 and returns
// a closer. A bind or key failure is logged and never blocks the app: the
// returned closer is always safe to call.
func startMobileWeb(service *Service) func() {
	noop := func() {}
	key, err := ensureWebKey()
	if err != nil {
		slog.Warn("mobile web disabled: web key unavailable", "error", err)
		return noop
	}
	port := mobileWebPortNumber()
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		slog.Warn("mobile web disabled: bind failed", "addr", addr, "error", err)
		return noop
	}
	server := &http.Server{
		Handler:           newMobileWebHandler(service, key),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if serveErr := server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			slog.Warn("mobile web server stopped", "error", serveErr)
		}
	}()
	slog.Info("mobile web listening", "addr", addr)
	var once sync.Once
	return func() {
		once.Do(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = server.Shutdown(ctx)
		})
	}
}

type mobileWeb struct {
	service    *Service
	key        string
	assets     fs.FS
	loginDelay time.Duration
	passkeys   *passkeyAuth
}

func newMobileWebHandler(service *Service, key string) http.Handler {
	assets, err := fs.Sub(webuiAssets, "webui")
	if err != nil {
		assets = webuiAssets
	}
	return withMobileWebSecurity(&mobileWeb{
		service:    service,
		key:        strings.TrimSpace(key),
		assets:     assets,
		loginDelay: webLoginFailureDelay,
		passkeys:   newPasskeyAuth(),
	})
}

func withMobileWebSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "no-referrer")
		header.Set("X-Frame-Options", "DENY")
		header.Set("Content-Security-Policy", mobileWebCSP)
		if strings.HasPrefix(r.URL.Path, "/api/") {
			header.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func (m *mobileWeb) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch {
	case path == "/" || path == "/index.html":
		m.serveIndex(w, r)
	case path == "/app.js" || path == "/style.css" || path == "/manifest.webmanifest":
		m.serveStatic(w, r, strings.TrimPrefix(path, "/"))
	case strings.HasPrefix(path, "/icons/"):
		m.serveStatic(w, r, strings.TrimPrefix(path, "/"))
	case path == "/api/health":
		m.serveHealth(w, r)
	case path == "/api/auth/status":
		m.serveAuthStatus(w, r)
	case path == "/api/login":
		m.serveLogin(w, r)
	case path == "/api/webauthn/register/begin":
		m.servePasskeyRegisterBegin(w, r)
	case path == "/api/webauthn/register/finish":
		m.servePasskeyRegisterFinish(w, r)
	case path == "/api/webauthn/login/begin":
		m.servePasskeyLoginBegin(w, r)
	case path == "/api/webauthn/login/finish":
		m.servePasskeyLoginFinish(w, r)
	case path == "/api/snapshot":
		m.serveSnapshot(w, r)
	case path == "/api/refresh":
		m.serveRefresh(w, r)
	default:
		writeMobileJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
	}
}

func (m *mobileWeb) validKey(candidate string) bool {
	if candidate == "" || m.key == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(m.key)) == 1
}

func (m *mobileWeb) authorized(r *http.Request) bool {
	if cookie, err := r.Cookie(webKeyCookieName); err == nil && m.validKey(cookie.Value) {
		return true
	}
	auth := r.Header.Get("Authorization")
	if len(auth) > len("Bearer ") && strings.EqualFold(auth[:len("Bearer ")], "Bearer ") {
		token := strings.TrimSpace(auth[len("Bearer "):])
		if m.validKey(token) || m.passkeys.sessionValid(token) {
			return true
		}
	}
	return false
}

func setWebKeyCookie(w http.ResponseWriter, key string) {
	http.SetCookie(w, &http.Cookie{
		Name:     webKeyCookieName,
		Value:    key,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   webKeyCookieMaxAge,
	})
}

func (m *mobileWeb) serveIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if keys, ok := r.URL.Query()["key"]; ok && len(keys) > 0 && m.validKey(strings.TrimSpace(keys[0])) {
		setWebKeyCookie(w, m.key)
		w.Header().Set("Location", "/")
		w.WriteHeader(http.StatusFound)
		return
	}
	m.serveFile(w, r, "index.html")
}

func (m *mobileWeb) serveStatic(w http.ResponseWriter, r *http.Request, name string) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !fs.ValidPath(name) || strings.Contains(name, "..") {
		writeMobileJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	m.serveFile(w, r, name)
}

func (m *mobileWeb) serveFile(w http.ResponseWriter, r *http.Request, name string) {
	data, err := fs.ReadFile(m.assets, name)
	if err != nil {
		writeMobileJSON(w, http.StatusNotFound, map[string]any{"error": "not found"})
		return
	}
	w.Header().Set("Content-Type", mobileContentType(name))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

func mobileContentType(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".webmanifest":
		return "application/manifest+json; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func (m *mobileWeb) serveHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (m *mobileWeb) serveLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var body struct {
		Key string `json:"key"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		m.rejectLogin(w)
		return
	}
	if !m.validKey(strings.TrimSpace(body.Key)) {
		m.rejectLogin(w)
		return
	}
	setWebKeyCookie(w, m.key)
	writeMobileJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (m *mobileWeb) rejectLogin(w http.ResponseWriter) {
	if m.loginDelay > 0 {
		time.Sleep(m.loginDelay)
	}
	writeMobileJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
}

func (m *mobileWeb) serveSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !m.authorized(r) {
		writeMobileJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	if m.service == nil {
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	writeMobileJSON(w, http.StatusOK, m.service.mobileSnapshot())
}

func (m *mobileWeb) serveRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeMobileJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "method not allowed"})
		return
	}
	if !m.authorized(r) {
		writeMobileJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthorized"})
		return
	}
	if m.service == nil {
		writeMobileJSON(w, http.StatusInternalServerError, map[string]any{"error": "unavailable"})
		return
	}
	snapshot := m.service.Refresh()
	now := time.Now()
	if m.service.now != nil {
		now = m.service.now()
	}
	writeMobileJSON(w, http.StatusOK, m.service.mobileSnapshotFrom(snapshot, now))
}

func writeMobileJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
