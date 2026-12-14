// Package opendesign reads the OpenDesign Cloud billing snapshot through the
// embedded browser sign-in rather than a local credential. The browser session
// owns the account: this package never reads the cookie store, and a response
// body is only ever parsed, never logged.
package opendesign

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/process"
	"github.com/mehdizabo/QuotaVault/internal/webview"
)

// ProviderID is the lane id this provider serves.
const ProviderID = model.ProviderOpenDesign

const (
	// cloudOrigin is the page the hidden window loads before the first
	// request. It must be the web app and not the API host: the API's CORS
	// policy admits credentialed requests from this origin alone.
	cloudOrigin = "https://open-design.ai/cloud/"

	// signInURL starts the visible sign-in window at the cloud console.
	signInURL = "https://open-design.ai/cloud/login"

	// workspacesEndpoint lists the workspaces the signed-in account may open.
	workspacesEndpoint = "https://amr-api.open-design.ai/api/v1/workspaces"

	// workspaceHeader scopes the billing snapshot to a single workspace.
	workspaceHeader = "x-vela-workspace-id"

	fiveHourMinutes = 300
	sevenDayMinutes = 10080

	// maxChainSteps bounds the fetch chain: one listing and one snapshot.
	maxChainSteps = 2
)

// The failures this provider reports, in the shape the rest of the app
// renders. They are values, so the refresh path can hand the same safe error
// back to the caller and to the connection badge.
var (
	errNotLoggedIn     = model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"}
	errUnavailable     = model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	errTimeout         = model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
	errInvalidResponse = model.SafeError{Code: model.ErrInvalidResponse, Key: "error.invalid_response"}
)

// errSignInUnavailable is returned when a sign-in is requested but the
// embedded browser cannot run at all.
var errSignInUnavailable = errors.New("the embedded sign-in browser is unavailable")

// errSnapshotMalformed is returned for a snapshot that parses but carries
// neither a usage window nor a balance, as opposed to one that fails to parse
// at all.
var errSnapshotMalformed = errors.New("opendesign billing snapshot is malformed")

// webSession is the slice of webview.Session this provider needs, named so it
// can be faked in tests without a real browser. FetchRequests takes the whole
// chain of requests rather than one address, so both round trips ride a single
// browser window.
type webSession interface {
	FetchRequests(ctx context.Context, opts webview.FetchOptions, next func(index int, previous string) (webview.FetchRequest, bool)) ([]webview.FetchResult, error)
	Close() error
}

// Provider reports OpenDesign Cloud's design-plan windows (5h, 7d) and the
// wallet balance for the active workspace.
type Provider struct {
	userDataDir   string
	newSession    func(dir string) webSession
	detectRuntime func() webview.Availability
	state         *model.StateMachine
	group         process.Group[model.UsageSnapshot]
	now           func() time.Time
}

// New points the provider at the browser profile folder signed in to
// OpenDesign. The folder is created by the first sign-in, so an absent folder
// simply means the user has not signed in yet.
func New(userDataDir string) *Provider {
	return &Provider{
		userDataDir:   userDataDir,
		newSession:    func(dir string) webSession { return webview.NewSession(dir) },
		detectRuntime: webview.DetectRuntime,
		state:         model.NewStateMachine(),
		now:           time.Now,
	}
}

// Available reports whether the web path can be attempted at all: the runtime
// must be present and the profile folder must exist, which is what the first
// sign-in creates. It never opens a window, so it is cheap enough for the
// connection inspection path.
func (p *Provider) Available() bool {
	if p == nil || p.userDataDir == "" {
		return false
	}
	if p.detectRuntime == nil || !p.detectRuntime().Present {
		return false
	}
	info, err := os.Stat(p.userDataDir)
	return err == nil && info.IsDir()
}

// SignIn opens the visible sign-in window and blocks until the user reaches
// the signed-in console, closes the window, or ctx ends. It is a
// user-triggered action, never part of the refresh loop.
func (p *Provider) SignIn(ctx context.Context) error {
	if p == nil || p.userDataDir == "" {
		return errSignInUnavailable
	}
	if p.detectRuntime == nil || !p.detectRuntime().Present {
		return errSignInUnavailable
	}
	session := webview.NewSession(p.userDataDir)
	defer session.Close()
	return session.SignIn(ctx, signInURL, webview.OpenDesignSignedInAt)
}

// Inspect reports whether the browser profile is in place. A profile that
// exists is not proof of a live session, so a previous signed-out or failed
// refresh is preserved instead of being overwritten with a confident
// "connected" badge. It spends no network call.
func (p *Provider) Inspect(context.Context) model.ConnectionState {
	if !p.Available() {
		return p.set(model.StatusLoggedOut, model.ErrNotLoggedIn, "error.not_logged_in")
	}
	current := p.state.Current()
	if current.Status == model.StatusLoggedOut || current.Status == model.StatusError {
		return current
	}
	return p.set(model.StatusConnected, model.ErrNone, "")
}

// Refresh reads the billing snapshot for the active workspace. Concurrent
// callers share one browser round trip: opening two windows on the same
// profile would tear down each other's session.
func (p *Provider) Refresh(ctx context.Context) (model.UsageSnapshot, error) {
	snapshot, err := p.group.Do(ctx, func() (model.UsageSnapshot, error) {
		if !p.Available() {
			return model.UsageSnapshot{}, errNotLoggedIn
		}
		return p.fetch(ctx)
	})
	if err != nil {
		var safe model.SafeError
		if !errors.As(err, &safe) {
			safe = errUnavailable
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				safe = errTimeout
			}
		}
		status := model.StatusError
		if safe.Code == model.ErrNotLoggedIn {
			status = model.StatusLoggedOut
		}
		p.set(status, safe.Code, safe.Key)
		return model.UsageSnapshot{}, safe
	}
	p.set(model.StatusConnected, model.ErrNone, "")
	return snapshot, nil
}

// fetch runs both requests in one browser window. The workspace id comes from
// the listing, so the chain is a function of the previous response rather than
// a fixed list of addresses.
func (p *Provider) fetch(ctx context.Context) (model.UsageSnapshot, error) {
	session := p.newSession(p.userDataDir)
	defer session.Close()

	bodies, err := session.FetchRequests(ctx, webview.FetchOptions{StartURL: cloudOrigin},
		func(index int, previous string) (webview.FetchRequest, bool) {
			switch index {
			case 0:
				return webview.FetchRequest{URL: workspacesEndpoint}, true
			case 1:
				// An unreadable listing ends the chain; the missing second
				// response is reported as a signed-out session below.
				workspaceID := workspaceID([]byte(previous))
				if workspaceID == "" {
					return webview.FetchRequest{}, false
				}
				return webview.FetchRequest{
					URL:     billingSnapshotEndpoint(workspaceID),
					Headers: map[string]string{workspaceHeader: workspaceID},
				}, true
			}
			return webview.FetchRequest{}, false
		})
	// Classify both round trips before inspecting JSON: an error payload can
	// be valid JSON, and a challenge page is not proof of a signed-out session.
	for _, response := range bodies {
		if failure := responseError(response); failure != nil {
			return model.UsageSnapshot{}, failure
		}
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) ||
			errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(ctx.Err(), context.Canceled) {
			return model.UsageSnapshot{}, errTimeout
		}
		return model.UsageSnapshot{}, errUnavailable
	}
	switch {
	case len(bodies) == 0:
		// Nothing ran at all, which is a broken session rather than a
		// signed-out account.
		return model.UsageSnapshot{}, errUnavailable
	case len(bodies) < maxChainSteps:
		// The listing answered but named no usable workspace: either the shape
		// is not the one this provider understands or the account has none.
		return model.UsageSnapshot{}, errNotLoggedIn
	}
	raw := bodies[1].Body
	if !json.Valid([]byte(raw)) {
		return model.UsageSnapshot{}, errInvalidResponse
	}
	snapshot, err := NormalizeSnapshot([]byte(raw), p.now())
	if err != nil {
		// The transport and the status were fine; only the document was not.
		return model.UsageSnapshot{}, errInvalidResponse
	}
	return snapshot, nil
}

// responseError maps one round trip's HTTP answer. Status zero denotes a
// legacy session with no HTTP metadata, whose body is judged by the caller.
func responseError(response webview.FetchResult) error {
	if response.Status == 0 {
		return nil
	}
	switch {
	case response.Status == http.StatusForbidden:
		// A Cloudflare interstitial is the service being unreachable, not the
		// account being signed out.
		if strings.EqualFold(strings.TrimSpace(response.CF), "challenge") ||
			strings.Contains(strings.ToLower(response.Body), "just a moment") {
			return errUnavailable
		}
		return errNotLoggedIn
	case response.Status == http.StatusUnauthorized, response.Status == http.StatusGone:
		return errNotLoggedIn
	case response.Status < 200 || response.Status >= 300:
		return errUnavailable
	}
	return nil
}

// Reconnect re-reads through the same browser profile. There is no credential
// to re-resolve, so it is a plain refresh.
func (p *Provider) Reconnect(ctx context.Context) (model.UsageSnapshot, error) {
	return p.Refresh(ctx)
}

// Close releases any resources held by the provider.
func (p *Provider) Close() error {
	p.set(model.StatusClosed, model.ErrNone, "")
	return nil
}

func (p *Provider) set(status model.ConnectionStatus, code model.ErrorCode, key string) model.ConnectionState {
	state := model.ConnectionState{Status: status, Error: code, ErrorKey: key, Source: model.SourceWebSignIn}
	p.state.Set(state)
	return state
}

var _ model.Provider = (*Provider)(nil)

// billingSnapshotEndpoint is the per-workspace billing document: plan, wallet
// and the design-plan windows the rings are drawn from.
func billingSnapshotEndpoint(workspaceID string) string {
	return workspacesEndpoint + "/" + url.PathEscape(workspaceID) + "/billing/snapshot"
}

// --- workspaces ------------------------------------------------------------

// workspaceDocument is the /v1/workspaces listing. The console reads
// activeWorkspaceId for the current selection and items for the memberships;
// the older responses name the array "workspaces".
type workspaceDocument struct {
	ActiveWorkspaceID string          `json:"activeWorkspaceId"`
	Items             []workspaceItem `json:"items"`
	Workspaces        []workspaceItem `json:"workspaces"`
}

type workspaceItem struct {
	WorkspaceID    string `json:"workspaceId"`
	ID             string `json:"id"`
	LifecycleState string `json:"lifecycleState"`
}

// identifier accepts either spelling of the workspace key.
func (w workspaceItem) identifier() string {
	if id := strings.TrimSpace(w.WorkspaceID); id != "" {
		return id
	}
	return strings.TrimSpace(w.ID)
}

// retired reports whether the workspace is gone from the account's point of
// view. Such an entry can still be listed, but scoping a snapshot to it would
// only produce an error.
func (w workspaceItem) retired() bool {
	switch strings.ToLower(strings.TrimSpace(w.LifecycleState)) {
	case "deleted", "archived", "deleting", "archiving":
		return true
	}
	return false
}

// workspaceID picks the workspace the billing snapshot is scoped to. The
// console's own selection wins; a live membership is the fallback; a deleted
// or archived entry is used only when nothing else is listed, because a stale
// scope still beats scoping nowhere.
func workspaceID(raw []byte) string {
	var document workspaceDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return ""
	}
	candidates := document.Items
	if len(candidates) == 0 {
		candidates = document.Workspaces
	}
	active := strings.TrimSpace(document.ActiveWorkspaceID)

	retired := ""
	for _, item := range candidates {
		id := item.identifier()
		if id == "" {
			continue
		}
		if item.retired() {
			if retired == "" {
				retired = id
			}
			continue
		}
		if id == active {
			return id
		}
	}
	for _, item := range candidates {
		if id := item.identifier(); id != "" && !item.retired() {
			return id
		}
	}
	if active != "" {
		return active
	}
	return retired
}

// --- billing snapshot ------------------------------------------------------

// billingSnapshot is the document the console's wallet, usage and billing
// pages are built from. Only the parts the rings and the balance need are
// modelled; anything else is ignored rather than rejected.
type billingSnapshot struct {
	SchemaVersion       int              `json:"schemaVersion"`
	BillingScopeVersion int              `json:"billingScopeVersion"`
	BillingMode         string           `json:"billingMode"`
	Plan                planDocument     `json:"plan"`
	Wallet              *walletDocument  `json:"wallet"`
	WalletBreakdown     []walletEntry    `json:"walletBreakdown"`
	DesignPlanWindows   []windowDocument `json:"designPlanWindows"`
}

type planDocument struct {
	Tier     string `json:"tier"`
	Interval string `json:"interval"`
	Status   string `json:"status"`
}

// amount is a numeric field of the console document. The API sends credits and
// money as decimal strings (and sometimes as plain numbers), so both spellings
// have to decode into the same value.
type amount float64

func (a *amount) UnmarshalJSON(raw []byte) error {
	text := strings.TrimSpace(string(raw))
	if len(text) > 0 && text[0] == '"' {
		var asString string
		if err := json.Unmarshal(raw, &asString); err != nil {
			return err
		}
		text = strings.TrimSpace(asString)
	}
	if text == "" {
		*a = 0
		return nil
	}
	value, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return err
	}
	*a = amount(value)
	return nil
}

// walletDocument carries the spendable balance. A nil BalanceUSD is an absent
// figure, not a zero: the breakdown is then the only evidence of a balance.
type walletDocument struct {
	BalanceUSD *amount `json:"balanceUsd"`
	ExpiresAt  string  `json:"expiresAt"`
	UpdatedAt  string  `json:"updatedAt"`
}

// walletEntry is one grant or debit making up the balance.
type walletEntry struct {
	Kind      string  `json:"kind"`
	AmountUSD *amount `json:"amountUsd"`
	ExpiresAt string  `json:"expiresAt"`
}

type windowDocument struct {
	Kind             string `json:"kind"`
	WindowStart      string `json:"windowStart"`
	ResetsAt         string `json:"resetsAt"`
	LimitCredits     amount `json:"limitCredits"`
	RemainingCredits amount `json:"remainingCredits"`
}

// NormalizeSnapshot maps the billing document onto QuotaVault limits and
// credits: one ring per design-plan window the account actually has, plus the
// wallet balance.
func NormalizeSnapshot(raw []byte, fetchedAt time.Time) (model.UsageSnapshot, error) {
	var document billingSnapshot
	if err := json.Unmarshal(raw, &document); err != nil {
		return model.UsageSnapshot{}, errSnapshotMalformed
	}
	snapshot := model.UsageSnapshot{
		Provider:  ProviderID,
		Plan:      normalizePlanTier(document.Plan.Tier),
		FetchedAt: fetchedAt.UTC(),
	}
	for _, window := range document.DesignPlanWindows {
		snapshot.Limits = appendWindow(snapshot.Limits, window)
	}
	if credits, ok := document.credits(); ok {
		snapshot.Credits = credits
	}
	if len(snapshot.Limits) == 0 && snapshot.Credits == nil && !document.billingDocument() {
		return model.UsageSnapshot{}, errSnapshotMalformed
	}
	return snapshot, nil
}

// billingDocument reports whether a parsed payload is the billing snapshot at
// all, as opposed to an unrelated JSON envelope served with a 200. A fresh
// Free workspace legitimately has no design windows and an empty wallet: the
// console still sends the schema version and the plan section, so an empty
// account is shown as a plan with nothing used rather than as an error.
func (d billingSnapshot) billingDocument() bool {
	return d.SchemaVersion > 0 || strings.TrimSpace(d.Plan.Tier) != "" || d.Wallet != nil
}

// normalizePlanTier renders the account's tier the way the other lanes spell
// theirs: lowercase input is folded up, underscores become spaces, and the
// states without a plan all read FREE.
func normalizePlanTier(raw string) model.Plan {
	tier := strings.TrimSpace(strings.ToLower(raw))
	switch tier {
	case "", "free", "none":
		return "FREE"
	}
	return model.Plan(strings.ToUpper(strings.Join(strings.Fields(strings.ReplaceAll(tier, "_", " ")), " ")))
}

// windowShape names the ring a window kind is drawn as. An unrecognised kind
// has no ring to draw, so it is ignored rather than guessed at.
func windowShape(kind string) (id, label string, windowMinutes int, ok bool) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "5h":
		return "five_hour", "5 hour", fiveHourMinutes, true
	case "7d":
		return "seven_day", "7 day", sevenDayMinutes, true
	}
	return "", "", 0, false
}

// appendWindow emits one limit for a window the account has. A window with no
// limit credits is not an allowance, so it is skipped; the remaining share is
// what the rings show, computed from the credits left.
func appendWindow(limits []model.UsageLimit, window windowDocument) []model.UsageLimit {
	id, label, windowMinutes, ok := windowShape(window.Kind)
	if !ok || window.LimitCredits <= 0 {
		return limits
	}
	remainingPercent := float64(window.RemainingCredits) / float64(window.LimitCredits) * 100
	limit := model.UsageLimit{ID: id, Label: label, WindowMinutes: windowMinutes}
	limit.UsedPercent, limit.RemainingPercent = model.PercentPair(remainingPercent, true)
	if resetsAt := parseTime(window.ResetsAt); !resetsAt.IsZero() {
		limit.ResetsAt = resetsAt
	}
	return append(limits, limit)
}

// credits reads the wallet balance. The server's own total wins; without one,
// the breakdown is summed, with debt entries debiting it.
func (d billingSnapshot) credits() (*model.Credits, bool) {
	if d.Wallet != nil && d.Wallet.BalanceUSD != nil {
		return &model.Credits{Balance: float64(*d.Wallet.BalanceUSD), Currency: "USD", HasCredits: true}, true
	}
	var (
		total float64
		seen  bool
	)
	for _, entry := range d.WalletBreakdown {
		if entry.AmountUSD == nil {
			continue
		}
		if strings.Contains(strings.ToLower(entry.Kind), "debt") {
			total -= float64(*entry.AmountUSD)
		} else {
			total += float64(*entry.AmountUSD)
		}
		seen = true
	}
	if !seen {
		return nil, false
	}
	return &model.Credits{Balance: total, Currency: "USD", HasCredits: true}, true
}

// parseTime accepts the timestamps the console sends, including fractional
// seconds. An unparsable value leaves the time unknown rather than failing the
// reading: the credits are still correct.
func parseTime(value string) time.Time {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if parsed, err := time.Parse(layout, trimmed); err == nil {
			return parsed.UTC()
		}
	}
	return time.Time{}
}
