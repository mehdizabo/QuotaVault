package opendesign

import (
	"context"
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/webview"
)

const snapshotFixture = `{
  "schemaVersion": 1,
  "billingScopeVersion": 2,
  "billingMode": "shared",
  "plan": {"tier": "pro", "interval": "monthly", "status": "active"},
  "wallet": {"balanceUsd": 12.50, "expiresAt": "2027-01-01T00:00:00Z", "updatedAt": "2026-12-13T00:00:00Z"},
  "walletBreakdown": [{"kind": "plan_grant", "amountUsd": 10.0, "expiresAt": "2027-01-01T00:00:00Z"}],
  "designPlanWindows": [
    {"kind": "5h", "windowStart": "2026-12-13T00:00:00Z", "resetsAt": "2026-12-13T05:00:00Z", "limitCredits": 1000, "remainingCredits": 650},
    {"kind": "7d", "windowStart": "2026-12-09T00:00:00Z", "resetsAt": "2026-12-16T00:00:00Z", "limitCredits": 5000, "remainingCredits": 4200}
  ]
}`

const workspacesFixture = `{
  "activeWorkspaceId": "ws_2",
  "items": [
    {"workspaceId": "ws_1", "lifecycleState": "active"},
    {"workspaceId": "ws_2", "lifecycleState": "active"},
    {"workspaceId": "ws_old", "lifecycleState": "deleted"}
  ]
}`

// TestNormalizeSnapshotPaidPlan reads the documented schema end to end: two
// windows, the wallet balance and the plan tier.
func TestNormalizeSnapshotPaidPlan(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)
	snapshot, err := NormalizeSnapshot([]byte(snapshotFixture), fetchedAt)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Provider != ProviderID || snapshot.Plan != "PRO" {
		t.Fatalf("header = %+v", snapshot)
	}
	if !snapshot.FetchedAt.Equal(fetchedAt) {
		t.Fatalf("fetchedAt = %s", snapshot.FetchedAt)
	}
	if len(snapshot.Limits) != 2 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	fiveHour, sevenDay := snapshot.Limits[0], snapshot.Limits[1]
	if fiveHour.ID != "five_hour" || fiveHour.Label != "5 hour" || fiveHour.WindowMinutes != 300 {
		t.Fatalf("5h limit = %+v", fiveHour)
	}
	if fiveHour.RemainingPercent != 65 || fiveHour.UsedPercent != 35 {
		t.Fatalf("5h percentages = %+v", fiveHour)
	}
	if !fiveHour.ResetsAt.Equal(time.Date(2026, 12, 13, 5, 0, 0, 0, time.UTC)) {
		t.Fatalf("5h reset = %s", fiveHour.ResetsAt)
	}
	if sevenDay.ID != "seven_day" || sevenDay.Label != "7 day" || sevenDay.WindowMinutes != 10080 {
		t.Fatalf("7d limit = %+v", sevenDay)
	}
	if sevenDay.RemainingPercent != 84 || sevenDay.UsedPercent != 16 {
		t.Fatalf("7d percentages = %+v", sevenDay)
	}
	if !sevenDay.ResetsAt.Equal(time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("7d reset = %s", sevenDay.ResetsAt)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 12.5 ||
		snapshot.Credits.Currency != "USD" || !snapshot.Credits.HasCredits {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
}

// TestNormalizeSnapshotTierSpelling covers the tiers the console has spelled
// in the wild, including the states without a plan.
func TestNormalizeSnapshotTierSpelling(t *testing.T) {
	cases := map[string]model.Plan{
		"pro":          "PRO",
		" Pro ":        "PRO",
		"ultra_200":    "ULTRA 200",
		"team_pro":     "TEAM PRO",
		"free":         "FREE",
		"none":         "FREE",
		"":             "FREE",
		"enterprise_x": "ENTERPRISE X",
	}
	for raw, want := range cases {
		if got := normalizePlanTier(raw); got != want {
			t.Errorf("normalizePlanTier(%q) = %q, want %q", raw, got, want)
		}
	}
}

// TestNormalizeSnapshotWalletBreakdownFallback sums the grants when the server
// reports no total, and debits a debt entry rather than crediting it.
func TestNormalizeSnapshotWalletBreakdownFallback(t *testing.T) {
	body := `{
	  "plan": {"tier": "free"},
	  "wallet": {"balanceUsd": null},
	  "walletBreakdown": [
	    {"kind": "plan_grant", "amountUsd": 10.0},
	    {"kind": "promo", "amountUsd": 2.5},
	    {"kind": "debt", "amountUsd": 1.25}
	  ]
	}`
	snapshot, err := NormalizeSnapshot([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Plan != "FREE" {
		t.Fatalf("plan = %q", snapshot.Plan)
	}
	if len(snapshot.Limits) != 0 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 11.25 {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
}

// TestNormalizeSnapshotZeroBalanceIsReal keeps a reported zero: it is a
// balance, not an absent one.
func TestNormalizeSnapshotZeroBalanceIsReal(t *testing.T) {
	body := `{"plan":{"tier":"pro"},"wallet":{"balanceUsd":0}}`
	snapshot, err := NormalizeSnapshot([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 0 || !snapshot.Credits.HasCredits {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
}

// TestNormalizeSnapshotMalformed rejects an unparsable document and one that
// parses but is not a billing snapshot at all.
func TestNormalizeSnapshotMalformed(t *testing.T) {
	for name, body := range map[string]string{
		"not json": `{"plan":`,
		"empty":    `{}`,
		"error":    `{"error":"unauthenticated"}`,
	} {
		if _, err := NormalizeSnapshot([]byte(body), time.Now()); !errors.Is(err, errSnapshotMalformed) {
			t.Errorf("%s: err = %v, want malformed", name, err)
		}
	}
}

// TestNormalizeSnapshotNothingToShow keeps an empty workspace from looking
// like a broken response: a billing document with no windows and no wallet is
// shown as its plan with nothing used.
func TestNormalizeSnapshotNothingToShow(t *testing.T) {
	cases := map[string]struct {
		body string
		plan model.Plan
	}{
		"plan only":         {`{"plan":{"tier":"pro"}}`, "PRO"},
		"zero limit window": {`{"plan":{"tier":"pro"},"designPlanWindows":[{"kind":"5h","limitCredits":0}]}`, "PRO"},
		"fresh free":        {`{"schemaVersion":1,"plan":{"tier":""},"wallet":{"balanceUsd":null},"designPlanWindows":[],"walletBreakdown":[]}`, "FREE"},
	}
	for name, tc := range cases {
		snapshot, err := NormalizeSnapshot([]byte(tc.body), time.Now())
		if err != nil {
			t.Errorf("%s: err = %v", name, err)
			continue
		}
		if snapshot.Plan != tc.plan || len(snapshot.Limits) != 0 || snapshot.Credits != nil {
			t.Errorf("%s: snapshot = %+v", name, snapshot)
		}
	}
}

// TestNormalizeSnapshotStringAmounts reads the console's real spelling:
// credits and money arrive as decimal strings, not JSON numbers.
func TestNormalizeSnapshotStringAmounts(t *testing.T) {
	body := `{
	  "schemaVersion": 1,
	  "plan": {"tier": "pro"},
	  "wallet": {"balanceUsd": "12.50", "expiresAt": null, "updatedAt": "2026-12-13T00:00:00Z"},
	  "walletBreakdown": [{"kind": "plan_grant", "amountUsd": "10.00"}],
	  "designPlanWindows": [
	    {"kind": "5h", "limitCredits": "1000", "remainingCredits": "250", "resetsAt": "2026-12-13T05:00:00Z"},
	    {"kind": "7d", "limitCredits": "5000", "remainingCredits": "4000", "resetsAt": "2026-12-16T00:00:00Z"}
	  ]
	}`
	snapshot, err := NormalizeSnapshot([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 12.5 {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
	if len(snapshot.Limits) != 2 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if got := snapshot.Limits[0].UsedPercent; math.Abs(got-75) > 0.001 {
		t.Fatalf("5h used = %v, want 75", got)
	}
	if got := snapshot.Limits[1].UsedPercent; math.Abs(got-20) > 0.001 {
		t.Fatalf("7d used = %v, want 20", got)
	}
}

// TestNormalizeSnapshotClampsPercent keeps a server figure above the limit
// from drawing a negative ring.
func TestNormalizeSnapshotClampsPercent(t *testing.T) {
	body := `{"designPlanWindows":[{"kind":"5h","limitCredits":1000,"remainingCredits":1500}]}`
	snapshot, err := NormalizeSnapshot([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 1 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	limit := snapshot.Limits[0]
	if limit.RemainingPercent != 100 || limit.UsedPercent != 0 {
		t.Fatalf("percentages = %+v", limit)
	}
}

// TestNormalizeSnapshotSkipsUnknownWindows ignores a window that is not an
// allowance and a kind this provider has no ring for.
func TestNormalizeSnapshotSkipsUnknownWindows(t *testing.T) {
	body := `{
	  "plan": {"tier": "pro"},
	  "wallet": {"balanceUsd": 1},
	  "designPlanWindows": [
	    {"kind": "30d", "limitCredits": 100, "remainingCredits": 50},
	    {"kind": "5h", "limitCredits": 0, "remainingCredits": 0},
	    {"kind": "7d", "limitCredits": 100, "remainingCredits": 0}
	  ]
	}`
	snapshot, err := NormalizeSnapshot([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 1 || snapshot.Limits[0].ID != "seven_day" {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if snapshot.Limits[0].UsedPercent != 100 || snapshot.Limits[0].RemainingPercent != 0 {
		t.Fatalf("percentages = %+v", snapshot.Limits[0])
	}
	if !snapshot.Limits[0].ResetsAt.IsZero() {
		t.Fatalf("reset = %s", snapshot.Limits[0].ResetsAt)
	}
}

// TestNormalizeSnapshotFractionalReset reads the nanosecond timestamps the
// console sends on some responses.
func TestNormalizeSnapshotFractionalReset(t *testing.T) {
	body := `{"designPlanWindows":[{"kind":"5h","limitCredits":100,"remainingCredits":50,"resetsAt":"2026-12-13T11:08:07.364Z"}]}`
	snapshot, err := NormalizeSnapshot([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	want := time.Date(2026, 12, 13, 11, 8, 7, 364e6, time.UTC)
	if !snapshot.Limits[0].ResetsAt.Equal(want) {
		t.Fatalf("reset = %s", snapshot.Limits[0].ResetsAt)
	}
}

// TestWorkspaceID covers the listing shapes the console has returned.
func TestWorkspaceID(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{
			name: "active selection wins",
			body: workspacesFixture,
			want: "ws_2",
		},
		{
			name: "items only",
			body: `{"items":[{"workspaceId":"ws_1"},{"workspaceId":"ws_9"}]}`,
			want: "ws_1",
		},
		{
			name: "workspaces array",
			body: `{"workspaces":[{"id":"ws_b"},{"id":"ws_c"}]}`,
			want: "ws_b",
		},
		{
			name: "deleted skipped",
			body: `{"items":[{"workspaceId":"ws_gone","lifecycleState":"deleted"},{"workspaceId":"ws_live","lifecycleState":"active"}]}`,
			want: "ws_live",
		},
		{
			name: "archived skipped",
			body: `{"activeWorkspaceId":"ws_archived","items":[{"workspaceId":"ws_archived","lifecycleState":"archived"},{"workspaceId":"ws_live","lifecycleState":"active"}]}`,
			want: "ws_live",
		},
		{
			name: "active only without items",
			body: `{"activeWorkspaceId":"ws_solo"}`,
			want: "ws_solo",
		},
		{
			name: "only a retired entry",
			body: `{"items":[{"workspaceId":"ws_retired","lifecycleState":"deleted"}]}`,
			want: "ws_retired",
		},
		{
			name: "id spelling",
			body: `{"items":[{"id":"ws_id","lifecycleState":"active"}]}`,
			want: "ws_id",
		},
		{
			name: "empty listing",
			body: `{"items":[]}`,
			want: "",
		},
		{
			name: "not json",
			body: `<html>login</html>`,
			want: "",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if got := workspaceID([]byte(test.body)); got != test.want {
				t.Fatalf("workspaceID() = %q, want %q", got, test.want)
			}
		})
	}
}

// fakeSession replays a handler for each request the chain describes, so the
// provider can be exercised without a browser. It ends the chain on the first
// non-2xx answer, matching the real session.
type fakeSession struct {
	opts     webview.FetchOptions
	requests []webview.FetchRequest
	handler  func(index int, previous string) (webview.FetchResult, bool)
	err      error
	closed   bool
	opened   int
}

func (f *fakeSession) FetchRequests(ctx context.Context, opts webview.FetchOptions, next func(index int, previous string) (webview.FetchRequest, bool)) ([]webview.FetchResult, error) {
	f.opts = opts
	if f.err != nil {
		return nil, f.err
	}
	var results []webview.FetchResult
	for index := 0; index < 8; index++ {
		previous := ""
		if index > 0 {
			previous = results[index-1].Body
		}
		request, more := next(index, previous)
		if !more {
			break
		}
		f.requests = append(f.requests, request)
		result, ok := f.handler(index, previous)
		if !ok {
			break
		}
		results = append(results, result)
		if result.Status != 0 && (result.Status < 200 || result.Status >= 300) {
			break
		}
	}
	return results, nil
}

func (f *fakeSession) Close() error {
	f.closed = true
	return nil
}

type testProvider struct {
	*Provider
	session *fakeSession
}

// newTestProvider builds a provider whose profile folder exists and whose
// browser runtime is present, with a fixed clock and one fake session.
func newTestProvider(t *testing.T, handler func(index int, previous string) (webview.FetchResult, bool)) *testProvider {
	t.Helper()
	dir := t.TempDir()
	session := &fakeSession{handler: handler}
	provider := New(dir)
	provider.newSession = func(string) webSession { return session }
	provider.detectRuntime = func() webview.Availability {
		return webview.Availability{Present: true, Version: "test"}
	}
	provider.now = func() time.Time { return time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC) }
	return &testProvider{Provider: provider, session: session}
}

// happyHandler answers the listing and then the snapshot.
func happyHandler(t *testing.T) func(index int, previous string) (webview.FetchResult, bool) {
	t.Helper()
	return func(index int, previous string) (webview.FetchResult, bool) {
		switch index {
		case 0:
			return webview.FetchResult{Body: workspacesFixture, Status: http.StatusOK}, true
		case 1:
			if previous != workspacesFixture {
				t.Errorf("second request saw %q", previous)
			}
			return webview.FetchResult{Body: snapshotFixture, Status: http.StatusOK}, true
		}
		return webview.FetchResult{}, false
	}
}

// TestRefreshHappyPath checks the request chain itself: the hidden window must
// load the web app origin (the API's CORS policy admits no other) and the
// snapshot request must carry the workspace scope header.
func TestRefreshHappyPath(t *testing.T) {
	provider := newTestProvider(t, happyHandler(t))
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if provider.session.opts.StartURL != "https://open-design.ai/cloud/" {
		t.Fatalf("startURL = %q", provider.session.opts.StartURL)
	}
	if len(provider.session.requests) != 2 {
		t.Fatalf("requests = %+v", provider.session.requests)
	}
	if got := provider.session.requests[0].URL; got != "https://amr-api.open-design.ai/api/v1/workspaces" {
		t.Fatalf("workspaces url = %q", got)
	}
	if got := provider.session.requests[1].URL; got != "https://amr-api.open-design.ai/api/v1/workspaces/ws_2/billing/snapshot" {
		t.Fatalf("snapshot url = %q", got)
	}
	if got := provider.session.requests[1].Headers["x-vela-workspace-id"]; got != "ws_2" {
		t.Fatalf("workspace header = %q", got)
	}
	if !provider.session.closed {
		t.Fatal("session was not closed")
	}
	if snapshot.Provider != ProviderID || snapshot.Plan != "PRO" || len(snapshot.Limits) != 2 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 12.5 {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
	if !snapshot.FetchedAt.Equal(time.Date(2026, 12, 13, 9, 30, 0, 0, time.UTC)) {
		t.Fatalf("fetchedAt = %s", snapshot.FetchedAt)
	}
	state := provider.state.Current()
	if state.Status != model.StatusConnected || state.Error != model.ErrNone || state.Source != model.SourceWebSignIn {
		t.Fatalf("state = %+v", state)
	}
}

// TestRefreshStatusMapping covers the answers that end the chain, including
// the distinction between a signed-out session and a Cloudflare interstitial.
func TestRefreshStatusMapping(t *testing.T) {
	cases := []struct {
		name       string
		response   webview.FetchResult
		wantCode   model.ErrorCode
		wantKey    string
		wantStatus model.ConnectionStatus
	}{
		{
			name:       "unauthorized",
			response:   webview.FetchResult{Status: http.StatusUnauthorized, Body: `{"error":"unauthorized"}`},
			wantCode:   model.ErrNotLoggedIn,
			wantKey:    "error.not_logged_in",
			wantStatus: model.StatusLoggedOut,
		},
		{
			name:       "gone",
			response:   webview.FetchResult{Status: http.StatusGone, Body: `{}`},
			wantCode:   model.ErrNotLoggedIn,
			wantKey:    "error.not_logged_in",
			wantStatus: model.StatusLoggedOut,
		},
		{
			name:       "forbidden",
			response:   webview.FetchResult{Status: http.StatusForbidden, Body: `{"error":"forbidden"}`},
			wantCode:   model.ErrNotLoggedIn,
			wantKey:    "error.not_logged_in",
			wantStatus: model.StatusLoggedOut,
		},
		{
			name:       "challenge header",
			response:   webview.FetchResult{Status: http.StatusForbidden, CF: "challenge", Body: `<html></html>`},
			wantCode:   model.ErrUnavailable,
			wantKey:    "error.unavailable",
			wantStatus: model.StatusError,
		},
		{
			name:       "challenge page",
			response:   webview.FetchResult{Status: http.StatusForbidden, Body: `<title>Just a moment...</title>`},
			wantCode:   model.ErrUnavailable,
			wantKey:    "error.unavailable",
			wantStatus: model.StatusError,
		},
		{
			name:       "server error",
			response:   webview.FetchResult{Status: http.StatusInternalServerError, Body: `{"error":"boom"}`},
			wantCode:   model.ErrUnavailable,
			wantKey:    "error.unavailable",
			wantStatus: model.StatusError,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			response := test.response
			provider := newTestProvider(t, func(index int, previous string) (webview.FetchResult, bool) {
				if index == 0 {
					return response, true
				}
				return webview.FetchResult{}, false
			})
			_, err := provider.Refresh(context.Background())
			var safe model.SafeError
			if !errors.As(err, &safe) {
				t.Fatalf("err = %v, want safe error", err)
			}
			if safe.Code != test.wantCode || safe.Key != test.wantKey {
				t.Fatalf("safe = %+v", safe)
			}
			state := provider.state.Current()
			if state.Status != test.wantStatus || state.Error != test.wantCode || state.ErrorKey != test.wantKey {
				t.Fatalf("state = %+v", state)
			}
		})
	}
}

// TestRefreshSnapshotFailureAlsoClassified makes sure the second round trip's
// status is judged the same way as the first.
func TestRefreshSnapshotFailureAlsoClassified(t *testing.T) {
	provider := newTestProvider(t, func(index int, previous string) (webview.FetchResult, bool) {
		if index == 0 {
			return webview.FetchResult{Body: workspacesFixture, Status: http.StatusOK}, true
		}
		return webview.FetchResult{Status: http.StatusUnauthorized, Body: `{"error":"unauthorized"}`}, true
	})
	_, err := provider.Refresh(context.Background())
	var safe model.SafeError
	if !errors.As(err, &safe) || safe.Code != model.ErrNotLoggedIn {
		t.Fatalf("err = %v", err)
	}
	if provider.state.Current().Status != model.StatusLoggedOut {
		t.Fatalf("state = %+v", provider.state.Current())
	}
}

// TestRefreshWorkspaceListingUnreadable reports a login page served in place
// of the listing as a signed-out session, not as a bad response.
func TestRefreshWorkspaceListingUnreadable(t *testing.T) {
	for name, body := range map[string]string{
		"html":     `<html><body>Sign in</body></html>`,
		"no items": `{"items":[]}`,
	} {
		t.Run(name, func(t *testing.T) {
			listed := body
			provider := newTestProvider(t, func(index int, previous string) (webview.FetchResult, bool) {
				if index == 0 {
					return webview.FetchResult{Body: listed, Status: http.StatusOK}, true
				}
				return webview.FetchResult{}, false
			})
			_, err := provider.Refresh(context.Background())
			var safe model.SafeError
			if !errors.As(err, &safe) || safe.Code != model.ErrNotLoggedIn || safe.Key != "error.not_logged_in" {
				t.Fatalf("err = %v", err)
			}
			if len(provider.session.requests) != 1 {
				t.Fatalf("requests = %+v", provider.session.requests)
			}
		})
	}
}

// TestRefreshEmptyAccount shows a signed-in workspace with no windows and no
// wallet as a connected plan instead of a bad response.
func TestRefreshEmptyAccount(t *testing.T) {
	provider := newTestProvider(t, func(index int, previous string) (webview.FetchResult, bool) {
		if index == 0 {
			return webview.FetchResult{Body: workspacesFixture, Status: http.StatusOK}, true
		}
		return webview.FetchResult{Body: `{"schemaVersion":1,"plan":{"tier":""},"wallet":{"balanceUsd":null},"designPlanWindows":[],"walletBreakdown":[]}`, Status: http.StatusOK}, true
	})
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if snapshot.Plan != "FREE" || len(snapshot.Limits) != 0 {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if provider.state.Current().Status != model.StatusConnected {
		t.Fatalf("state = %+v", provider.state.Current())
	}
}

// TestRefreshSnapshotUnreadable keeps a mangled snapshot distinct from a
// signed-out session: the listing succeeded, only the document did not.
func TestRefreshSnapshotUnreadable(t *testing.T) {
	for name, body := range map[string]string{
		"not json": `<html>error</html>`,
	} {
		t.Run(name, func(t *testing.T) {
			snapshot := body
			provider := newTestProvider(t, func(index int, previous string) (webview.FetchResult, bool) {
				if index == 0 {
					return webview.FetchResult{Body: workspacesFixture, Status: http.StatusOK}, true
				}
				return webview.FetchResult{Body: snapshot, Status: http.StatusOK}, true
			})
			_, err := provider.Refresh(context.Background())
			var safe model.SafeError
			if !errors.As(err, &safe) || safe.Code != model.ErrInvalidResponse || safe.Key != "error.invalid_response" {
				t.Fatalf("err = %v", err)
			}
			if provider.state.Current().Status != model.StatusError {
				t.Fatalf("state = %+v", provider.state.Current())
			}
		})
	}
}

// TestRefreshTransportFailure maps a browser that never answered onto the
// timeout and unavailable codes.
func TestRefreshTransportFailure(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want model.ErrorCode
	}{
		{"deadline", context.DeadlineExceeded, model.ErrTimeout},
		{"cancelled", context.Canceled, model.ErrTimeout},
		{"broken", errors.New("the request did not complete"), model.ErrUnavailable},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			provider := newTestProvider(t, func(int, string) (webview.FetchResult, bool) {
				return webview.FetchResult{}, false
			})
			provider.session.err = test.err
			_, err := provider.Refresh(context.Background())
			var safe model.SafeError
			if !errors.As(err, &safe) || safe.Code != test.want {
				t.Fatalf("err = %v, want %q", err, test.want)
			}
			if provider.session.closed != true {
				t.Fatal("session was not closed")
			}
		})
	}
}

// TestRefreshUnavailableDoesNotOpenBrowser keeps a missing profile from
// starting a headless window on every scheduled refresh.
func TestRefreshUnavailableDoesNotOpenBrowser(t *testing.T) {
	for name, dir := range map[string]string{
		"no folder":      "",
		"missing folder": filepath.Join(t.TempDir(), "absent"),
	} {
		t.Run(name, func(t *testing.T) {
			provider := newTestProvider(t, func(int, string) (webview.FetchResult, bool) {
				t.Fatal("no request may be attempted")
				return webview.FetchResult{}, false
			})
			provider.userDataDir = dir
			_, err := provider.Refresh(context.Background())
			var safe model.SafeError
			if !errors.As(err, &safe) || safe.Code != model.ErrNotLoggedIn {
				t.Fatalf("err = %v", err)
			}
			if provider.session.opts.StartURL != "" {
				t.Fatalf("browser was opened: %+v", provider.session.opts)
			}
			if provider.state.Current().Status != model.StatusLoggedOut {
				t.Fatalf("state = %+v", provider.state.Current())
			}
		})
	}
}

// TestAvailable covers the three conditions the web path needs.
func TestAvailable(t *testing.T) {
	t.Run("profile present", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		if !provider.Available() {
			t.Fatal("expected available")
		}
	})
	t.Run("no runtime", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		provider.detectRuntime = func() webview.Availability { return webview.Availability{} }
		if provider.Available() {
			t.Fatal("expected unavailable")
		}
	})
	t.Run("no folder", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		provider.userDataDir = ""
		if provider.Available() {
			t.Fatal("expected unavailable")
		}
	})
	t.Run("folder is a file", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		file := filepath.Join(t.TempDir(), "profile")
		if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
			t.Fatalf("write: %v", err)
		}
		provider.userDataDir = file
		if provider.Available() {
			t.Fatal("expected unavailable")
		}
	})
	t.Run("nil provider", func(t *testing.T) {
		var provider *Provider
		if provider.Available() {
			t.Fatal("expected unavailable")
		}
	})
}

// TestInspect reports signed out without a profile, connected with one, and
// keeps a previous failure visible instead of overwriting it.
func TestInspect(t *testing.T) {
	t.Run("unavailable", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		provider.userDataDir = ""
		state := provider.Inspect(context.Background())
		if state.Status != model.StatusLoggedOut || state.Error != model.ErrNotLoggedIn ||
			state.ErrorKey != "error.not_logged_in" || state.Source != model.SourceWebSignIn {
			t.Fatalf("state = %+v", state)
		}
	})
	t.Run("available", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		state := provider.Inspect(context.Background())
		if state.Status != model.StatusConnected || state.Error != model.ErrNone ||
			state.Source != model.SourceWebSignIn {
			t.Fatalf("state = %+v", state)
		}
	})
	t.Run("keeps signed out", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		provider.state.Set(model.ConnectionState{
			Status:   model.StatusLoggedOut,
			Error:    model.ErrNotLoggedIn,
			ErrorKey: "error.not_logged_in",
			Source:   model.SourceWebSignIn,
		})
		state := provider.Inspect(context.Background())
		if state.Status != model.StatusLoggedOut || state.Error != model.ErrNotLoggedIn {
			t.Fatalf("state = %+v", state)
		}
	})
	t.Run("keeps error", func(t *testing.T) {
		provider := newTestProvider(t, nil)
		provider.state.Set(model.ConnectionState{
			Status:   model.StatusError,
			Error:    model.ErrUnavailable,
			ErrorKey: "error.unavailable",
			Source:   model.SourceWebSignIn,
		})
		state := provider.Inspect(context.Background())
		if state.Status != model.StatusError || state.Error != model.ErrUnavailable {
			t.Fatalf("state = %+v", state)
		}
	})
}

// TestSignInRequiresRuntime refuses a sign-in the browser cannot host, so the
// UI can offer the local method instead of a window that never appears.
func TestSignInRequiresRuntime(t *testing.T) {
	provider := newTestProvider(t, nil)
	provider.userDataDir = ""
	if err := provider.SignIn(context.Background()); !errors.Is(err, errSignInUnavailable) {
		t.Fatalf("err = %v", err)
	}
	provider = newTestProvider(t, nil)
	provider.detectRuntime = func() webview.Availability { return webview.Availability{} }
	if err := provider.SignIn(context.Background()); !errors.Is(err, errSignInUnavailable) {
		t.Fatalf("err = %v", err)
	}
}

// TestCloseMarksClosed covers the state the shutdown path leaves behind.
func TestCloseMarksClosed(t *testing.T) {
	provider := newTestProvider(t, nil)
	if err := provider.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	state := provider.state.Current()
	if state.Status != model.StatusClosed || state.Source != model.SourceWebSignIn {
		t.Fatalf("state = %+v", state)
	}
}

// TestReconnectDelegates keeps the reconnect button on the same read path as
// a scheduled refresh.
func TestReconnectDelegates(t *testing.T) {
	provider := newTestProvider(t, happyHandler(t))
	snapshot, err := provider.Reconnect(context.Background())
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if len(snapshot.Limits) != 2 || snapshot.Limits[0].ID != "five_hour" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if len(provider.session.requests) != 2 {
		t.Fatalf("requests = %+v", provider.session.requests)
	}
}

// TestBillingSnapshotEndpointEscapesPath keeps a workspace id with a slash
// from rewriting the request path.
func TestBillingSnapshotEndpointEscapesPath(t *testing.T) {
	got := billingSnapshotEndpoint("ws_1/../admin")
	want := "https://amr-api.open-design.ai/api/v1/workspaces/ws_1%2F..%2Fadmin/billing/snapshot"
	if got != want {
		t.Fatalf("endpoint = %q, want %q", got, want)
	}
}
