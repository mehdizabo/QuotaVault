package wallet

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ErrNousSession means the local Hermes Nous Portal session is missing or no
// longer valid, so the account balance cannot be read.
var ErrNousSession = errors.New("wallet: no active Nous Portal session")

// nousPortalBase is a variable so tests can point it at a local server.
var nousPortalBase = "https://portal.nousresearch.com"

// ProbeNous reads the Nous Portal account balance using the OAuth session the
// Hermes CLI keeps on this machine. A Nous inference API key has no balance
// endpoint of its own; the account API only accepts the portal OAuth token.
// The token is read in memory and never stored or logged.
func probeNousPortal(ctx context.Context, client *http.Client, secret string) (Balance, error) {
	if strings.TrimSpace(secret) == "" {
		return Balance{}, ErrSecretRequired
	}
	token, ok := nousSessionToken()
	if !ok {
		return Balance{}, ErrNousSession
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(nousPortalBase, "/")+"/api/oauth/account", nil)
	if err != nil {
		return Balance{}, ErrUnreachable
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", probeUserAgent)
	response, err := client.Do(request)
	if err != nil {
		return Balance{}, ErrUnreachable
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return Balance{}, ErrNousSession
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
	amount, ok := nousCredits(doc)
	if !ok {
		return Balance{}, ErrNoBalance
	}
	return reading(amount, "USD", "nous-portal"), nil
}

// nousCredits reads the total usable credits from the portal account document.
func nousCredits(doc map[string]any) (float64, bool) {
	if access, ok := childObject(doc, "paid_service_access"); ok {
		if value, ok := childNumber(access, "total_usable_credits"); ok {
			return value, true
		}
	}
	total := 0.0
	found := false
	if value, ok := childNumber(doc, "purchased_credits_remaining"); ok {
		total += value
		found = true
	}
	if subscription, ok := childObject(doc, "subscription"); ok {
		if value, ok := childNumber(subscription, "credits_remaining"); ok {
			total += value
			found = true
		}
	}
	return total, found
}

// nousSessionToken returns the freshest non-expired Nous OAuth access token
// found in the local Hermes stores.
func nousSessionToken() (string, bool) {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return "", false
	}
	candidates := []string{
		filepath.Join(home, ".hermes", "shared", "nous_auth.json"),
		filepath.Join(home, ".hermes", "auth.json"),
	}
	now := time.Now()
	bestToken := ""
	var bestExpiry time.Time
	for _, path := range candidates {
		raw, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		token, expiry := parseNousSession(raw)
		if token == "" {
			continue
		}
		if !expiry.IsZero() && now.After(expiry.Add(-30*time.Second)) {
			continue
		}
		if bestToken == "" || expiry.After(bestExpiry) {
			bestToken, bestExpiry = token, expiry
		}
	}
	return bestToken, bestToken != ""
}

func parseNousSession(raw []byte) (string, time.Time) {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", time.Time{}
	}
	token := stringValue(doc["access_token"])
	expiry := parseSessionExpiry(doc["expires_at"])
	if token == "" {
		providers, ok := childObject(doc, "providers")
		if !ok {
			return "", time.Time{}
		}
		nous, ok := childObject(providers, "nous")
		if !ok {
			return "", time.Time{}
		}
		token = stringValue(nous["access_token"])
		expiry = parseSessionExpiry(nous["expires_at"])
	}
	return strings.TrimSpace(token), expiry
}

func parseSessionExpiry(value any) time.Time {
	text := stringValue(value)
	if text == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, text)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
