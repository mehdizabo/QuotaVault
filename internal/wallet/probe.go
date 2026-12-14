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

var (
	// ErrNoBalance means every known billing endpoint refused or answered with
	// something that is not a balance.
	ErrNoBalance = errors.New("wallet: the service reported no balance")
	// ErrInvalidKey means the service answered the billing endpoints but
	// rejected the API key.
	ErrInvalidKey = errors.New("wallet: the service rejected the API key")
	// ErrUnreachable means no request reached the service at all.
	ErrUnreachable = errors.New("wallet: the service did not answer")
)

// Balance is one reading from a service's billing endpoint.
type Balance struct {
	Amount   float64
	Currency string
	Text     string
	Source   string
}

// probeTimeout bounds each request: a service that does not answer must not
// hold the settings row hostage.
const probeTimeout = 8 * time.Second

// probeUserAgent: Cloudflare in front of several gateways rejects Go's default
// User-Agent with a 403 challenge, so the probe presents a normal browser UA.
const probeUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

// probeCandidate is one known billing shape: where to ask and how to read the
// answer. The openai-compatible family is what most providers resell, so the
// same few paths cover a long list of services.
type probeCandidate struct {
	name  string
	paths []string
	parse func(body []byte, host string) (amount float64, currency string, ok bool)
}

// probeCandidates are tried in order; the first one that answers wins.
var probeCandidates = []probeCandidate{
	{name: "openrouter-credits", paths: []string{"/api/v1/credits"}, parse: func(body []byte, _ string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, "", false
		}
		total, okTotal := childNumber(data, "total_credits")
		used, okUsed := childNumber(data, "total_usage")
		if !okTotal {
			return 0, "", false
		}
		if !okUsed {
			used = 0
		}
		return total - used, "USD", true
	}},
	{name: "openrouter-key", paths: []string{"/api/v1/key"}, parse: func(body []byte, _ string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, "", false
		}
		remaining, ok := childNumber(data, "limit_remaining")
		if !ok {
			return 0, "", false
		}
		return remaining, "USD", true
	}},
	{name: "deepseek-balance", paths: []string{"/user/balance"}, parse: func(body []byte, _ string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		if infos, ok := doc["balance_infos"].([]any); ok && len(infos) > 0 {
			if first, ok := infos[0].(map[string]any); ok {
				currency := stringValue(first["currency"])
				if amount, ok := numberOf(first["total_balance"]); ok {
					return amount, currency, true
				}
			}
		}
		if amount, ok := numberOf(doc["balance"]); ok {
			return amount, stringValue(doc["currency"]), true
		}
		return 0, "", false
	}},
	{name: "moonshot-balance", paths: []string{"/v1/users/me/balance"}, parse: func(body []byte, host string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, "", false
		}
		amount, ok := childNumber(data, "available_balance")
		if !ok {
			return 0, "", false
		}
		currency := stringValue(data["currency"])
		if currency == "" {
			currency = stringValue(doc["currency"])
		}
		if currency == "" && strings.HasSuffix(host, ".cn") {
			currency = "CNY"
		}
		return amount, currency, true
	}},
	{name: "litellm-key-info", paths: []string{"/key/info"}, parse: func(body []byte, _ string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		info, ok := childObject(doc, "info")
		if !ok {
			info = doc
		}
		if remaining, ok := numberOf(info["budget_remaining"]); ok {
			return remaining, "USD", true
		}
		maxBudget, okBudget := numberOf(info["max_budget"])
		if !okBudget {
			return 0, "", false
		}
		spend, _ := numberOf(info["spend"])
		return maxBudget - spend, "USD", true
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
	host := strings.ToLower(parsed.Hostname())
	origin := parsed.Scheme + "://" + parsed.Host
	base := strings.TrimRight(origin+parsed.Path, "/")
	sawUnauthorized := false
	sawHTTP := false

	addresses := func(paths []string) []string {
		output := make([]string, 0, len(paths)*2)
		seen := make(map[string]bool, len(paths)*2)
		add := func(address string) {
			if seen[address] {
				return
			}
			seen[address] = true
			output = append(output, address)
		}
		for _, path := range paths {
			add(origin + path)
			if base != origin {
				add(base + path)
			}
		}
		return output
	}
	note := func(status int) {
		if status != 0 {
			sawHTTP = true
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			sawUnauthorized = true
		}
	}

	for _, candidate := range probeCandidates {
		for _, address := range addresses(candidate.paths) {
			amount, currency, ok, status := probeOne(ctx, client, address, trimmedSecret, host, candidate.parse)
			note(status)
			if !ok {
				continue
			}
			if currency == "" {
				currency = "USD"
			}
			return reading(amount, currency, candidate.name), nil
		}
	}

	// The openai-compatible billing pair reports a limit in dollars and a
	// separate usage counter in cents; read them together when the plain
	// limit answered.
	prefixes := []string{base}
	if v1 := origin + "/v1"; v1 != base {
		prefixes = append(prefixes, v1)
	}
	for _, prefix := range prefixes {
		limit, _, ok, status := probeOne(ctx, client, prefix+"/dashboard/billing/subscription", trimmedSecret, host, func(body []byte, _ string) (float64, string, bool) {
			doc, ok := decodeObject(body)
			if !ok {
				return 0, "", false
			}
			value, ok := childNumber(doc, "hard_limit_usd")
			return value, "USD", ok
		})
		note(status)
		if !ok {
			continue
		}
		used, _, okUsed, statusUsed := probeOne(ctx, client, prefix+"/dashboard/billing/usage", trimmedSecret, host, func(body []byte, _ string) (float64, string, bool) {
			doc, ok := decodeObject(body)
			if !ok {
				return 0, "", false
			}
			cents, ok := childNumber(doc, "total_usage")
			return cents / 100, "USD", ok
		})
		note(statusUsed)
		if okUsed {
			return reading(limit-used, "USD", "openai-billing"), nil
		}
	}
	for _, prefix := range prefixes {
		amount, _, ok, status := probeOne(ctx, client, prefix+"/dashboard/billing/credit_grants", trimmedSecret, host, func(body []byte, _ string) (float64, string, bool) {
			doc, ok := decodeObject(body)
			if !ok {
				return 0, "", false
			}
			granted, okGranted := childNumber(doc, "total_granted")
			if !okGranted {
				return 0, "", false
			}
			used, okUsed := childNumber(doc, "total_used")
			if !okUsed {
				used = 0
			}
			return granted - used, "USD", true
		})
		note(status)
		if ok {
			return reading(amount, "USD", "openai-credit-grants"), nil
		}
	}

	if err := ctx.Err(); err != nil {
		return Balance{}, err
	}
	if sawUnauthorized {
		return Balance{}, ErrInvalidKey
	}
	if !sawHTTP {
		return Balance{}, ErrUnreachable
	}
	return Balance{}, ErrNoBalance
}

func reading(amount float64, currency, source string) Balance {
	if currency == "" {
		currency = "USD"
	}
	return Balance{Amount: amount, Currency: currency, Text: FormatMoney(amount, currency), Source: source}
}

// DescribeBalanceError turns a probe failure into the short reason shown next
// to the entry.
func DescribeBalanceError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrInvalidKey):
		return "invalid key"
	case errors.Is(err, ErrNoBalance):
		return "no balance API"
	case errors.Is(err, ErrUnreachable):
		return "unreachable"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	default:
		return "unavailable"
	}
}

func probeOne(ctx context.Context, client *http.Client, address, secret, host string, parse func([]byte, string) (float64, string, bool)) (float64, string, bool, int) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, "", false, 0
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", probeUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return 0, "", false, 0
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status < 200 || status >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
		return 0, "", false, status
	}
	var body strings.Builder
	if _, err := io.Copy(&body, io.LimitReader(response.Body, 64<<10)); err != nil {
		return 0, "", false, status
	}
	amount, currency, ok := parse([]byte(body.String()), host)
	return amount, currency, ok, status
}

// FormatMoney renders an amount with its currency's symbol. An empty currency
// keeps the dollar formatting the wallet always used.
func FormatMoney(amount float64, currency string) string {
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", "USD":
		return fmt.Sprintf("$%.2f", amount)
	case "CNY", "RMB":
		return fmt.Sprintf("¥%.2f", amount)
	case "EUR":
		return fmt.Sprintf("€%.2f", amount)
	case "GBP":
		return fmt.Sprintf("£%.2f", amount)
	case "JPY":
		return fmt.Sprintf("JP¥%.2f", amount)
	case "KRW":
		return fmt.Sprintf("₩%.2f", amount)
	default:
		return fmt.Sprintf("%s %.2f", strings.ToUpper(strings.TrimSpace(currency)), amount)
	}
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

func stringValue(value any) string {
	if typed, ok := value.(string); ok {
		return strings.TrimSpace(typed)
	}
	return ""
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
