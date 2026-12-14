package tokenharbor

import (
	"bytes"
	"context"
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

const allowanceFixture = `{"plan_name":"Agent Pass","models":["claude-sonnet-4.6","grok-4.6"],` +
	`"models_enabled":true,"on_plan":true,"campaign":false,"req_used":123,` +
	`"reset_at":"2026-12-19T12:00:00+00:00","unlocked":true,"used_pct":26,` +
	`"activated":true,"exhausted":false,"rpm_limit":60,"buffer_pct":10,` +
	`"plan_used_pct":42,"base_share_pct":5,"campaign_label":"",` +
	`"period_ends_at":"2026-12-19T12:00:00+00:00","plan_exhausted":false,` +
	`"period_started_at":"2026-12-12T12:00:00+00:00"}`

func TestRefreshSendsRequiredRequest(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.Method != http.MethodGet {
			t.Errorf("method = %s", request.Method)
		}
		if request.URL.Path != "/api/cli/free-tier" {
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
		_, _ = writer.Write([]byte(allowanceFixture))
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL+"/api/cli/free-tier", "test-token")
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if requests.Load() != 1 {
		t.Fatalf("requests = %d", requests.Load())
	}
	if snapshot.Provider != ProviderID || len(snapshot.Limits) != 2 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	state := provider.state.Current()
	if state.Status != model.StatusConnected || state.Source != sourceLabel {
		t.Fatalf("state = %+v", state)
	}
}

func TestRefreshErrorMappings(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       model.ErrorCode
		wantKey    string
	}{
		{name: "unauthorized", statusCode: http.StatusUnauthorized, body: `{"error":"unauthorized"}`, want: model.ErrNotLoggedIn, wantKey: "error.not_logged_in"},
		{name: "forbidden", statusCode: http.StatusForbidden, body: `{"error":"forbidden"}`, want: model.ErrNotLoggedIn, wantKey: "error.not_logged_in"},
		{name: "rate limited", statusCode: http.StatusTooManyRequests, body: `{}`, want: model.ErrUnavailable, wantKey: "error.unavailable"},
		{name: "server error", statusCode: http.StatusInternalServerError, body: `{}`, want: model.ErrUnavailable, wantKey: "error.unavailable"},
		{name: "not found", statusCode: http.StatusNotFound, body: `{}`, want: model.ErrUnavailable, wantKey: "error.unavailable"},
		{name: "garbage success", statusCode: http.StatusOK, body: `not json`, want: model.ErrUnavailable, wantKey: "error.invalid_response"},
		{name: "empty success", statusCode: http.StatusOK, body: ``, want: model.ErrUnavailable, wantKey: "error.invalid_response"},
		{name: "empty object", statusCode: http.StatusOK, body: `{}`, want: model.ErrUnavailable, wantKey: "error.invalid_response"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
				writer.WriteHeader(test.statusCode)
				_, _ = writer.Write([]byte(test.body))
			}))
			defer server.Close()
			provider := newTestProvider(t, server.URL, "test-token")
			_, err := provider.Refresh(context.Background())
			requireCode(t, err, test.want)
			var safe model.SafeError
			if !errors.As(err, &safe) {
				t.Fatalf("error = %v", err)
			}
			if safe.Key != test.wantKey {
				t.Fatalf("key = %q, want %q", safe.Key, test.wantKey)
			}
		})
	}
}

func TestRefreshTimeoutFromContext(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	provider := newTestProvider(t, server.URL, "test-token")
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	_, err := provider.Refresh(ctx)
	requireCode(t, err, model.ErrTimeout)
}

func TestRefreshTimeoutFromClient(t *testing.T) {
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	provider := newTestProvider(t, server.URL, "test-token")
	provider.client = &http.Client{Timeout: 25 * time.Millisecond}
	_, err := provider.Refresh(context.Background())
	requireCode(t, err, model.ErrTimeout)
}

func TestRefreshTransportFailure(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	address := closed.URL
	closed.Close()

	provider := newTestProvider(t, address, "test-token")
	_, err := provider.Refresh(context.Background())
	requireCode(t, err, model.ErrUnavailable)
}

func TestMissingKeyReportsNotLoggedIn(t *testing.T) {
	provider := newTestProvider(t, orthancAllowanceURL, "")
	state := provider.Inspect(context.Background())
	if state.Status != model.StatusUnavailable || state.Error != model.ErrNotLoggedIn ||
		state.ErrorKey != "error.not_logged_in" {
		t.Fatalf("inspect state = %+v", state)
	}
	_, err := provider.Refresh(context.Background())
	requireCode(t, err, model.ErrNotLoggedIn)
}

func TestInspectWithKeyIsConnected(t *testing.T) {
	provider := newTestProvider(t, orthancAllowanceURL, "test-token")
	state := provider.Inspect(context.Background())
	if state.Status != model.StatusConnected || state.Error != model.ErrNone || state.Source != sourceLabel {
		t.Fatalf("inspect state = %+v", state)
	}
}

func TestReconnectRefreshesAndCloseReportsClosed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = writer.Write([]byte(allowanceFixture))
	}))
	defer server.Close()

	provider := newTestProvider(t, server.URL, "test-token")
	if _, err := provider.Reconnect(context.Background()); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if err := provider.Close(); err != nil {
		t.Fatal(err)
	}
	if state := provider.state.Current(); state.Status != model.StatusClosed || state.Source != sourceLabel {
		t.Fatalf("close state = %+v", state)
	}
}

func TestTokenNeverReachesLogsErrorsOrSnapshot(t *testing.T) {
	const secret = "tokenharbor-secret-must-not-leak"
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte(secret))
	}))
	defer server.Close()
	provider := newTestProvider(t, server.URL, secret)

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
	public := fmt.Sprintf("error=%v logs=%s snapshot=%+v state=%+v",
		outcome.Err, logOutput.String(), outcome.Snapshot, provider.state.Current())
	if strings.Contains(public, secret) {
		t.Fatalf("key leaked: %s", public)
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
	if client.Timeout != requestTimeout || requestTimeout != 15*time.Second {
		t.Fatalf("default timeout = %s", client.Timeout)
	}
	if client.CheckRedirect == nil {
		t.Fatal("default client must not follow redirects")
	}
	if provider.endpoint != allowanceEndpoint {
		t.Fatalf("endpoint = %s", provider.endpoint)
	}
	if !strings.HasPrefix(allowanceEndpoint, "https://tokenharbor.ai/") {
		t.Fatalf("endpoint host moved: %s", allowanceEndpoint)
	}
}

func TestDefaultConfigPathsHonourOverrides(t *testing.T) {
	temp := t.TempDir()
	t.Setenv("OPENCODE_CONFIG", filepath.Join(temp, opencodeConfigName))
	t.Setenv("HERMES_HOME", temp)
	if got, want := defaultOpencodeConfigPath(), filepath.Join(temp, opencodeConfigName); got != want {
		t.Fatalf("opencode path = %s, want %s", got, want)
	}
	if got, want := defaultHermesConfigPath(), filepath.Join(temp, hermesConfigName); got != want {
		t.Fatalf("hermes path = %s, want %s", got, want)
	}
}

// orthancAllowanceURL is never contacted by the tests that only exercise the
// credential path, but it keeps them from pointing at a real host by accident.
const orthancAllowanceURL = "https://tokenharbor.invalid/api/cli/free-tier"

// newTestProvider builds a provider whose credentials and endpoint point at
// test fixtures, never at the real config files or the real service.
func newTestProvider(t *testing.T, endpoint, key string) *Provider {
	t.Helper()
	t.Setenv(apiKeyEnvironment, key)
	provider := New(nil)
	provider.endpoint = endpoint
	dir := t.TempDir()
	provider.opencodeConfigPath = filepath.Join(dir, opencodeConfigName)
	provider.hermesConfigPath = filepath.Join(dir, hermesConfigName)
	provider.lookupEnv = func(name string) string {
		if name == apiKeyEnvironment {
			return key
		}
		return ""
	}
	return provider
}

func requireCode(t *testing.T, err error, want model.ErrorCode) {
	t.Helper()
	var safe model.SafeError
	if !errors.As(err, &safe) || safe.Code != want {
		t.Fatalf("error = %v, want %s", err, want)
	}
}
