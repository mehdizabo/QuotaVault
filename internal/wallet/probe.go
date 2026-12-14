package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNoBalance means every known billing endpoint refused or answered with
// something that is not a balance.
var ErrNoBalance = errors.New("wallet: the service reported no balance")

// Balance is one reading from a service's billing endpoint.
type Balance struct {
	Amount float64
	Text   string
	Source string
}

// probeTimeout bounds each request: a service that does not answer must not
// hold the settings row hostage.
const probeTimeout = 8 * time.Second

// probeEndpoint is one known billing shape: where to ask and how to read the
// answer. The openai-compatible family is what most providers resell, so the
// same few paths cover a long list of services.
type probeEndpoint struct {
	name  string
	path  string
	parse func(body []byte) (float64, bool)
}

// probeEndpoints are tried in order; the first one that answers wins.
var probeEndpoints = []probeEndpoint{
	{name: "openrouter-credits", path: "/api/v1/credits", parse: func(body []byte) (float64, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, false
		}
		total, okTotal := childNumber(data, "total_credits")
		used, okUsed := childNumber(data, "total_usage")
		if !okTotal {
			return 0, false
		}
		if !okUsed {
			used = 0
		}
		return total - used, true
	}},
	{name: "openrouter-key", path: "/api/v1/key", parse: func(body []byte) (float64, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, false
		}
		return childNumber(data, "limit_remaining")
	}},
	{name: "deepseek-balance", path: "/user/balance", parse: func(body []byte) (float64, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, false
		}
		if infos, ok := doc["balance_infos"].([]any); ok && len(infos) > 0 {
			if first, ok := infos[0].(map[string]any); ok {
				return numberOf(first["total_balance"])
			}
		}
		return numberOf(doc["balance"])
	}},
	{name: "moonshot-balance", path: "/v1/users/me/balance", parse: func(body []byte) (float64, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, false
		}
		return childNumber(data, "available_balance")
	}},
}

// Probe asks a service for the balance behind an API key. It tries the
// standard billing endpoints on the endpoint's origin and returns the first
// reading that answers. The secret only ever travels in the Authorization
// header, and no failure carries it back.
func Probe(ctx context.Context, client *http.Client, endpoint, secret string) (Balance, error) {
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		return Balance{}, ErrSecretRequired
	}
	parsed, err := url.Parse(NormalizeEndpoint(endpoint))
	if err != nil || parsed.Host == "" {
		return Balance{}, ErrEndpointInvalid
	}
	if client == nil {
		client = &http.Client{Timeout: probeTimeout}
	}
	origin := parsed.Scheme + "://" + parsed.Host

	for _, candidate := range probeEndpoints {
		amount, ok := probeOne(ctx, client, origin+candidate.path, trimmedSecret, candidate.parse)
		if !ok {
			continue
		}
		return Balance{Amount: amount, Text: FormatUSD(amount), Source: candidate.name}, nil
	}
	// The openai-compatible billing pair reports a limit and a separate usage
	// counter in cents; read them together when the plain limit answered.
	if limit, ok := probeOne(ctx, client, origin+"/v1/dashboard/billing/subscription", trimmedSecret, func(body []byte) (float64, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, false
		}
		return childNumber(doc, "hard_limit_usd")
	}); ok {
		if used, ok := probeOne(ctx, client, origin+"/v1/dashboard/billing/usage", trimmedSecret, func(body []byte) (float64, bool) {
			doc, ok := decodeObject(body)
			if !ok {
				return 0, false
			}
			cents, ok := childNumber(doc, "total_usage")
			return cents / 100, ok
		}); ok {
			amount := limit - used
			return Balance{Amount: amount, Text: FormatUSD(amount), Source: "openai-billing"}, nil
		}
	}
	return Balance{}, ErrNoBalance
}

func probeOne(ctx context.Context, client *http.Client, address, secret string, parse func([]byte) (float64, bool)) (float64, bool) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, false
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	request.Header.Set("Accept", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return 0, false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return 0, false
	}
	var body strings.Builder
	if _, err := io.Copy(&body, io.LimitReader(response.Body, 64<<10)); err != nil {
		return 0, false
	}
	return parse([]byte(body.String()))
}

// FormatUSD renders an amount the way the widget shows balances.
func FormatUSD(amount float64) string {
	return fmt.Sprintf("$%.2f", amount)
}

func decodeObject(body []byte) (map[string]any, bool) {
	var doc map[string]any
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, false
	}
	return doc, true
}

func childObject(doc map[string]any, key string) (map[string]any, bool) {
	child, ok := doc[key].(map[string]any)
	return child, ok
}

func childNumber(doc map[string]any, key string) (float64, bool) {
	return numberOf(doc[key])
}

// numberOf reads a figure the API may send as a JSON number or as a decimal
// string, the same two spellings the billing documents use.
func numberOf(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		return parsed, err == nil
	}
	return 0, false
}
