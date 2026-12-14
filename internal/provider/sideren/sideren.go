// Package sideren reads Sideren's account document (/v1/me) and reports the
// plan's usage windows (5h, weekly, monthly) or, without a plan, the free-model
// windows, plus the wallet balance. The key is read locally, used for one
// request and never exposed.
package sideren

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

// ProviderID is the lane id this provider serves.
const ProviderID model.ProviderID = "sideren"

const (
	// meEndpoint is the account document: plan, usage windows and wallet.
	meEndpoint = "https://api.sideren.io/v1/me"

	// userAgent is not cosmetic: the gateway sits behind Cloudflare and
	// answers 403 (error 1010) to requests without an ordinary agent.
	userAgent = "QuotaVault/1.0 (macOS)"

	requestTimeout   = 15 * time.Second
	maxResponseBytes = 1 << 20

	sourceLabel = "Sideren"

	// apiKeyEnvironment names the variable that wins over the config file.
	apiKeyEnvironment = "SIDEREN_API_KEY"

	opencodeConfigName = "opencode.json"
	minKeyLength       = 8

	fiveHourMinutes = 300
	weeklyMinutes   = 10080
	monthlyMinutes  = 43200
)

// HTTPClient is the request surface this provider needs; the application and
// the tests each supply their own.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// Provider reports Sideren's plan (or free-model) windows and wallet balance.
type Provider struct {
	client             HTTPClient
	endpoint           string
	opencodeConfigPath string
	lookupEnv          func(string) string
	state              *model.StateMachine
	now                func() time.Time
}

// New builds the provider. A nil client gets the production one: a bounded
// timeout and no redirect following, so the bearer key cannot be forwarded to
// an unvetted host.
func New(client HTTPClient) *Provider {
	if client == nil {
		client = &http.Client{
			Timeout: requestTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	return &Provider{
		client:             client,
		endpoint:           meEndpoint,
		opencodeConfigPath: defaultOpencodeConfigPath(),
		lookupEnv:          os.Getenv,
		state:              model.NewStateMachine(),
		now:                time.Now,
	}
}

// Inspect reports whether a Sideren key is available locally. It spends no
// network call: a refresh is the only thing that has to fetch.
func (p *Provider) Inspect(context.Context) model.ConnectionState {
	if _, err := p.credential(); err != nil {
		return p.set(model.StatusUnavailable, model.ErrNotLoggedIn, "error.not_logged_in")
	}
	return p.set(model.StatusConnected, model.ErrNone, "")
}

func (p *Provider) set(status model.ConnectionStatus, code model.ErrorCode, key string) model.ConnectionState {
	state := model.ConnectionState{Status: status, Error: code, ErrorKey: key, Source: sourceLabel}
	p.state.Set(state)
	return state
}

// Refresh fetches the account document. The key is re-resolved on every call,
// so rotating the environment or the config file takes effect without
// restarts.
func (p *Provider) Refresh(ctx context.Context) (model.UsageSnapshot, error) {
	credential, err := p.credential()
	if err != nil {
		return model.UsageSnapshot{}, p.fail(
			model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"})
	}
	snapshot, err := p.fetch(ctx, credential.key)
	if err != nil {
		return model.UsageSnapshot{}, p.fail(err)
	}
	p.set(model.StatusConnected, model.ErrNone, "")
	return snapshot, nil
}

// fail records the failure on the connection badge and returns the same safe
// error, so the row and the snapshot agree.
func (p *Provider) fail(err error) error {
	var safe model.SafeError
	if !errors.As(err, &safe) {
		safe = model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			safe = model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
		}
	}
	status := model.StatusError
	if safe.Code == model.ErrNotLoggedIn {
		status = model.StatusUnavailable
	}
	p.set(status, safe.Code, safe.Key)
	return safe
}

func (p *Provider) fetch(ctx context.Context, key string) (model.UsageSnapshot, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint, nil)
	if err != nil {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
	request.Header.Set("Authorization", "Bearer "+key)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", userAgent)

	response, err := p.client.Do(request)
	if err != nil {
		return model.UsageSnapshot{}, transportSafeError(ctx, err)
	}
	if response == nil || response.Body == nil {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if err != nil {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
	if len(body) > maxResponseBytes {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.invalid_response"}
	}
	if response.StatusCode != http.StatusOK {
		return model.UsageSnapshot{}, statusSafeError(response.StatusCode)
	}
	snapshot, err := NormalizeMe(body, p.now())
	if err != nil {
		// The transport and the status were fine; only the document was not.
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.invalid_response"}
	}
	return snapshot, nil
}

func transportSafeError(ctx context.Context, err error) error {
	var netError net.Error
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) ||
		(errors.As(err, &netError) && netError.Timeout()) {
		return model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
	}
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return model.SafeError{Code: model.ErrTimeout, Key: "error.timeout"}
	}
	return model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
}

// statusSafeError maps the endpoint's own answers. Only the two authentication
// statuses mean the key is wrong; everything else is the service.
func statusSafeError(statusCode int) error {
	switch statusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"}
	default:
		return model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
}

// Reconnect re-reads the local key and retries the request.
func (p *Provider) Reconnect(ctx context.Context) (model.UsageSnapshot, error) {
	return p.Refresh(ctx)
}

// Close releases any resources held by the provider.
func (p *Provider) Close() error {
	p.state.Set(model.ConnectionState{Status: model.StatusClosed, Source: sourceLabel})
	return nil
}

var _ model.Provider = (*Provider)(nil)

// --- account document ------------------------------------------------------

var errMeMalformed = errors.New("sideren account document is malformed")

// windowDocument is one usage window. A nil UsedPercent means the endpoint did
// not report it, which is different from a proven zero.
type windowDocument struct {
	UsedPercent *float64 `json:"used_percent"`
	ResetsAt    string   `json:"resets_at"`
	State       string   `json:"state"`
	Enforced    bool     `json:"enforced"`
}

type accountDocument struct {
	Plan       string   `json:"plan"`
	BalanceUSD *float64 `json:"balance_usd"`
	Balance    struct {
		Currency    string   `json:"currency"`
		Purchased   float64  `json:"purchased"`
		Promotional float64  `json:"promotional"`
		Total       *float64 `json:"total"`
	} `json:"balance"`
	UsageLimits struct {
		Monthly  windowDocument `json:"monthly"`
		Weekly   windowDocument `json:"weekly"`
		FiveHour windowDocument `json:"five_hour"`
	} `json:"usage_limits"`
	FreeModels struct {
		Enabled            bool           `json:"enabled"`
		Kind               string         `json:"kind"`
		FiveHour           windowDocument `json:"five_hour"`
		Weekly             windowDocument `json:"weekly"`
		CountsTowardLimits bool           `json:"counts_toward_limits"`
	} `json:"free_models"`
}

// planActive reports whether the account is on a plan. "free", "payg" and an
// empty plan are the account states without one, where the free models are the
// only allowance.
func planActive(plan string) bool {
	switch strings.ToLower(strings.TrimSpace(plan)) {
	case "", "free", "none", "payg", "pay as you go":
		return false
	}
	return true
}

// NormalizeMe maps the account document onto QuotaVault limits and credits.
// With a plan, the rings are the plan's 5h/weekly/monthly windows; without
// one, only the free-model windows exist, so those drive the rings instead.
func NormalizeMe(raw []byte, fetchedAt time.Time) (model.UsageSnapshot, error) {
	var document accountDocument
	if err := json.Unmarshal(raw, &document); err != nil {
		return model.UsageSnapshot{}, errMeMalformed
	}
	if document.Plan == "" && document.BalanceUSD == nil && document.Balance.Total == nil {
		return model.UsageSnapshot{}, errMeMalformed
	}

	snapshot := model.UsageSnapshot{
		Provider:  ProviderID,
		Plan:      model.NormalizePlan(ProviderID, document.Plan),
		FetchedAt: fetchedAt.UTC(),
	}

	if planActive(document.Plan) {
		snapshot.Limits = appendWindow(snapshot.Limits, "5h", "5h", document.UsageLimits.FiveHour, fiveHourMinutes)
		snapshot.Limits = appendWindow(snapshot.Limits, "weekly", "Weekly", document.UsageLimits.Weekly, weeklyMinutes)
		snapshot.Limits = appendWindow(snapshot.Limits, "monthly", "Monthly", document.UsageLimits.Monthly, monthlyMinutes)
	} else if document.FreeModels.Enabled {
		snapshot.Limits = appendWindow(snapshot.Limits, "free-5h", "Free 5h", document.FreeModels.FiveHour, fiveHourMinutes)
		snapshot.Limits = appendWindow(snapshot.Limits, "free-weekly", "Free Weekly", document.FreeModels.Weekly, weeklyMinutes)
	}

	if balance, ok := document.walletUSD(); ok {
		snapshot.Credits = &model.Credits{Balance: balance, Currency: "USD", HasCredits: true}
	}

	return snapshot, nil
}

// walletUSD is the purchased-plus-promotional wallet total. A reported zero is
// kept: it is a real balance, not an absent one.
func (d accountDocument) walletUSD() (float64, bool) {
	if d.Balance.Total != nil {
		return *d.Balance.Total, true
	}
	if d.BalanceUSD != nil {
		return *d.BalanceUSD, true
	}
	return 0, false
}

// appendWindow emits one limit when the endpoint reported anything for it. The
// state string is not a percentage: a window in state "reached" still carries
// used_percent 100, and a window with neither a figure nor a reset does not
// exist.
func appendWindow(limits []model.UsageLimit, id, label string, window windowDocument, windowMinutes int) []model.UsageLimit {
	if window.UsedPercent == nil && window.ResetsAt == "" {
		return limits
	}
	limit := model.UsageLimit{ID: id, Label: label, WindowMinutes: windowMinutes}
	if window.UsedPercent != nil {
		limit.UsedPercent, limit.RemainingPercent = model.PercentPair(*window.UsedPercent, false)
	} else {
		// The window is known, the consumption is not: show a dash rather
		// than a confident zero.
		limit.UsageUnknown = true
	}
	if resetsAt := parseTime(window.ResetsAt); !resetsAt.IsZero() {
		limit.ResetsAt = resetsAt
	}
	return append(limits, limit)
}

// parseTime accepts the RFC3339 timestamps the endpoint sends, including a
// numeric offset and milliseconds. An unparsable value leaves the time unknown
// rather than failing the reading: the percentages are still correct.
func parseTime(value string) time.Time {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}

// --- credentials -----------------------------------------------------------

type credential struct {
	key    string
	source string
}

func defaultOpencodeConfigPath() string {
	if path := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG")); path != "" {
		return expandHome(path)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "opencode", opencodeConfigName)
}

// credential walks the two sources in priority order: the dedicated
// environment variable, then the OpenCode config. A missing or unreadable
// source is skipped, never fatal; only the absence of every source reads as
// "not logged in".
func (p *Provider) credential() (credential, error) {
	if key := validKey(p.lookupEnv(apiKeyEnvironment)); key != "" {
		return credential{key: key, source: apiKeyEnvironment}, nil
	}
	if key := opencodeConfigKey(p.opencodeConfigPath, p.lookupEnv); key != "" {
		return credential{key: key, source: opencodeConfigName}, nil
	}
	return credential{}, shared.ErrNotLoggedIn
}

// validKey accepts only a trimmed, printable-ASCII key of the minimum length.
// Anything shorter or containing whitespace/control characters is a malformed
// entry, not a key, and is skipped so the next source can answer.
func validKey(raw string) string {
	key := strings.TrimSpace(raw)
	if len(key) < minKeyLength {
		return ""
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 33 || key[i] > 126 {
			return ""
		}
	}
	return key
}

type opencodeEntry struct {
	Options map[string]any `json:"options"`
	APIKey  any            `json:"apiKey"`
	Key     any            `json:"key"`
}

type opencodeDocument struct {
	Provider  map[string]opencodeEntry `json:"provider"`
	Providers map[string]opencodeEntry `json:"providers"`
}

var providerBlockNames = []string{"sideren", "sideren-ai"}

func opencodeConfigKey(path string, lookupEnv func(string) string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return ""
	}
	var document opencodeDocument
	if json.Unmarshal(raw, &document) != nil {
		return ""
	}
	baseDir := filepath.Dir(path)
	for _, entries := range []map[string]opencodeEntry{document.Provider, document.Providers} {
		if entries == nil {
			continue
		}
		for _, name := range providerBlockNames {
			entry, ok := entries[name]
			if !ok {
				continue
			}
			for _, candidate := range []any{entry.Options["apiKey"], entry.Options["key"], entry.APIKey, entry.Key} {
				text, ok := candidate.(string)
				if !ok {
					continue
				}
				if key := validKey(resolveReference(text, baseDir, lookupEnv)); key != "" {
					return key
				}
			}
		}
	}
	return ""
}

var (
	fileReferencePattern = regexp.MustCompile(`^\{file:(.+)\}$`)
	envReferencePattern  = regexp.MustCompile(`^\{env:([A-Za-z_][A-Za-z0-9_]*)\}$`)
	varReferencePattern  = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)
)

// resolveReference expands the reference forms the config writers emit. An
// arbitrary `!command` is never executed: only a plain read is in scope.
func resolveReference(value, baseDir string, lookupEnv func(string) string) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	if match := fileReferencePattern.FindStringSubmatch(text); match != nil {
		return readFileValue(match[1], baseDir)
	}
	if match := envReferencePattern.FindStringSubmatch(text); match != nil {
		if lookupEnv != nil {
			return strings.TrimSpace(lookupEnv(match[1]))
		}
		return ""
	}
	if match := varReferencePattern.FindStringSubmatch(text); match != nil {
		if lookupEnv != nil {
			return strings.TrimSpace(lookupEnv(match[1]))
		}
		return ""
	}
	if text[0] == '!' || strings.HasPrefix(text, "op://") {
		// Command substitutions and vault references are not ours to resolve.
		return ""
	}
	return text
}

func readFileValue(path, baseDir string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = expandHome(path)
	if !filepath.IsAbs(path) && baseDir != "" {
		path = filepath.Join(baseDir, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}
