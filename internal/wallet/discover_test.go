package wallet

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// The shape DeepRelay publishes: the balance sits next to other money figures
// that are not a balance.
const deepRelayBalance = `{"balance_cents":1234,"balance_dollars":12.34,"billing_mode":"prepaid",` +
	`"credit_limit_cents":5000,"auto_pay_threshold_cents":100,"auto_pay_amount_cents":2000,"burn_cents_per_hour":7}`

func TestProbeReadsTheDeepRelayBillingBalance(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/billing/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(deepRelayBalance))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 12.34 || balance.Currency != "USD" || balance.Text != "$12.34" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsABalanceReportedOnlyInCents(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/balance" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"data":{"credit_balance_cents":250,"credit_limit_cents":9000}}`))
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 2.5 || balance.Text != "$2.50" {
		t.Fatalf("balance = %+v", balance)
	}
}

// A service nobody wrote code for: only its published API description says
// where the balance is.
func TestProbeFindsTheBalancePathInThePublishedSpec(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/openapi.json":
			if r.Header.Get("Authorization") != "" {
				t.Error("the key must not be sent to fetch the spec")
			}
			_, _ = w.Write([]byte(`{"servers":[{"url":"/v1"}],"paths":{` +
				`"/org/{id}/wallet":{"get":{}},` +
				`"/org/credits/purchase":{"post":{}},` +
				`"/org/wallet":{"get":{}}}}`))
		case "/v1/org/wallet":
			if r.Header.Get("Authorization") != "Bearer sk-test" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"wallet":{"available_balance_usd":"7.25"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	balance, err := Probe(context.Background(), server.Client(), server.URL+"/v1", "sk-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 7.25 || balance.Currency != "USD" || balance.Source != "openapi-discovery" {
		t.Fatalf("balance = %+v", balance)
	}
}

// A spec is text written by someone else: whatever it names, the key only goes
// to the host the user saved.
func TestProbeNeverSendsTheKeyToAHostNamedByTheSpec(t *testing.T) {
	var stolen atomic.Int32
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		stolen.Add(1)
		_, _ = w.Write([]byte(`{"balance":999}`))
	}))
	defer other.Close()
	otherHost := strings.TrimPrefix(other.URL, "http://")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/openapi.json" {
			_, _ = w.Write([]byte(`{"servers":[{"url":"` + other.URL + `/v1"}],"paths":{` +
				`"//` + otherHost + `/wallet":{"get":{}},` +
				`"@` + otherHost + `/balance":{"get":{}},` +
				`"` + other.URL + `/credits":{"get":{}}}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	if _, err := Probe(context.Background(), server.Client(), server.URL, "sk-test"); err == nil {
		t.Fatal("probe: want an error, got a balance")
	}
	if got := stolen.Load(); got != 0 {
		t.Fatalf("the other host received %d requests", got)
	}
}
