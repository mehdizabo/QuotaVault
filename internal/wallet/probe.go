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
	// Generic balance document: most gateways that expose a balance name it
	// "balance" (often under data/result/user/account/wallet) and serve it at
	// /balance or /v1/balance. This also covers Pareto Inference-shaped
	// documents for hosts that are not on the dedicated key.
	{name: "balance-endpoint", paths: []string{"/balance", "/v1/balance", "/billing/balance"}, parse: genericBalance},
	// StepFun account document: {"balance": "12.34"} in CNY.
	{name: "stepfun-balance", paths: []string{"/v1/accounts"}, parse: func(body []byte, _ string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		return balanceDocument(doc, "CNY")
	}},
	// SiliconFlow user info: {"data": {"balance": "0.88", "totalBalance": "88.88"}}.
	// totalBalance is the spendable total (paid plus credit balance).
	{name: "siliconflow-user-info", paths: []string{"/v1/user/info"}, parse: func(body []byte, host string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		data, ok := childObject(doc, "data")
		if !ok {
			return 0, "", false
		}
		currency := stringValue(data["currency"])
		if currency == "" {
			currency = stringValue(doc["currency"])
		}
		if currency == "" {
			currency = "USD"
			if strings.HasSuffix(host, ".cn") || strings.Contains(host, "siliconflow.cn") {
				currency = "CNY"
			}
		}
		for _, key := range []string{"totalBalance", "balance"} {
			if amount, ok := childNumber(data, key); ok {
				return amount, currency, true
			}
		}
		return 0, "", false
	}},
	// Novita reports the available credit in 1/10000 USD.
	{name: "novita-balance", paths: []string{"/openapi/v1/billing/balance/detail", "/v3/user/balance"}, parse: func(body []byte, _ string) (float64, string, bool) {
		doc, ok := decodeObject(body)
		if !ok {
			return 0, "", false
		}
		if raw, ok := childNumber(doc, "availableBalance"); ok {
			return raw / 10000, "USD", true
		}
		if raw, ok := childNumber(doc, "available_balance"); ok {
			return raw / 10000, "USD", true
		}
		return 0, "", false
	}},
}

// genericBalance reads any billing document that names its figure the usual way.
func genericBalance(body []byte, host string) (float64, string, bool) {
	doc, ok := decodeObject(body)
	if !ok {
		return 0, "", false
	}
	fallback := "USD"
	if strings.HasSuffix(host, ".cn") {
		fallback = "CNY"
	}
	return balanceDocument(doc, fallback)
}

// Probe asks a service for the balance behind an API key. It tries the
// standard billing endpoints on the endpoint's origin and returns the first
// reading that answers. The secret only ever travels in the Authorization
// header, and no failure carries it back.
func Probe(ctx context.Context, client *http.Client, endpoint, secret string) (Balance, error) {
	trimmedSecret := strings.TrimSpace(secret)
	parsed, err := url.Parse(NormalizeEndpoint(endpoint))
	if err != nil || parsed.Host == "" {
		if trimmedSecret == "" {
			return Balance{}, ErrSecretRequired
		}
		return Balance{}, ErrEndpointInvalid
	}
	if client == nil {
		client = &http.Client{Timeout: probeTimeout}
	}
	host := strings.ToLower(parsed.Hostname())
	origin := parsed.Scheme + "://" + parsed.Host
	base := strings.TrimRight(origin+parsed.Path, "/")
	if isAWSEndpointHost(host) {
		return probeAWSBudgets(ctx, trimmedSecret)
	}
	if trimmedSecret == "" {
		if isGCPEndpointHost(host) {
			return Balance{}, ErrGCPCreditsPasteNeeded
		}
		return Balance{}, ErrSecretRequired
	}
	if host == "nousresearch.com" || strings.HasSuffix(host, ".nousresearch.com") {
		return probeNousPortal(ctx, client, trimmedSecret)
	}
	if host == "sideren.io" || strings.HasSuffix(host, ".sideren.io") {
		return probeSideren(ctx, client, trimmedSecret)
	}
	if host == "paretoinference.com" || strings.HasSuffix(host, ".paretoinference.com") {
		return probePareto(ctx, client, trimmedSecret)
	}
	sawUnauthorized := false
	sawHTTP := false
	var unparsedBody []byte
	captureBody := func(body []byte) {
		if len(unparsedBody) == 0 && len(body) > 0 {
			unparsedBody = append([]byte(nil), body...)
		}
	}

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
			amount, currency, ok, status, body := probeOne(ctx, client, address, trimmedSecret, host, candidate.parse)
			note(status)
			if !ok {
				captureBody(body)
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
		limit, _, ok, status, body := probeOne(ctx, client, prefix+"/dashboard/billing/subscription", trimmedSecret, host, func(body []byte, _ string) (float64, string, bool) {
			doc, ok := decodeObject(body)
			if !ok {
				return 0, "", false
			}
			value, ok := childNumber(doc, "hard_limit_usd")
			return value, "USD", ok
		})
		note(status)
		if !ok {
			captureBody(body)
			continue
		}
		used, _, okUsed, statusUsed, _ := probeOne(ctx, client, prefix+"/dashboard/billing/usage", trimmedSecret, host, func(body []byte, _ string) (float64, string, bool) {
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
		amount, _, ok, status, body := probeOne(ctx, client, prefix+"/dashboard/billing/credit_grants", trimmedSecret, host, func(body []byte, _ string) (float64, string, bool) {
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
		if !ok {
			captureBody(body)
			continue
		}
		if ok {
			return reading(amount, "USD", "openai-credit-grants"), nil
		}
	}

	// No known shape answered: let the service's own API description say where
	// the balance is.
	if found, ok := discoverBalance(ctx, client, parsed, trimmedSecret, note); ok {
		return found, nil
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
	if len(unparsedBody) > 0 {
		return Balance{}, NewParseFailure("api-schema-changed", unparsedBody)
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
	case errors.Is(err, ErrAWSBudgetUnavailable):
		return "no AWS budget"
	case errors.Is(err, ErrGCPCreditsPasteNeeded):
		return "paste GCP credits"
	case errors.Is(err, ErrNoBalance):
		return "no balance API"
	case errors.Is(err, ErrNousSession):
		return "no Nous session"
	case errors.Is(err, ErrSignInRequired):
		return "sign in required"
	case errors.Is(err, ErrUnreachable):
		return "unreachable"
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	default:
		return "unavailable"
	}
}

func probeOne(ctx context.Context, client *http.Client, address, secret, host string, parse func([]byte, string) (float64, string, bool)) (float64, string, bool, int, []byte) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, "", false, 0, nil
	}
	request.Header.Set("Authorization", "Bearer "+secret)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", probeUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return 0, "", false, 0, nil
	}
	defer response.Body.Close()
	status := response.StatusCode
	if status < 200 || status >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
		return 0, "", false, status, nil
	}
	var body strings.Builder
	if _, err := io.Copy(&body, io.LimitReader(response.Body, 64<<10)); err != nil {
		return 0, "", false, status, nil
	}
	raw := []byte(body.String())
	amount, currency, ok := parse(raw, host)
	return amount, currency, ok, status, raw
}

// FormatMoney renders an amount with its currency's symbol. An empty currency
// keeps the dollar formatting the wallet always used. A negative figure (debt)
// puts the sign in front of the symbol.
func FormatMoney(amount float64, currency string) string {
	sign := ""
	if amount < 0 {
		sign = "-"
		amount = -amount
	}
	switch strings.ToUpper(strings.TrimSpace(currency)) {
	case "", "USD":
		return sign + fmt.Sprintf("$%.2f", amount)
	case "CNY", "RMB":
		return sign + fmt.Sprintf("¥%.2f", amount)
	case "EUR":
		return sign + fmt.Sprintf("€%.2f", amount)
	case "GBP":
		return sign + fmt.Sprintf("£%.2f", amount)
	case "JPY":
		return sign + fmt.Sprintf("JP¥%.2f", amount)
	case "KRW":
		return sign + fmt.Sprintf("₩%.2f", amount)
	default:
		return fmt.Sprintf("%s%s %.2f", sign, strings.ToUpper(strings.TrimSpace(currency)), amount)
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

// balanceDocument reads the spendable figure from a billing document. The
// fields looked up are the ones gateways actually use for a spendable balance;
// wrappers like data/result/user/account/wallet are unwrapped first. Numbers
// may arrive as JSON numbers or decimal strings.
func balanceDocument(doc map[string]any, fallbackCurrency string) (float64, string, bool) {
	candidates := []map[string]any{doc}
	for _, key := range []string{"data", "result", "user", "account", "wallet", "billing"} {
		if child, ok := childObject(doc, key); ok {
			candidates = append(candidates, child)
		}
	}
	for _, candidate := range candidates {
		if amount, currency, ok := balanceFields(candidate, fallbackCurrency); ok {
			return amount, currency, true
		}
	}
	return 0, fallbackCurrency, false
}

// balanceFieldNames are the stems gateways use for a spendable figure; each may
// carry a unit suffix. Limits, thresholds and burn rates are never listed.
var balanceFieldNames = []string{
	"balance",
	"available_balance",
	"total_balance",
	"credit_balance",
	"credits_balance",
	"remaining_balance",
	"remaining_credits",
	"available_credits",
}

// balanceUnits are the suffixes a money field may carry, best first: a document
// offering both dollars and cents is read in dollars.
var balanceUnits = []struct {
	suffix   string
	currency string
	divisor  float64
}{
	{"", "", 1},
	{"_usd", "USD", 1},
	{"_dollars", "USD", 1},
	{"_cny", "CNY", 1},
	{"_cents", "USD", 100},
}

func balanceFields(doc map[string]any, fallbackCurrency string) (float64, string, bool) {
	reported := stringValue(doc["currency"])
	currency := reported
	if currency == "" {
		currency = fallbackCurrency
	}
	// OpenRouter-style credits pair: remaining = granted - used.
	if total, ok := childNumber(doc, "total_credits"); ok {
		used, _ := childNumber(doc, "total_usage")
		return total - used, currency, true
	}
	for _, stem := range balanceFieldNames {
		for _, unit := range balanceUnits {
			amount, ok := childNumber(doc, stem+unit.suffix)
			if !ok {
				continue
			}
			if reported == "" && unit.currency != "" {
				currency = unit.currency
			}
			return amount / unit.divisor, currency, true
		}
	}
	return 0, currency, false
}
