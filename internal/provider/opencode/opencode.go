// Package opencode reads the OpenCode Go credential that the opencode CLI
// stores and queries its first-party quota endpoint without rotating or
// exposing that token.
package opencode

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/process"
	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

// ProviderID names this lane. It is declared here rather than in the model
// package so the provider stays self-contained.
const ProviderID model.ProviderID = "opencode"

const (
	usageEndpoint       = "https://opencode.ai/inference/go/v1/usage"
	mirrorUsageEndpoint = "https://opencode.ai/zen/go/v1/usage"
	usageHost           = "opencode.ai"

	// userAgent is not cosmetic: the endpoint sits behind a Cloudflare rule
	// that answers 403 Error 1010 to requests without an ordinary agent.
	userAgent = "opencode-quota/1.0 (QuotaVault)"

	requestTimeout   = 15 * time.Second
	maxResponseBytes = 1 << 20

	// sourceLabel is what the connection badge calls this lane.
	sourceLabel = "OpenCode"
)

// HTTPClient is the request surface this provider needs; the application and
// the tests each supply their own.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

type Provider struct {
	client       HTTPClient
	endpoints    []string
	allowURL     func(string) bool
	databasePath string
	authFilePath string
	lookupEnv    func(string) string
	state        *model.StateMachine
	group        process.Group[model.UsageSnapshot]
	now          func() time.Time
}

// New builds the provider. A nil client gets the production one: a bounded
// timeout and no redirect following, so a token cannot be forwarded to an
// unvetted host.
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
		client:       client,
		endpoints:    []string{usageEndpoint, mirrorUsageEndpoint},
		allowURL:     isAllowedEndpoint,
		databasePath: DefaultDatabasePath(),
		authFilePath: DefaultAuthFilePath(),
		lookupEnv:    os.Getenv,
		state:        model.NewStateMachine(),
		now:          time.Now,
	}
}

// Inspect reports whether a token exists at all. It deliberately spends no
// network call: the quota row is the only thing a refresh has to fetch.
func (p *Provider) Inspect(context.Context) model.ConnectionState {
	_, err := p.credential()
	switch {
	case errors.Is(err, shared.ErrNotLoggedIn):
		return p.set(model.StatusLoggedOut, model.ErrNotLoggedIn, "error.not_logged_in")
	case errors.Is(err, errCredentialInvalid):
		return p.set(model.StatusError, model.ErrInvalidResponse, "error.invalid_response")
	case err != nil:
		return p.set(model.StatusError, model.ErrUnavailable, "error.unavailable")
	default:
		return p.set(model.StatusConnected, model.ErrNone, "")
	}
}

func (p *Provider) set(status model.ConnectionStatus, code model.ErrorCode, key string) model.ConnectionState {
	state := model.ConnectionState{Status: status, Error: code, ErrorKey: key, Source: sourceLabel}
	p.state.Set(state)
	return state
}

func (p *Provider) Refresh(ctx context.Context) (model.UsageSnapshot, error) {
	snapshot, err := p.group.Do(ctx, func() (model.UsageSnapshot, error) {
		credential, credentialErr := p.credential()
		if credentialErr != nil {
			return model.UsageSnapshot{}, credentialSafeError(credentialErr)
		}
		return p.fetch(ctx, credential)
	})
	if err != nil {
		// A context that expires while a shared call is still running leaves
		// group.Do returning the bare context error; it belongs to the same
		// timeout the request path reports.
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
	switch safe.Code {
	case model.ErrNotLoggedIn:
		status = model.StatusLoggedOut
	case model.ErrUsageUnavailable:
		// The account is fine; only this reading is missing.
		status = model.StatusConnected
	}
	p.set(status, safe.Code, safe.Key)
	return safe
}

func credentialSafeError(err error) error {
	switch {
	case errors.Is(err, shared.ErrNotLoggedIn):
		return model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"}
	case errors.Is(err, errCredentialInvalid):
		return model.SafeError{Code: model.ErrInvalidResponse, Key: "error.invalid_response"}
	default:
		return model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
}

// fetch tries the documented endpoint first and the mirror only when the
// failure says nothing about the credential itself.
func (p *Provider) fetch(ctx context.Context, credential Credential) (model.UsageSnapshot, error) {
	var failure error
	for _, endpoint := range p.endpoints {
		snapshot, err := p.fetchEndpoint(ctx, endpoint, credential.Token)
		if err == nil {
			return snapshot, nil
		}
		failure = err
		if !mirrorEligible(err) {
			break
		}
	}
	if failure == nil {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
	return model.UsageSnapshot{}, failure
}

// mirrorEligible reports whether a second endpoint could plausibly answer
// where the first did not. Authentication, rate limiting and timeouts are the
// caller's answer, not a routing accident.
func mirrorEligible(err error) bool {
	var safe model.SafeError
	if !errors.As(err, &safe) {
		return false
	}
	return safe.Code == model.ErrUnavailable
}

func (p *Provider) fetchEndpoint(ctx context.Context, endpoint, token string) (model.UsageSnapshot, error) {
	if p.allowURL != nil && !p.allowURL(endpoint) {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
	request.Header.Set("Authorization", "Bearer "+token)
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
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrInvalidResponse, Key: "error.invalid_response"}
	}
	if response.StatusCode != http.StatusOK {
		return model.UsageSnapshot{}, statusSafeError(response.StatusCode, body)
	}
	snapshot, err := NormalizeUsage(body, p.now())
	if err != nil {
		return model.UsageSnapshot{}, model.SafeError{Code: model.ErrInvalidResponse, Key: "error.invalid_response"}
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

// statusSafeError maps the endpoint's own answers. A 403 is only treated as a
// credential problem when the body is the API's AuthError document; anything
// else at that status is the edge refusing the request.
func statusSafeError(statusCode int, body []byte) error {
	switch statusCode {
	case http.StatusUnauthorized:
		return model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"}
	case http.StatusForbidden:
		if bytes.Contains(body, []byte("AuthError")) {
			return model.SafeError{Code: model.ErrNotLoggedIn, Key: "error.not_logged_in"}
		}
		return model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	case http.StatusTooManyRequests:
		return model.SafeError{Code: model.ErrUsageUnavailable, Key: "error.usage_unavailable"}
	default:
		return model.SafeError{Code: model.ErrUnavailable, Key: "error.unavailable"}
	}
}

// isAllowedEndpoint keeps the bearer token on the audited host. The URL is a
// constant here, but a request carrying a credential must never be able to
// follow configuration somewhere else.
func isAllowedEndpoint(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil {
		return false
	}
	if port := parsed.Port(); port != "" && port != "443" {
		return false
	}
	return parsed.Hostname() == usageHost
}

func (p *Provider) Reconnect(ctx context.Context) (model.UsageSnapshot, error) {
	return p.Refresh(ctx)
}

func (p *Provider) Close() error {
	p.state.Set(model.ConnectionState{Status: model.StatusClosed, Source: sourceLabel})
	return nil
}

var _ model.Provider = (*Provider)(nil)
