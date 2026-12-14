package wallet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProbeReadsTheOpenRouterCredits(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("user agent = %q, want a browser UA", r.Header.Get("User-Agent"))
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
	if balance.Amount != 30.25 || balance.Text != "$30.25" || balance.Currency != "USD" || balance.Source != "openrouter-credits" {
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
	if balance.Amount != 8.40 || balance.Currency != "USD" || balance.Text != "$8.40" || balance.Source != "deepseek-balance" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeKeepsTheReportedCurrency(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/user/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"balance_infos":[{"currency":"CNY","total_balance":"100.50"}]}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL, "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 100.5 || balance.Currency != "CNY" || balance.Text != "¥100.50" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsTheMoonshotBalance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/users/me/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"available_balance":12.3,"voucher_balance":0}}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 12.3 || balance.Text != "$12.30" || balance.Source != "moonshot-balance" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsTheLiteLLMKeyInfo(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key/info" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"key":"sk-abc","info":{"spend":4.5,"max_budget":20}}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL, "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 15.5 || balance.Source != "litellm-key-info" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeSkipsAnUnlimitedLiteLLMKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/key/info" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"key":"sk-abc","info":{"spend":4.5,"max_budget":null}}`))
	}))
	defer server.Close()

	if _, err := Probe(context.Background(), server.Client(), server.URL, "sk-test"); !errors.Is(err, ErrNoBalance) {
		t.Fatalf("err = %v, want no balance", err)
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

func TestProbeReadsTheCreditGrants(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/dashboard/billing/credit_grants" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"total_granted":50,"total_used":7.5}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 42.5 || balance.Source != "openai-credit-grants" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeRejectsAnInvalidKey(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()

	if _, err := Probe(context.Background(), server.Client(), server.URL, "sk-test"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("err = %v, want invalid key", err)
	}
}

func TestProbeWithoutABalance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	if _, err := Probe(context.Background(), server.Client(), server.URL, "sk-test"); !errors.Is(err, ErrNoBalance) {
		t.Fatalf("err = %v, want no balance", err)
	}
}

func TestProbeUnreachableService(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	address := server.URL
	server.Close()

	if _, err := Probe(context.Background(), server.Client(), address, "sk-test"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want unreachable", err)
	}
}

func TestFormatMoney(t *testing.T) {
	cases := map[string]string{
		"":    "$12.50",
		"USD": "$12.50",
		"CNY": "¥12.50",
		"EUR": "€12.50",
		"GBP": "£12.50",
		"INR": "INR 12.50",
	}
	for currency, want := range cases {
		if got := FormatMoney(12.5, currency); got != want {
			t.Errorf("FormatMoney(12.5, %q) = %q, want %q", currency, got, want)
		}
	}
}
