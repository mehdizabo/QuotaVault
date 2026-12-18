package wallet

import (
	"context"
	"io"
	"net/http"
	"strings"
)

// siderenMeURL is a variable so tests can point it at a local server.
var siderenMeURL = "https://api.sideren.io/v1/me"

// probeSideren reads the PAYG wallet balance from Sideren's account document.
// The bearer key only ever travels in the Authorization header.
func probeSideren(ctx context.Context, client *http.Client, secret string) (Balance, error) {
	trimmedSecret := strings.TrimSpace(secret)
	if trimmedSecret == "" {
		return Balance{}, ErrSecretRequired
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, siderenMeURL, nil)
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
	amount, currency, ok := siderenBalance(doc)
	if !ok {
		return Balance{}, ErrNoBalance
	}
	return reading(amount, currency, "sideren-wallet"), nil
}

// siderenBalance reads the wallet figure tolerantly: balance.total wins when
// present (a reported zero is valid), then purchased plus promotional (a
// missing component counts as zero), then the top-level balance_usd.
func siderenBalance(doc map[string]any) (float64, string, bool) {
	currency := "USD"
	balance, hasBalance := childObject(doc, "balance")
	if hasBalance {
		if value := stringValue(balance["currency"]); value != "" {
			currency = value
		}
		if total, ok := childNumber(balance, "total"); ok {
			return total, currency, true
		}
		purchased, okPurchased := childNumber(balance, "purchased")
		promotional, okPromotional := childNumber(balance, "promotional")
		if okPurchased || okPromotional {
			return purchased + promotional, currency, true
		}
	}
	if value, ok := childNumber(doc, "balance_usd"); ok {
		return value, currency, true
	}
	return 0, currency, false
}
