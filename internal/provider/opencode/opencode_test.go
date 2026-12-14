package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

const usageFixture = `{"usage":{` +
	`"rolling":{"status":"ok","percent":2,"resetsAt":"2026-12-12T22:00:46.000Z"},` +
	`"weekly":{"status":"ok","percent":20,"resetsAt":"2026-12-14T00:00:00.000Z"},` +
	`"monthly":{"status":"ok","percent":21,"resetsAt":"2027-01-02T14:38:47.000Z"}}}`

func TestNormalizeUsageMapsEveryWindow(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	snapshot, err := NormalizeUsage([]byte(usageFixture), fetchedAt)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Provider != ProviderID || snapshot.Plan != model.PlanUnknown {
		t.Fatalf("snapshot header = %+v", snapshot)
	}
	if !snapshot.FetchedAt.Equal(fetchedAt) {
		t.Fatalf("fetchedAt = %s", snapshot.FetchedAt)
	}
	want := []model.UsageLimit{
		{ID: "five_hour", Label: "5 hour", UsedPercent: 2, RemainingPercent: 98, WindowMinutes: 300, ResetsAt: time.Date(2026, 12, 12, 22, 0, 46, 0, time.UTC)},
		{ID: "seven_day", Label: "7 day", UsedPercent: 20, RemainingPercent: 80, WindowMinutes: 10080, ResetsAt: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)},
		{ID: "monthly", Label: "Monthly", UsedPercent: 21, RemainingPercent: 79, WindowMinutes: 43200, ResetsAt: time.Date(2027, 1, 2, 14, 38, 47, 0, time.UTC)},
	}
	if len(snapshot.Limits) != len(want) {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	for i, expected := range want {
		got := snapshot.Limits[i]
		if got.ID != expected.ID || got.Label != expected.Label ||
			got.UsedPercent != expected.UsedPercent || got.RemainingPercent != expected.RemainingPercent ||
			got.WindowMinutes != expected.WindowMinutes || !got.ResetsAt.Equal(expected.ResetsAt) || got.UsageUnknown {
			t.Errorf("limit %d = %+v, want %+v", i, got, expected)
		}
	}
}

func TestNormalizeUsageEdgeCases(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		body        string
		wantErr     bool
		wantLimits  int
		wantUnknown bool
		wantUsed    float64
		wantReset   time.Time
	}{
		{
			name:       "only the rolling window",
			body:       `{"usage":{"rolling":{"status":"ok","percent":7,"resetsAt":"2026-12-12T22:00:00Z"}}}`,
			wantLimits: 1,
			wantUsed:   7,
			wantReset:  time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC),
		},
		{
			name:        "percent absent",
			body:        `{"usage":{"rolling":{"status":"ok","resetsAt":"2026-12-12T22:00:00Z"}}}`,
			wantLimits:  1,
			wantUnknown: true,
			wantReset:   time.Date(2026, 12, 12, 22, 0, 0, 0, time.UTC),
		},
		{
			name:       "percent above range clamps",
			body:       `{"usage":{"weekly":{"status":"ok","percent":140,"resetsAt":"2026-12-14T00:00:00Z"}}}`,
			wantLimits: 1,
			wantUsed:   100,
			wantReset:  time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "negative percent clamps",
			body:       `{"usage":{"weekly":{"percent":-5,"resetsAt":"2026-12-14T00:00:00Z"}}}`,
			wantLimits: 1,
			wantUsed:   0,
			wantReset:  time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		},
		{
			name:       "unparsable reset time keeps the percentage",
			body:       `{"usage":{"monthly":{"percent":42,"resetsAt":"not-a-time"}}}`,
			wantLimits: 1,
			wantUsed:   42,
		},
		{
			name:    "empty envelope",
			body:    `{"usage":{}}`,
			wantErr: true,
		},
		{
			name:    "no usage key",
			body:    `{}`,
			wantErr: true,
		},
		{
			name:    "invalid JSON",
			body:    `{"usage":`,
			wantErr: true,
		},
		{
			name:    "empty body",
			body:    ``,
			wantErr: true,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot, err := NormalizeUsage([]byte(test.body), fetchedAt)
			if test.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %+v", snapshot)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalize: %v", err)
			}
			if len(snapshot.Limits) != test.wantLimits {
				t.Fatalf("limits = %+v", snapshot.Limits)
			}
			limit := snapshot.Limits[0]
			if limit.UsageUnknown != test.wantUnknown || limit.UsedPercent != test.wantUsed {
				t.Errorf("limit = %+v", limit)
			}
			if !limit.ResetsAt.Equal(test.wantReset) {
				t.Errorf("reset = %s, want %s", limit.ResetsAt, test.wantReset)
			}
		})
	}
}

func TestRefreshSendsRequiredRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.Method != http.MethodGet {
			t.Errorf("method = %s", request.Method)
		}
		if request.URL.Path != "/" {
			t.Errorf("path = %s", request.URL.Path)
		}
		if got := request.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("authorization header = %q", got)
		}
		if got := request.Header.Get("Accept"); got != "application/json" {
			t.Errorf("accept header = %q", got)
		}
		if got := request.Header.Get("User-Agent"); got != userAgent {
			t.Errorf("user-agent header = %q", got)
		}
		_, _ = writer.Write([]byte(usageFixture))
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL)
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d", requests.Load())
	}
	if snapshot.Provider != ProviderID || len(snapshot.Limits) != 3 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	state := provider.state.Current()
	if state.Status != model.StatusConnected || state.Source != sourceLabel {
		t.Fatalf("state = %+v", state)
	}
}

func TestRefreshMirrorFallback(t *testing.T) {
	var mirrorRequests atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer primary.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		mirrorRequests.Add(1)
		_, _ = writer.Write([]byte(usageFixture))
	}))
	defer mirror.Close()

	provider := newTestProvider(t, primary.URL, mirror.URL)
	if _, err := provider.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if mirrorRequests.Load() != 1 {
		t.Fatalf("mirror requests = %d", mirrorRequests.Load())
	}
}

func TestRefreshDoesNotMirrorCredentialFailures(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusUnauthorized)
	}))
	defer primary.Close()
	mirror := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		t.Errorf("mirror must not be asked after an authentication failure")
		_, _ = writer.Write([]byte(usageFixture))
	}))
	defer mirror.Close()

	provider := newTestProvider(t, primary.URL, mirror.URL)
	_, err := provider.Refresh(context.Background())
	requireCode(t, err, model.ErrNotLoggedIn)
}

func TestRefreshErrorMappings(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       model.ErrorCode
	}{
		{name: "unauthorized", statusCode: http.StatusUnauthorized, body: `{"type":"error","error":{"type":"AuthError","message":"Unauthorized"}}`, want: model.ErrNotLoggedIn},
		{name: "forbidden auth error", statusCode: http.StatusForbidden, body: `{"type":"error","error":{"type":"AuthError"}}`, want: model.ErrNotLoggedIn},
		{name: "forbidden edge block", statusCode: http.StatusForbidden, body: `{"title":"Error 1010: Access denied","error_code":1010}`, want: model.ErrUnavailable},
		{name: "rate limited", statusCode: http.StatusTooManyRequests, body: `{}`, want: model.ErrUsageUnavailable},
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{}`, want: model.ErrUnavailable},
		{name: "not found", statusCode: http.StatusNotFound, body: `{}`, want: model.ErrUnavailable},
		{name: "garbage success", statusCode: http.StatusOK, body: `not json`, want: model.ErrInvalidResponse},
		{name: "empty success", statusCode: http.StatusOK, body: ``, want: model.ErrInvalidResponse},
		{name: "unknown windows", statusCode: http.StatusOK, body: `{"usage":{}}`, want: model.ErrInvalidResponse},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.statusCode)
				_, _ = writer.Write([]byte(test.body))
			}))
			defer server.Close()
			provider := newTestProvider(t, server.URL)
			_, err := provider.Refresh(context.Background())
			requireCode(t, err, test.want)
		})
	}
}

func TestRefreshTransportFailures(t *testing.T) {
	provider := newTestProvider(t, "https://127.0.0.1:1/inference/go/v1/usage", "https://127.0.0.1:2/zen/go/v1/usage")
	_, err := provider.Refresh(context.Background())
	requireCode(t, err, model.ErrUnavailable)

	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := closed.URL
	closed.Close()
	timeoutProvider := newTestProvider(t, address)
	_, err = timeoutProvider.Refresh(context.Background())
	requireCode(t, err, model.ErrUnavailable)
}

func TestRefreshTimeout(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	provider := newTestProvider(t, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	_, err := provider.Refresh(ctx)
	requireCode(t, err, model.ErrTimeout)
}

func TestRefreshRejectsEndpointOutsideTheAllowedHost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		t.Errorf("an endpoint outside the audited host must never be requested")
	}))
	defer server.Close()
	provider := New(nil)
	provider.endpoints = []string{server.URL}
	provider.databasePath, provider.authFilePath = credentialsInTempDir(t, "allowed-host-token")
	_, err := provider.Refresh(context.Background())
	requireCode(t, err, model.ErrUnavailable)
}

func TestInspectLifecycleAndClose(t *testing.T) {
	provider := newTestProvider(t, "https://opencode.ai/inference/go/v1/usage")
	if state := provider.Inspect(context.Background()); state.Status != model.StatusConnected || state.Source != sourceLabel {
		t.Fatalf("inspect state = %+v", state)
	}
	if err := provider.Close(); err != nil {
		t.Fatal(err)
	}
	if state := provider.state.Current(); state.Status != model.StatusClosed {
		t.Fatalf("close state = %+v", state)
	}

	missing := New(nil)
	missing.databasePath = filepath.Join(t.TempDir(), "absent.db")
	missing.authFilePath = filepath.Join(t.TempDir(), "absent.json")
	missing.lookupEnv = func(string) string { return "" }
	if state := missing.Inspect(context.Background()); state.Status != model.StatusLoggedOut || state.Error != model.ErrNotLoggedIn {
		t.Fatalf("inspect state = %+v", state)
	}
	if _, err := missing.Refresh(context.Background()); err == nil {
		t.Fatal("refresh without a credential should fail")
	} else {
		requireCode(t, err, model.ErrNotLoggedIn)
	}
}

func TestTokenNeverReachesLogsErrorsOrSnapshot(t *testing.T) {
	const secret = "opencode-secret-must-not-leak"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte(secret))
	}))
	defer server.Close()
	provider := newTestProviderWithToken(t, secret, server.URL)

	var logOutput bytes.Buffer
	previousLogger := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logOutput, nil)))
	t.Cleanup(func() { slog.SetDefault(previousLogger) })

	outcomes := (shared.Coordinator{Providers: map[model.ProviderID]model.Provider{
		ProviderID: provider,
	}}).RefreshAll(context.Background())
	outcome := outcomes[ProviderID]
	if outcome.Err == nil {
		t.Fatal("expected a safe error")
	}
	public := fmt.Sprintf("error=%v logs=%s snapshot=%+v state=%+v", outcome.Err, logOutput.String(), outcome.Snapshot, provider.state.Current())
	if strings.Contains(public, secret) {
		t.Fatalf("token leaked: %s", public)
	}
	if strings.Contains(public, "Bearer") {
		t.Fatalf("authorization header leaked: %s", public)
	}
}

func TestDefaultClientIsBounded(t *testing.T) {
	provider := New(nil)
	client, ok := provider.client.(*http.Client)
	if !ok {
		t.Fatalf("default client = %#v", provider.client)
	}
	if client.Timeout != requestTimeout {
		t.Fatalf("default timeout = %s", client.Timeout)
	}
	if client.CheckRedirect == nil {
		t.Fatal("default client must not follow redirects")
	}
	if !isAllowedEndpoint(usageEndpoint) || !isAllowedEndpoint(mirrorUsageEndpoint) {
		t.Fatal("documented endpoints must pass the allowlist")
	}
	for _, rejected := range []string{
		"http://opencode.ai/inference/go/v1/usage",
		"https://opencode.ai:8443/inference/go/v1/usage",
		"https://evil.example/inference/go/v1/usage",
		"https://opencode.ai.evil.example/inference/go/v1/usage",
		"https://user:pass@opencode.ai/inference/go/v1/usage",
	} {
		if isAllowedEndpoint(rejected) {
			t.Errorf("endpoint %q should be rejected", rejected)
		}
	}
}

// newTestProvider builds a provider whose credentials and endpoint point at
// test fixtures. The allowlist is relaxed because httptest serves plain HTTP.
func newTestProvider(t *testing.T, endpoints ...string) *Provider {
	t.Helper()
	return newTestProviderWithToken(t, "test-token", endpoints...)
}

func newTestProviderWithToken(t *testing.T, token string, endpoints ...string) *Provider {
	t.Helper()
	provider := New(nil)
	provider.endpoints = endpoints
	provider.allowURL = func(string) bool { return true }
	provider.databasePath, provider.authFilePath = credentialsInTempDir(t, token)
	return provider
}

// credentialsInTempDir writes an auth.json holding the token and points the
// provider at a database path that does not exist, so resolution exercises the
// file fallback.
func credentialsInTempDir(t *testing.T, token string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	authPath := filepath.Join(dir, authFileName)
	document, err := json.Marshal(map[string]storedCredential{"opencode": {Access: token}})
	if err != nil {
		t.Fatalf("marshal credential: %v", err)
	}
	if err := writeCredentialFile(authPath, document); err != nil {
		t.Fatalf("write credential: %v", err)
	}
	return filepath.Join(dir, "absent.db"), authPath
}

func requireCode(t *testing.T, err error, want model.ErrorCode) {
	t.Helper()
	var safe model.SafeError
	if !errors.As(err, &safe) || safe.Code != want {
		t.Fatalf("error = %v, want %s", err, want)
	}
}
