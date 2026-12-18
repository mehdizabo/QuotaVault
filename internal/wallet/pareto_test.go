package wallet

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func withParetoBalance(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	previousURL := paretoBalanceURL
	paretoBalanceURL = server.URL + "/v1/balance"
	t.Cleanup(func() {
		paretoBalanceURL = previousURL
		server.Close()
	})
	return server
}

func TestProbeReadsTheParetoBalance(t *testing.T) {
	server := withParetoBalance(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sk-pareto" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("accept = %q", r.Header.Get("Accept"))
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("user agent = %q, want a browser UA", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(`{"object":"balance","scope":"account","currency":"USD","account":{"type":"user","id":"...a1b2"},"key":{"name":null,"suffix":"sk-...c3d4"},"balance":"12.500000","paid":"10.000000","promo":"2.500000","allowance_remaining":null,"held":"0.000000","debt":"0.000000","spend_today":"0.412000","spend_month":"3.980000","as_of":"2026-09-27T20:47:38Z"}`))
	}))

	balance, err := probePareto(context.Background(), server.Client(), " sk-pareto ")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 12.5 || balance.Currency != "USD" || balance.Text != "$12.50" || balance.Source != "pareto-balance" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeParetoReadsANumericBalanceAndNegativeDebt(t *testing.T) {
	withParetoBalance(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"object":"balance","currency":"USD","balance":-0.45}`))
	}))
	balance, err := probePareto(context.Background(), http.DefaultClient, "sk-pareto")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != -0.45 || balance.Text != "-$0.45" || balance.Source != "pareto-balance" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeParetoRejectsAnInvalidKey(t *testing.T) {
	withParetoBalance(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	if _, err := probePareto(context.Background(), http.DefaultClient, "sk-bad"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("err = %v, want invalid key", err)
	}
}

func TestProbeParetoTreatsAMissingCreditAccountAsNoBalance(t *testing.T) {
	withParetoBalance(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"no credit account","type":"not_found_error","code":"no_credit_account"}}`))
	}))
	if _, err := probePareto(context.Background(), http.DefaultClient, "sk-pareto"); !errors.Is(err, ErrNoBalance) {
		t.Fatalf("err = %v, want no balance", err)
	}
}

func TestProbeParetoRejectsANonBalanceDocument(t *testing.T) {
	withParetoBalance(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"object":"balance","currency":"USD","spend_today":"1.00"}`))
	}))
	if _, err := probePareto(context.Background(), http.DefaultClient, "sk-pareto"); !errors.Is(err, ErrNoBalance) {
		t.Fatalf("err = %v, want no balance", err)
	}
}

func TestProbeParetoRequiresASecret(t *testing.T) {
	if _, err := probePareto(context.Background(), http.DefaultClient, "   "); !errors.Is(err, ErrSecretRequired) {
		t.Fatalf("err = %v, want secret required", err)
	}
}

func TestProbeRoutesParetoHostsToTheDedicatedProbe(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"object":"balance","currency":"USD","balance":"3.210000"}`))
	}))
	defer server.Close()
	previousURL := paretoBalanceURL
	paretoBalanceURL = "http://api.paretoinference.com/v1/balance"
	t.Cleanup(func() { paretoBalanceURL = previousURL })

	address := server.Listener.Addr().String()
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, address)
	}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	balance, err := Probe(ctx, client, "https://api.paretoinference.com/v1", "sk-pareto")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 3.21 || balance.Source != "pareto-balance" {
		t.Fatalf("balance = %+v", balance)
	}
}
