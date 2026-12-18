package wallet

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// FX conversion for wallet balances. The rates come from the official ECB
// reference set published by Frankfurter (free, anonymous, no API key), cached
// in-process so a refresh never spams the API, with a static ECB snapshot as
// the last resort so a total still appears offline.

const (
	// fxCacheTTL is how long a fetched rate table stays fresh.
	fxCacheTTL = 12 * time.Hour
	// fxFailRetry backs off after a failed fetch so an unreachable endpoint is
	// not retried on every conversion.
	fxFailRetry = 10 * time.Minute
	// fxTimeout bounds one rate fetch.
	fxTimeout = 3 * time.Second
	// fxDefaultEndpoint serves the daily ECB reference rates against USD.
	fxDefaultEndpoint = "https://api.frankfurter.dev/v1/latest?base=USD"
	// fxUserAgent identifies the app to the rate host.
	fxUserAgent = "QuotaVault/1.0"
)

// fallbackRatesPerUSD is an ECB reference snapshot: units of currency per
// 1 USD. It keeps conversion accurate when the rate host is unreachable; live
// rates merge over it, so a currency Frankfurter omits still converts.
var fallbackRatesPerUSD = map[string]float64{
	"EUR": 0.92,
	"GBP": 0.79,
	"CNY": 7.24,
	"JPY": 157.00,
	"CAD": 1.40,
	"AUD": 1.55,
	"CHF": 0.89,
	"INR": 84.00,
	"BRL": 5.50,
	"SEK": 10.50,
	"NOK": 10.90,
	"DKK": 6.90,
	"PLN": 4.00,
	"KRW": 1380.00,
	"SGD": 1.35,
	"HKD": 7.80,
	"MXN": 18.00,
	"NZD": 1.70,
	"ZAR": 18.50,
	"TRY": 35.00,
}

// Package-level seams so tests are deterministic and never touch the network.
var (
	fxEndpoint   = fxDefaultEndpoint
	fxHTTPClient = &http.Client{Timeout: fxTimeout}
	fxNow        = time.Now
)

// fxState caches the merged rate table. It is guarded by fxMu; a published map
// is never mutated, only replaced, so readers may hold it without the lock.
var (
	fxMu      sync.Mutex
	fxRates   map[string]float64
	fxFetched time.Time // last successful fetch
	fxFailed  time.Time // last failed fetch, for the retry backoff
)

// ConvertToUSD converts amount in currency to US dollars using the cached ECB
// rates. USD (and an empty currency, which the wallet renders as dollars) is a
// passthrough with no network call. A currency neither Frankfurter nor the
// fallback snapshot knows returns (0, false).
func ConvertToUSD(ctx context.Context, amount float64, currency string) (float64, bool) {
	code := strings.ToUpper(strings.TrimSpace(currency))
	if code == "" || code == "USD" {
		return amount, true
	}
	rates := ratesPerUSD(ctx)
	rate, ok := rates[code]
	if !ok || rate <= 0 {
		return 0, false
	}
	return amount / rate, true
}

// ratesPerUSD returns the currency table (units per USD), fetching at most once
// per TTL and once per retry window after a failure.
func ratesPerUSD(ctx context.Context) map[string]float64 {
	if ctx == nil {
		ctx = context.Background()
	}
	now := fxNow()

	fxMu.Lock()
	defer fxMu.Unlock()

	if fxRates != nil && now.Sub(fxFetched) < fxCacheTTL {
		return fxRates
	}
	if !fxFailed.IsZero() && now.Sub(fxFailed) < fxFailRetry {
		return fxRatesOrFallback()
	}
	live, err := fetchFXRates(ctx)
	if err != nil {
		fxFailed = now
		return fxRatesOrFallback()
	}
	merged := cloneRates(fallbackRatesPerUSD)
	for code, rate := range live {
		if rate > 0 {
			merged[code] = rate
		}
	}
	fxRates = merged
	fxFetched = now
	fxFailed = time.Time{}
	return fxRates
}

// fxRatesOrFallback returns the cached table when there is one, otherwise the
// static snapshot. Callers must hold fxMu.
func fxRatesOrFallback() map[string]float64 {
	if fxRates != nil {
		return fxRates
	}
	return fallbackRatesPerUSD
}

func cloneRates(rates map[string]float64) map[string]float64 {
	out := make(map[string]float64, len(rates))
	for code, rate := range rates {
		out[code] = rate
	}
	return out
}

// fetchFXRates asks Frankfurter for the latest rates against USD:
// {"base":"USD","date":"...","rates":{"EUR":0.92,...}}, i.e. 1 USD = rates[CUR].
func fetchFXRates(ctx context.Context) (map[string]float64, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, fxEndpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", fxUserAgent)
	response, err := fxHTTPClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
		return nil, fmt.Errorf("fx: rate host returned %d", response.StatusCode)
	}
	var document struct {
		Rates map[string]float64 `json:"rates"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 256<<10)).Decode(&document); err != nil {
		return nil, err
	}
	if len(document.Rates) == 0 {
		return nil, fmt.Errorf("fx: rate host returned no rates")
	}
	return document.Rates, nil
}

// resetFXCache drops the cached rates and backoff so the next conversion
// fetches again. Tests use it; nothing in the app does.
func resetFXCache() {
	fxMu.Lock()
	defer fxMu.Unlock()
	fxRates = nil
	fxFetched = time.Time{}
	fxFailed = time.Time{}
}

// SetFXClientForTest swaps the rate endpoint and HTTP client, drops the cache,
// and returns a function restoring the previous configuration. Tests only: it
// keeps unit tests off the real network.
func SetFXClientForTest(endpoint string, client *http.Client) (restore func()) {
	fxMu.Lock()
	previousEndpoint, previousClient := fxEndpoint, fxHTTPClient
	if endpoint != "" {
		fxEndpoint = endpoint
	}
	if client != nil {
		fxHTTPClient = client
	}
	fxRates = nil
	fxFetched = time.Time{}
	fxFailed = time.Time{}
	fxMu.Unlock()

	return func() {
		fxMu.Lock()
		fxEndpoint, fxHTTPClient = previousEndpoint, previousClient
		fxRates = nil
		fxFetched = time.Time{}
		fxFailed = time.Time{}
		fxMu.Unlock()
	}
}
