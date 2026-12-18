package wallet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeNousAuth(t *testing.T, path string, payload string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(payload), 0o600); err != nil {
		t.Fatalf("write auth: %v", err)
	}
}

func withNousPortal(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	previousBase := nousPortalBase
	nousPortalBase = server.URL
	t.Cleanup(func() {
		nousPortalBase = previousBase
		server.Close()
	})
	return server
}

func TestProbeReadsTheNousPortalCreditsFromTheHermesSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	writeNousAuth(t, filepath.Join(home, ".hermes", "shared", "nous_auth.json"),
		`{"access_token":"tok-123","expires_at":"`+future+`"}`)

	server := withNousPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/oauth/account" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer tok-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"subscription":{"credits_remaining":0},"purchased_credits_remaining":1.1311513987,"paid_service_access":{"total_usable_credits":1.1311513987}}`))
	}))

	balance, err := Probe(context.Background(), server.Client(), "https://inference-api.nousresearch.com/v1", "sk-nous-key")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 1.1311513987 || balance.Currency != "USD" || balance.Text != "$1.13" || balance.Source != "nous-portal" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsTheNousSessionFromTheAuthStore(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	writeNousAuth(t, filepath.Join(home, ".hermes", "auth.json"),
		`{"providers":{"nous":{"access_token":"tok-store","expires_at":"`+future+`"}}}`)

	server := withNousPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-store" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"subscription":{"credits_remaining":2.5},"purchased_credits_remaining":1.5}`))
	}))

	balance, err := Probe(context.Background(), server.Client(), "https://inference-api.nousresearch.com/v1", "sk-nous-key")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 4 || balance.Text != "$4.00" {
		t.Fatalf("balance = %+v, want the subscription plus purchased credits", balance)
	}
}

func TestProbeWithoutANousSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	server := withNousPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("no request should be made without a session")
	}))
	if _, err := Probe(context.Background(), server.Client(), "https://inference-api.nousresearch.com/v1", "sk-nous-key"); !errors.Is(err, ErrNousSession) {
		t.Fatalf("err = %v, want no Nous session", err)
	}
	if got := DescribeBalanceError(ErrNousSession); got != "no Nous session" {
		t.Fatalf("description = %q", got)
	}
}

func TestProbeRejectsAnExpiredNousSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano)
	writeNousAuth(t, filepath.Join(home, ".hermes", "shared", "nous_auth.json"),
		`{"access_token":"tok-old","expires_at":"`+past+`"}`)
	server := withNousPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("an expired session must not be sent")
	}))
	if _, err := Probe(context.Background(), server.Client(), "https://inference-api.nousresearch.com/v1", "sk-nous-key"); !errors.Is(err, ErrNousSession) {
		t.Fatalf("err = %v, want no Nous session", err)
	}
}

func TestProbeMapsANousPortalUnauthorizedToSessionError(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
	writeNousAuth(t, filepath.Join(home, ".hermes", "shared", "nous_auth.json"),
		`{"access_token":"tok-bad","expires_at":"`+future+`"}`)
	server := withNousPortal(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	if _, err := Probe(context.Background(), server.Client(), "https://inference-api.nousresearch.com/v1", "sk-nous-key"); !errors.Is(err, ErrNousSession) {
		t.Fatalf("err = %v, want no Nous session", err)
	}
}
