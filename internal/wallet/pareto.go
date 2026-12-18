package wallet

import (
	"context"
	"io"
	"net/http"
	"strings"
)

// paretoBalanceURL is a variable so tests can point it at a local server.
var paretoBalanceURL = "https://api.paretoinference.com/v1/balance"

// probePareto reads the prepaid credit balance from Pareto Inference's account
// document (GET /v1/balance). The bearer key only ever travels in the
// Authorization header. Figure semantics: balance is what the account can
// spend, with held credits and debt already taken out, so it may be negative.
func probePareto(ctx context.Context, client *http.Client, secret string) (Balance, error) {
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		return Balance{}, ErrSecretRequired
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, paretoBalanceURL, nil)
	if err != nil {
		return Balance{}, ErrUnreachable
	}
	request.Header.Set("Authorization", "Bearer "+trimmedSecret)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", probeUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return Balance{}, ErrUnreachable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return Balance{}, ErrInvalidKey
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Balance{}, ErrNoBalance
	}
	var body strings.Builder
	if _, err := io.Copy(&body, io.LimitReader(response.Body, 128<<10)); err != nil {
		return Balance{}, ErrNoBalance
	}
	doc, ok := decodeObject([]byte(body.String()))
	if !ok {
		return Balance{}, ErrNoBalance
	}
	amount, currency, ok := balanceDocument(doc, "USD")
	if !ok {
		return Balance{}, ErrNoBalance
	}
	return reading(amount, currency, "pareto-balance"), nil
}
