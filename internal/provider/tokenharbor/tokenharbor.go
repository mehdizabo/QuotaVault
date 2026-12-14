// Package tokenharbor reads Token Harbor's CLI allowance endpoint and reports
// the plan window and the free-tier allowance as QuotaVault usage limits. The
// key is read locally, used for one request and never exposed.
package tokenharbor

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
)

// ProviderID is the lane id this provider serves.
const ProviderID model.ProviderID = "tokenharbor"

const (
	// allowanceEndpoint is the CLI allowance document. /api/cli/free-tier is
	// the same resource the Token Harbor dashboard reads.
	allowanceEndpoint = "https://tokenharbor.ai/api/cli/free-tier"

	// userAgent is not cosmetic: the endpoint sits behind Cloudflare and
	// answers 403 to requests that arrive without an ordinary agent.
	userAgent = "QuotaVault/1.0 (macOS)"

	requestTimeout   = 15 * time.Second
	maxResponseBytes = 1 << 20

	// sourceLabel is what the connection badge calls this lane.
	sourceLabel = "Token Harbor"
)

// HTTPClient is the request surface this provider needs; the application and
// the tests each supply their own.
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// Provider reports Token Harbor's plan and free-tier allowance.
type Provider struct {
	client             HTTPClient
	endpoint           string
	opencodeConfigPath string
	hermesConfigPath   string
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
		endpoint:           allowanceEndpoint,
		opencodeConfigPath: defaultOpencodeConfigPath(),
		hermesConfigPath:   defaultHermesConfigPath(),
		lookupEnv:          defaultLookupEnv,
		state:              model.NewStateMachine(),
		now:                time.Now,
	}
}

// Inspect reports whether a Token Harbor key is available locally. It spends
// no network call: a refresh is the only thing that has to fetch.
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

// Refresh fetches the allowance. The key is re-resolved on every call, so
// rotating the environment or the config file takes effect without restarts.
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
	snapshot, err := NormalizeAllowance(body, p.now())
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
