package wailsapp

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

type fakeWalletBalances struct {
	mu       sync.Mutex
	balances map[string]wallet.BalanceState
}

func (f *fakeWalletBalances) RecordBalance(id string, state wallet.BalanceState) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.balances == nil {
		f.balances = make(map[string]wallet.BalanceState)
	}
	f.balances[id] = state
}

func (f *fakeWalletBalances) Balances() map[string]wallet.BalanceState {
	f.mu.Lock()
	defer f.mu.Unlock()
	output := make(map[string]wallet.BalanceState, len(f.balances))
	for id, state := range f.balances {
		output[id] = state
	}
	return output
}

func (f *fakeWalletBalances) ClearProposal(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if state, ok := f.balances[id]; ok && state.Proposal != nil {
		state.Proposal = nil
		f.balances[id] = state
	}
}

func setupMobileWebTest(t *testing.T) (*Service, *fakeProvider, string, http.Handler) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	key, err := ensureWebKey()
	if err != nil {
		t.Fatalf("ensure web key: %v", err)
	}
	controller, fake, _ := newFakeController(t)
	config := settings.Default()
	config.WalletEntries = []wallet.Entry{
		{Label: "DeepSeek", Endpoint: "https://api.deepseek.com", Preview: "sk-…preview"},
		{Label: "Broken", Endpoint: "https://example.invalid"},
	}
	balances := &fakeWalletBalances{balances: map[string]wallet.BalanceState{
		"deepseek": {Text: "$2.09", Amount: 2.09, Currency: "USD"},
		"broken":   {Error: "unreachable"},
	}}
	service := NewService(ServiceOptions{
		Controller:     controller,
		WalletBalances: balances,
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         config,
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		Version:        "9.9.9",
		Platform:       "darwin",
		UpdateCheck:    func(context.Context) UpdateStatusDTO { return UpdateStatusDTO{} },
	})
	service.Refresh()
	handler := newMobileWebHandler(service, key)
	return service, fake, key, handler
}

func mobileRequest(t *testing.T, handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body != "" {
		reader = strings.NewReader(body)
	} else {
		reader = strings.NewReader("")
	}
	req := httptest.NewRequest(method, target, reader)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestEnsureWebKeyFormatAndPermissions(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if key := readWebKey(); key != "" {
		t.Fatalf("fresh home must start without a key, got %q", key)
	}
	key, err := ensureWebKey()
	if err != nil {
		t.Fatalf("ensureWebKey: %v", err)
	}
	if !regexp.MustCompile(`^[A-Z2-7]{26}$`).MatchString(key) {
		t.Fatalf("key = %q, want 26 uppercase base32 chars", key)
	}
	if got := readWebKey(); got != key {
		t.Fatalf("readWebKey = %q, want %q", got, key)
	}
	again, err := ensureWebKey()
	if err != nil || again != key {
		t.Fatalf("ensureWebKey must be idempotent: %q, %v", again, err)
	}
	path, err := webKeyPath()
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("key file perm = %o, want 600", perm)
	}
}

func TestMobileWebUnauthorized(t *testing.T) {
	_, _, key, handler := setupMobileWebTest(t)

	if rec := mobileRequest(t, handler, http.MethodGet, "/api/snapshot", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("snapshot without auth = %d, want 401", rec.Code)
	}
	if rec := mobileRequest(t, handler, http.MethodPost, "/api/refresh", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh without auth = %d, want 401", rec.Code)
	}
	if rec := mobileRequest(t, handler, http.MethodGet, "/api/snapshot?key="+key, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("snapshot with query key = %d, want 401", rec.Code)
	}
	if rec := mobileRequest(t, handler, http.MethodPost, "/api/refresh?key="+key, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("refresh with query key = %d, want 401", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.Header.Set("Authorization", "Bearer WRONGKEYWRONGKEYWRONGKEY22")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("snapshot with wrong bearer = %d, want 401", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"unauthorized"`) {
		t.Fatalf("401 body = %s", rec.Body.String())
	}

	rec = mobileRequest(t, handler, http.MethodPost, "/api/login", `{"key":"NOPE"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong login = %d, want 401", rec.Code)
	}
	if len(rec.Result().Cookies()) != 0 {
		t.Fatal("wrong login must not set a cookie")
	}
	if !strings.Contains(rec.Body.String(), `"unauthorized"`) {
		t.Fatalf("login 401 body = %s", rec.Body.String())
	}
}

func TestMobileWebLoginCookieAndBearer(t *testing.T) {
	_, _, key, handler := setupMobileWebTest(t)

	rec := mobileRequest(t, handler, http.MethodPost, "/api/login", `{"key":"`+key+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login = %d body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("login body = %s", rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("login cookies = %d, want 1", len(cookies))
	}
	cookie := cookies[0]
	if cookie.Name != webKeyCookieName || cookie.Value != key {
		t.Fatalf("cookie = %s=%s", cookie.Name, cookie.Value)
	}
	if !cookie.HttpOnly || cookie.Path != "/" || cookie.MaxAge != webKeyCookieMaxAge || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie attributes = %+v", cookie)
	}
	rawCookie := rec.Header().Get("Set-Cookie")
	for _, needle := range []string{"qv_web_key=" + key, "Path=/", "HttpOnly", "SameSite=Lax", "Max-Age=31536000"} {
		if !strings.Contains(rawCookie, needle) {
			t.Fatalf("Set-Cookie %q missing %q", rawCookie, needle)
		}
	}

	// Cookie auth reaches the API.
	req := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.AddCookie(&http.Cookie{Name: webKeyCookieName, Value: key})
	snapRec := httptest.NewRecorder()
	handler.ServeHTTP(snapRec, req)
	if snapRec.Code != http.StatusOK {
		t.Fatalf("snapshot with cookie = %d", snapRec.Code)
	}

	// Bearer auth reaches the API.
	req = httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	bearerRec := httptest.NewRecorder()
	handler.ServeHTTP(bearerRec, req)
	if bearerRec.Code != http.StatusOK {
		t.Fatalf("snapshot with bearer = %d", bearerRec.Code)
	}

	// ?key= on the page sets the cookie and redirects to /.
	for _, target := range []string{"/?key=" + key, "/index.html?key=" + key} {
		rec := mobileRequest(t, handler, http.MethodGet, target, "")
		if rec.Code != http.StatusFound {
			t.Fatalf("%s = %d, want 302", target, rec.Code)
		}
		if loc := rec.Header().Get("Location"); loc != "/" {
			t.Fatalf("%s Location = %q", target, loc)
		}
		found := false
		for _, c := range rec.Result().Cookies() {
			if c.Name == webKeyCookieName && c.Value == key {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s did not set the key cookie", target)
		}
	}
}

func TestMobileWebSnapshotSanitized(t *testing.T) {
	_, _, key, handler := setupMobileWebTest(t)
	req := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.AddCookie(&http.Cookie{Name: webKeyCookieName, Value: key})
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("snapshot = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, forbidden := range []string{"endpoint", "preview", "walletEntries", "devMode", `"config"`, `"key"`, "apiKey", "secret", "deepseek.com"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("snapshot leaks %q: %s", forbidden, body)
		}
	}

	var snapshot MobileSnapshotDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snapshot.GeneratedAt == "" {
		t.Fatal("generatedAt missing")
	}
	if _, err := time.Parse(time.RFC3339, snapshot.GeneratedAt); err != nil {
		t.Fatalf("generatedAt = %q: %v", snapshot.GeneratedAt, err)
	}
	if snapshot.UsageMode != string(settings.UsageUsed) && snapshot.UsageMode != string(settings.UsageRemaining) {
		t.Fatalf("usageMode = %q", snapshot.UsageMode)
	}
	if snapshot.Labels.Remaining != "Remaining" || snapshot.Labels.Used != "Usage" ||
		snapshot.Labels.Wallet != "Wallet" || snapshot.Labels.Refresh != "Refresh" || snapshot.Labels.Error == "" {
		t.Fatalf("labels = %+v", snapshot.Labels)
	}

	var claude *MobileProviderDTO
	for i := range snapshot.Providers {
		if snapshot.Providers[i].ID == "claude" {
			claude = &snapshot.Providers[i]
		}
	}
	if claude == nil {
		t.Fatalf("claude provider missing: %+v", snapshot.Providers)
	}
	if claude.Name == "" || claude.Status != "connected" || claude.Plan == "" {
		t.Fatalf("claude card = %+v", claude)
	}
	if !regexp.MustCompile(`^#[0-9a-f]{6}$`).MatchString(claude.Color) {
		t.Fatalf("claude color = %q", claude.Color)
	}
	if len(claude.Windows) != 2 {
		t.Fatalf("claude windows = %d", len(claude.Windows))
	}
	for _, window := range claude.Windows {
		if window.Label == "" || window.Percent == nil || window.Unknown || window.Countdown == "" || window.Severity == "" {
			t.Fatalf("window = %+v", window)
		}
	}

	if snapshot.Wallet.Total != "$2.09" {
		t.Fatalf("wallet total = %q", snapshot.Wallet.Total)
	}
	if len(snapshot.Wallet.Entries) != 2 {
		t.Fatalf("wallet entries = %d", len(snapshot.Wallet.Entries))
	}
	first, second := snapshot.Wallet.Entries[0], snapshot.Wallet.Entries[1]
	if first.Label != "DeepSeek" || first.Balance != "$2.09" || first.Muted {
		t.Fatalf("first entry = %+v", first)
	}
	if second.Label != "Broken" || second.Balance != "—" || !second.Muted {
		t.Fatalf("second entry = %+v", second)
	}
}

func TestMobileWebUnknownWindowHasNullPercent(t *testing.T) {
	snapshot := AppSnapshot{
		Config: settings.Default(),
		Lanes: []LaneDTO{{
			Provider: "grok", Name: "Grok", Status: "connected", Visible: true,
			Rows: []UsageRowDTO{{Label: "Weekly", DisplayLabel: "Weekly", UsageUnknown: true, Countdown: "3d", Severity: "normal"}},
		}},
	}
	mobile := buildMobileSnapshot(snapshot, time.Date(2026, time.December, 15, 10, 0, 0, 0, time.UTC))
	payload, err := json.Marshal(mobile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(payload), `"percent":null`) {
		t.Fatalf("unknown window must serialize percent:null: %s", payload)
	}
	if len(mobile.Providers) != 1 || len(mobile.Providers[0].Windows) != 1 || !mobile.Providers[0].Windows[0].Unknown {
		t.Fatalf("unknown window = %+v", mobile.Providers)
	}
}

func TestMobileWebRefreshCallsProvider(t *testing.T) {
	_, fake, key, handler := setupMobileWebTest(t)
	before := fake.refreshes.Load()
	req := httptest.NewRequest(http.MethodPost, "/api/refresh", nil)
	req.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("refresh = %d body=%s", rec.Code, rec.Body.String())
	}
	if after := fake.refreshes.Load(); after <= before {
		t.Fatalf("refresh did not reach the provider: %d -> %d", before, after)
	}
	var snapshot MobileSnapshotDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &snapshot); err != nil {
		t.Fatalf("decode refresh snapshot: %v", err)
	}
	if len(snapshot.Providers) == 0 {
		t.Fatal("refresh snapshot must carry providers")
	}

	rec = mobileRequest(t, handler, http.MethodGet, "/api/refresh", "")
	if rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusUnauthorized {
		t.Fatalf("GET /api/refresh = %d", rec.Code)
	}
}

func TestMobileWebHealthAndSecurityHeaders(t *testing.T) {
	_, _, key, handler := setupMobileWebTest(t)

	rec := mobileRequest(t, handler, http.MethodGet, "/api/health", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("health = %d", rec.Code)
	}
	if strings.TrimSpace(rec.Body.String()) != `{"ok":true}` {
		t.Fatalf("health body = %q", rec.Body.String())
	}
	if header := rec.Header().Get("Content-Type"); !strings.HasPrefix(header, "application/json") {
		t.Fatalf("health content type = %q", header)
	}

	check := func(name string, recorder *httptest.ResponseRecorder) {
		t.Helper()
		want := map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"Referrer-Policy":         "no-referrer",
			"X-Frame-Options":         "DENY",
			"Content-Security-Policy": mobileWebCSP,
		}
		for header, value := range want {
			if got := recorder.Header().Get(header); got != value {
				t.Errorf("%s: %s = %q, want %q", name, header, got, value)
			}
		}
		if got := recorder.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", name, got)
		}
	}
	check("/api/health", rec)

	index := mobileRequest(t, handler, http.MethodGet, "/", "")
	if index.Code != http.StatusOK {
		t.Fatalf("GET / = %d", index.Code)
	}
	if got := index.Header().Get("Cache-Control"); got != "" && !strings.Contains(got, "no-store") {
		t.Fatalf("GET / Cache-Control = %q", got)
	}
	if got := index.Header().Get("Content-Security-Policy"); got != mobileWebCSP {
		t.Fatalf("GET / CSP = %q", got)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/snapshot", nil)
	req.AddCookie(&http.Cookie{Name: webKeyCookieName, Value: key})
	snap := httptest.NewRecorder()
	handler.ServeHTTP(snap, req)
	if snap.Code != http.StatusOK {
		t.Fatalf("snapshot = %d", snap.Code)
	}
	check("/api/snapshot", snap)
}

func TestMobileWebStaticAssets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	key, err := ensureWebKey()
	if err != nil {
		t.Fatal(err)
	}
	service := newDemoService(t)
	handler := newMobileWebHandler(service, key)

	rec := mobileRequest(t, handler, http.MethodGet, "/", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("GET / content type = %q", ct)
	}
	if !strings.Contains(strings.ToLower(rec.Body.String()), "<html") {
		t.Fatalf("GET / body = %q", rec.Body.String())
	}

	expected := map[string]string{
		"app.js":               "javascript",
		"style.css":            "text/css",
		"manifest.webmanifest": "manifest+json",
	}
	for name, contentType := range expected {
		if _, err := fs.Stat(webuiAssets, "webui/"+name); err != nil {
			continue // the PWA assets are owned by another change
		}
		rec := mobileRequest(t, handler, http.MethodGet, "/"+name, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /%s = %d", name, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, contentType) {
			t.Fatalf("GET /%s content type = %q, want %s", name, ct, contentType)
		}
	}
	if entries, err := fs.ReadDir(webuiAssets, "webui/icons"); err == nil && len(entries) > 0 {
		rec := mobileRequest(t, handler, http.MethodGet, "/icons/"+entries[0].Name(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("GET /icons/%s = %d", entries[0].Name(), rec.Code)
		}
	}

	if rec := mobileRequest(t, handler, http.MethodGet, "/nope.png", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown asset = %d, want 404", rec.Code)
	}
	if rec := mobileRequest(t, handler, http.MethodGet, "/icons/../index.html", ""); rec.Code != http.StatusNotFound && rec.Code != http.StatusMovedPermanently {
		t.Fatalf("traversal = %d", rec.Code)
	}
}

func TestGetWebAccess(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(mobileWebEnvPort, "")
	key, err := ensureWebKey()
	if err != nil {
		t.Fatal(err)
	}
	service := newDemoService(t)
	access := service.GetWebAccess()
	if access.Key != key || access.Key != readWebKey() {
		t.Fatalf("key = %q, want %q", access.Key, key)
	}
	if access.Port != mobileWebPort {
		t.Fatalf("port = %d, want %d", access.Port, mobileWebPort)
	}
	if access.LocalURL != "http://127.0.0.1:4318" {
		t.Fatalf("localURL = %q", access.LocalURL)
	}
	if access.URL != "" && (!strings.HasPrefix(access.URL, "https://") || strings.HasSuffix(access.URL, ".")) {
		t.Fatalf("public URL = %q", access.URL)
	}

	t.Setenv(mobileWebEnvPort, "4319")
	access = service.GetWebAccess()
	if access.Port != 4319 || access.LocalURL != "http://127.0.0.1:4319" {
		t.Fatalf("env port access = %+v", access)
	}
}

func TestTailscaleURLDetection(t *testing.T) {
	if got := tailscaleURLFromStatus([]byte(`{"Self":{"DNSName":"host.tailnet.ts.net."}}`)); got != "https://host.tailnet.ts.net" {
		t.Fatalf("DNS name URL = %q", got)
	}
	if got := tailscaleURLFromStatus([]byte(`{"Self":{"DNSName":""}}`)); got != "" {
		t.Fatalf("empty DNS name = %q", got)
	}
	if got := tailscaleURLFromStatus([]byte(`not json`)); got != "" {
		t.Fatalf("invalid status = %q", got)
	}
	if got := tailscaleURLFromDNSName("bad name"); got != "" {
		t.Fatalf("malformed DNS name = %q", got)
	}
	// A missing tailscale binary must yield "" rather than failing.
	if got := tailscalePublicURLFor([]string{"PATH=" + t.TempDir()}); got != "" {
		t.Fatalf("missing tailscale = %q, want empty", got)
	}
}
