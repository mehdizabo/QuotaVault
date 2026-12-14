package sideren

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
)

const accountFixture = `{
  "customer_id": "cust_1",
  "email": "user@example.com",
  "plan": "go",
  "balance_usd": 0.002748,
  "balance_credits": 1.37,
  "balance": {"currency": "USD", "purchased": 0, "promotional": 0.002748, "total": 0.002748},
  "month": {"requests": 0, "tokens": 0},
  "trial": {"tier": "none", "ends_at": null},
  "limits": {"rpm": 60},
  "default_model": "@sdn/glm-5.3-flash",
  "usage_limits": {
    "monthly": {"used_percent": 100, "resets_at": "2026-12-25T11:08:07.364Z", "state": "reached"},
    "weekly": {"used_percent": 0, "resets_at": "2026-12-16T11:08:03.311Z", "state": "ok", "enforced": true},
    "five_hour": {"used_percent": 0, "resets_at": null, "state": "ok", "enforced": true}
  },
  "free_models": {
    "enabled": true,
    "kind": "paid",
    "models": ["@sdn/deepseek-v4.1-flash-1017"],
    "se_only": [],
    "counts_toward_limits": false,
    "five_hour": {"used_percent": 0, "resets_at": null, "state": "ok", "enforced": true},
    "weekly": {"used_percent": 0, "resets_at": null, "state": "ok", "enforced": true}
  }
}`

func TestNormalizeMePlanWindows(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 13, 1, 0, 0, 0, time.UTC)
	snapshot, err := NormalizeMe([]byte(accountFixture), fetchedAt)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Provider != ProviderID || snapshot.Plan != "GO" {
		t.Fatalf("header = %+v", snapshot)
	}
	if !snapshot.FetchedAt.Equal(fetchedAt) {
		t.Fatalf("fetchedAt = %s", snapshot.FetchedAt)
	}
	if len(snapshot.Limits) != 3 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	fiveHour, weekly, monthly := snapshot.Limits[0], snapshot.Limits[1], snapshot.Limits[2]
	if fiveHour.ID != "5h" || fiveHour.WindowMinutes != 300 || fiveHour.UsedPercent != 0 {
		t.Fatalf("5h limit = %+v", fiveHour)
	}
	if weekly.ID != "weekly" || weekly.WindowMinutes != 10080 || weekly.UsedPercent != 0 {
		t.Fatalf("weekly limit = %+v", weekly)
	}
	if monthly.ID != "monthly" || monthly.WindowMinutes != 43200 || monthly.UsedPercent != 100 || monthly.RemainingPercent != 0 {
		t.Fatalf("monthly limit = %+v", monthly)
	}
	wantReset := time.Date(2026, 12, 25, 11, 8, 7, 364e6, time.UTC)
	if !monthly.ResetsAt.Equal(wantReset) {
		t.Fatalf("monthly reset = %s", monthly.ResetsAt)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 0.002748 || snapshot.Credits.Currency != "USD" || !snapshot.Credits.HasCredits {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
}

func TestNormalizeMeFreeWindowsWithoutPlan(t *testing.T) {
	body := `{"plan":"free","balance_usd":0,
		"usage_limits":{"monthly":{"used_percent":100,"resets_at":"2026-12-25T11:08:07Z","state":"reached"}},
		"free_models":{"enabled":true,"five_hour":{"used_percent":10,"resets_at":null,"state":"ok","enforced":true},
		"weekly":{"used_percent":20,"resets_at":"2026-12-16T11:08:03Z","state":"ok","enforced":true}}}`
	snapshot, err := NormalizeMe([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	// A plan-shaped monthly window on a free account is ignored: the free
	// models are the only allowance the rings may show.
	if len(snapshot.Limits) != 2 || snapshot.Limits[0].ID != "free-5h" || snapshot.Limits[1].ID != "free-weekly" {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if snapshot.Limits[0].WindowMinutes != 300 || snapshot.Limits[1].WindowMinutes != 10080 {
		t.Fatalf("windows = %+v", snapshot.Limits)
	}
	if snapshot.Plan != "FREE" {
		t.Fatalf("plan = %q", snapshot.Plan)
	}
}

func TestNormalizeMeWalletFallback(t *testing.T) {
	body := `{"plan":"go","balance_usd":3.5,"usage_limits":{}}`
	snapshot, err := NormalizeMe([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 3.5 {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
	if len(snapshot.Limits) != 0 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
}

func TestNormalizeMeUnknownWindowIsKept(t *testing.T) {
	body := `{"plan":"go","usage_limits":{"weekly":{"used_percent":null,"resets_at":"2026-12-16T11:08:03Z","state":"ok"}}}`
	snapshot, err := NormalizeMe([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 1 || !snapshot.Limits[0].UsageUnknown {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
}

func TestNormalizeMeRejectsMalformedDocuments(t *testing.T) {
	for _, body := range []string{"", "not json", `{"plan_name":`, `{}`, `null`, `[]`, `"text"`} {
		if snapshot, err := NormalizeMe([]byte(body), time.Now()); err == nil {
			t.Errorf("body %q produced %+v, want an error", body, snapshot)
		}
	}
}

func TestOpencodeConfigKey(t *testing.T) {
	dir := t.TempDir()
	keyFile := filepath.Join(dir, "sideren.key")
	if err := os.WriteFile(keyFile, []byte("sdn_from_file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "opencode.json")
	document := `{"provider":{"sideren":{"options":{"baseURL":"https://api.sideren.io/v1","apiKey":"{file:sideren.key}"}}}}`
	if err := os.WriteFile(config, []byte(document), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := opencodeConfigKey(config, func(string) string { return "" }); got != "sdn_from_file" {
		t.Fatalf("key = %q", got)
	}
	// A missing file or a broken document is skipped, never fatal.
	if got := opencodeConfigKey(filepath.Join(dir, "missing.json"), func(string) string { return "" }); got != "" {
		t.Fatalf("missing config key = %q", got)
	}
	// An env reference cannot resolve without a lookup function, while a file
	// reference still can: only the env one is skipped.
	envConfig := filepath.Join(dir, "opencode-env.json")
	if err := os.WriteFile(envConfig, []byte(`{"provider":{"sideren":{"options":{"apiKey":"{env:SIDEREN_TEST_KEY}"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := opencodeConfigKey(envConfig, nil); got != "" {
		t.Fatalf("unresolvable reference key = %q", got)
	}
	if got := opencodeConfigKey(envConfig, func(name string) string {
		if name == "SIDEREN_TEST_KEY" {
			return "sdn_from_env"
		}
		return ""
	}); got != "sdn_from_env" {
		t.Fatalf("env reference key = %q", got)
	}
}

func TestCredentialPrecedence(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "opencode.json")
	if err := os.WriteFile(config, []byte(`{"provider":{"sideren":{"options":{"apiKey":"sdn_config_key"}}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := New(nil)
	provider.opencodeConfigPath = config
	provider.lookupEnv = func(name string) string {
		if name == apiKeyEnvironment {
			return "sdn_env_key"
		}
		return ""
	}
	if credential, err := provider.credential(); err != nil || credential.key != "sdn_env_key" {
		t.Fatalf("env credential = %+v, %v", credential, err)
	}
	provider.lookupEnv = func(string) string { return "" }
	if credential, err := provider.credential(); err != nil || credential.key != "sdn_config_key" {
		t.Fatalf("config credential = %+v, %v", credential, err)
	}
	provider.opencodeConfigPath = filepath.Join(dir, "missing.json")
	if _, err := provider.credential(); err == nil {
		t.Fatal("missing key did not fail")
	}
}

func TestFetchRejectsUnauthorized(t *testing.T) {
	provider := New(fakeClient{status: 401})
	provider.endpoint = "https://api.sideren.io/v1/me"
	provider.opencodeConfigPath = "/nonexistent"
	provider.lookupEnv = func(name string) string {
		if name == apiKeyEnvironment {
			return "sdn_test_key"
		}
		return ""
	}
	_, err := provider.Refresh(context.Background())
	var safe model.SafeError
	if !errors.As(err, &safe) || safe.Code != model.ErrNotLoggedIn {
		t.Fatalf("error = %v", err)
	}
}

type fakeClient struct {
	status int
	body   string
}

func TestLiveSiderenAccount(t *testing.T) {
	if os.Getenv("QUOTAVAULT_LIVE_SIDEREN") != "1" {
		t.Skip("set QUOTAVAULT_LIVE_SIDEREN=1 to read the live account document")
	}
	provider := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snapshot, err := provider.Refresh(ctx)
	if err != nil {
		t.Fatalf("live refresh: %v", err)
	}
	t.Logf("plan=%s limits=%d", snapshot.Plan, len(snapshot.Limits))
	for _, limit := range snapshot.Limits {
		t.Logf("id=%s window=%dm used=%.0f%% reset=%s", limit.ID, limit.WindowMinutes, limit.UsedPercent, limit.ResetsAt)
	}
	if snapshot.Credits != nil {
		t.Logf("wallet $%.4f", snapshot.Credits.Balance)
	}
}

func (c fakeClient) Do(request *http.Request) (*http.Response, error) {
	body := c.body
	if body == "" {
		body = accountFixture
	}
	return &http.Response{
		StatusCode: c.status,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     make(http.Header),
		Request:    request,
	}, nil
}
