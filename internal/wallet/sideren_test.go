package wallet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func withSiderenMe(t *testing.T, handler http.Handler) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handler)
	previousURL := siderenMeURL
	siderenMeURL = server.URL + "/v1/me"
	t.Cleanup(func() {
		siderenMeURL = previousURL
		server.Close()
	})
	return server
}

func TestProbeReadsTheSiderenBalanceTotal(t *testing.T) {
	server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/me" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sdn-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			t.Errorf("accept = %q", r.Header.Get("Accept"))
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "Mozilla/5.0") {
			t.Errorf("user agent = %q, want a browser UA", r.Header.Get("User-Agent"))
		}
		_, _ = w.Write([]byte(`{"plan":"payg","balance":{"currency":"USD","purchased":3.25,"promotional":1.75,"total":5.00}}`))
	}))

	balance, err := probeSideren(context.Background(), server.Client(), " sdn-test ")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 5 || balance.Currency != "USD" || balance.Text != "$5.00" || balance.Source != "sideren-wallet" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeAddsTheSiderenPurchasedAndPromotional(t *testing.T) {
	server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plan":"payg","balance":{"currency":"USD","purchased":2.10,"promotional":0.90}}`))
	}))

	balance, err := probeSideren(context.Background(), server.Client(), "sdn-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 3 || balance.Text != "$3.00" || balance.Source != "sideren-wallet" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeSiderenTreatsAMissingPromotionalAsZero(t *testing.T) {
	server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plan":"payg","balance":{"currency":"USD","purchased":4.5}}`))
	}))

	balance, err := probeSideren(context.Background(), server.Client(), "sdn-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 4.5 || balance.Text != "$4.50" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeFallsBackToTheSiderenBalanceUSD(t *testing.T) {
	server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plan":"payg","balance_usd":7.40}`))
	}))

	balance, err := probeSideren(context.Background(), server.Client(), "sdn-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 7.4 || balance.Currency != "USD" || balance.Text != "$7.40" || balance.Source != "sideren-wallet" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeReadsSiderenNumbersAsStrings(t *testing.T) {
	server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"plan":"payg","balance":{"currency":"USD","total":"12.34"}}`))
	}))

	balance, err := probeSideren(context.Background(), server.Client(), "sdn-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if balance.Amount != 12.34 || balance.Text != "$12.34" {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestProbeSiderenKeepsAReportedZeroBalance(t *testing.T) {
	for _, body := range []string{
		`{"plan":"payg","balance":{"currency":"USD","total":0}}`,
		`{"plan":"payg","balance_usd":0}`,
		`{"plan":"free","balance":{"currency":"USD","purchased":0,"promotional":0}}`,
	} {
		server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(body))
		}))

		balance, err := probeSideren(context.Background(), server.Client(), "sdn-test")
		if err != nil {
			t.Fatalf("probe %s: %v", body, err)
		}
		if balance.Amount != 0 || balance.Currency != "USD" || balance.Text != "$0.00" || balance.Source != "sideren-wallet" {
			t.Fatalf("balance %s = %+v", body, balance)
		}
	}
}

func TestProbeSiderenRequiresASecret(t *testing.T) {
	server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("no request should be made without a secret")
	}))
	if _, err := probeSideren(context.Background(), server.Client(), "   "); !errors.Is(err, ErrSecretRequired) {
		t.Fatalf("err = %v, want secret required", err)
	}
}

func TestProbeSiderenMapsTheStatusCodes(t *testing.T) {
	cases := []struct {
		status int
		want   error
	}{
		{http.StatusUnauthorized, ErrInvalidKey},
		{http.StatusForbidden, ErrInvalidKey},
		{http.StatusNotFound, ErrNoBalance},
		{http.StatusInternalServerError, ErrNoBalance},
		{http.StatusOK, ErrNoBalance},
	}
	for _, tc := range cases {
		server := withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.status)
			if tc.status == http.StatusOK {
				_, _ = w.Write([]byte(`{"plan":"payg"}`))
			}
		}))
		if _, err := probeSideren(context.Background(), server.Client(), "sdn-test"); !errors.Is(err, tc.want) {
			t.Fatalf("status %d: err = %v, want %v", tc.status, err, tc.want)
		}
	}
}

func TestProbeSiderenUnreachable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	previousURL := siderenMeURL
	siderenMeURL = server.URL + "/v1/me"
	t.Cleanup(func() { siderenMeURL = previousURL })
	client := server.Client()
	server.Close()

	if _, err := probeSideren(context.Background(), client, "sdn-test"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want unreachable", err)
	}
}

func TestProbeRoutesSiderenEndpointsToTheWalletProbe(t *testing.T) {
	hits := 0
	withSiderenMe(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.URL.Path != "/v1/me" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer sdn-test" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"plan":"payg","balance_usd":9.99}`))
	}))

	client := &http.Client{}
	balance, err := Probe(context.Background(), client, "https://api.sideren.io/v1", "sdn-test")
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if hits != 1 {
		t.Fatalf("hits = %d, want 1", hits)
	}
	if balance.Amount != 9.99 || balance.Currency != "USD" || balance.Source != "sideren-wallet" {
		t.Fatalf("balance = %+v", balance)
	}
}
