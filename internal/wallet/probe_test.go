package wallet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProbeReadsTheOpenRouterCredits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/credits" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"total_credits":42.5,"total_usage":12.25}}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/api/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 30.25 || balance.Text != "$30.25" || balance.Source != "openrouter-credits" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsTheDeepSeekBalance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"is_available":true,"balance_infos":[{"currency":"USD","total_balance":"8.40"}]}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL, "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 8.40 || balance.Source != "deepseek-balance" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsTheOpenAIBillingPair(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/dashboard/billing/subscription":
			_, _ = w.Write([]byte(`{"hard_limit_usd":20}`))
		case "/v1/dashboard/billing/usage":
			_, _ = w.Write([]byte(`{"total_usage":450}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 15.5 || balance.Source != "openai-billing" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeWithoutABalance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	if _, err := Probe(context.Background(), server.Client(), server.URL, "sk-test"); !errors.Is(err, ErrNoBalance) {
		t.Fatalf("err = %v, want no balance", err)
	}
}
