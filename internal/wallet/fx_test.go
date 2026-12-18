package wallet

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// fxTestServer serves a Frankfurter-shaped body and counts hits, so a test can
// prove the cache spared the network.
func fxTestServer(t *testing.T, rates map[string]float64) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"base":  "USD",
			"date":  "2026-12-18",
			"rates": rates,
		})
	}))
	t.Cleanup(server.Close)
	return server, &hits
}

// useFXTestServer points the FX client at a throwaway server and restores the
// real configuration (and cache) when the test ends.
func useFXTestServer(t *testing.T, server *httptest.Server) {
	t.Helper()
	restore := SetFXClientForTest(server.URL, server.Client())
	t.Cleanup(restore)
}

// useFXTestClock pins time so TTL and retry windows are exact.
func useFXTestClock(t *testing.T, now time.Time) *time.Time {
	t.Helper()
	clock := now
	previous := fxNow
	fxNow = func() time.Time { return clock }
	t.Cleanup(func() { fxNow = previous })
	return &clock
}

func TestConvertToUSDUSDPassthroughSkipsNetwork(t *testing.T) {
	restore := SetFXClientForTest("http://127.0.0.1:1/never", &http.Client{
		Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
			t.Fatal("USD must never trigger a rate lookup")
			return nil, nil
		}),
	})
	t.Cleanup(restore)

	for _, currency := range []string{"USD", "usd", "", "  "} {
		got, ok := ConvertToUSD(context.Background(), 12.5, currency)
		if !ok || got != 12.5 {
			t.Fatalf("ConvertToUSD(12.5, %q) = (%v, %v), want (12.5, true)", currency, got, ok)
		}
	}
}

func TestConvertToUSDUsesLiveRatesAndCachesThem(t *testing.T) {
	server, hits := fxTestServer(t, map[string]float64{"EUR": 0.5, "CNY": 7})
	useFXTestServer(t, server)

	if got, ok := ConvertToUSD(context.Background(), 100, "EUR"); !ok || got != 200 {
		t.Fatalf("EUR 100 = (%v, %v), want (200, true)", got, ok)
	}
	if got, ok := ConvertToUSD(context.Background(), 7, "CNY"); !ok || got != 1 {
		t.Fatalf("CNY 7 = (%v, %v), want (1, true)", got, ok)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("rate host hits = %d, want 1 (second conversion must hit the cache)", got)
	}
}

func TestConvertToUSDMergesLiveRatesOverFallback(t *testing.T) {
	server, _ := fxTestServer(t, map[string]float64{"EUR": 0.5})
	useFXTestServer(t, server)

	if got, ok := ConvertToUSD(context.Background(), 10, "EUR"); !ok || got != 20 {
		t.Fatalf("EUR 10 = (%v, %v), want (20, true)", got, ok)
	}
	// GBP is absent from the live table but present in the ECB fallback.
	want := 10 / fallbackRatesPerUSD["GBP"]
	if got, ok := ConvertToUSD(context.Background(), 10, "GBP"); !ok || got != want {
		t.Fatalf("GBP 10 = (%v, %v), want (%v, true)", got, ok, want)
	}
}

func TestConvertToUSDFallsBackOfflineWithRetryBackoff(t *testing.T) {
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(server.Close)
	useFXTestServer(t, server)
	clock := useFXTestClock(t, time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC))

	want := 9.2 / fallbackRatesPerUSD["EUR"]
	if got, ok := ConvertToUSD(context.Background(), 9.2, "EUR"); !ok || got != want {
		t.Fatalf("offline EUR = (%v, %v), want (%v, true)", got, ok, want)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("rate host hits = %d, want 1", got)
	}

	// Inside the retry window the host is not asked again.
	*clock = clock.Add(fxFailRetry - time.Minute)
	if _, ok := ConvertToUSD(context.Background(), 1, "EUR"); !ok {
		t.Fatal("offline conversion must still succeed from the fallback table")
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("rate host hits = %d during backoff, want 1", got)
	}

	// Past the backoff the fetch is retried.
	*clock = clock.Add(2 * time.Minute)
	if _, ok := ConvertToUSD(context.Background(), 1, "EUR"); !ok {
		t.Fatal("offline conversion must still succeed from the fallback table")
	}
	if got := hits.Load(); got != 2 {
		t.Fatalf("rate host hits = %d after backoff, want 2", got)
	}
}

func TestConvertToUSDUnknownCurrency(t *testing.T) {
	server, _ := fxTestServer(t, map[string]float64{"EUR": 0.92})
	useFXTestServer(t, server)

	if got, ok := ConvertToUSD(context.Background(), 5, "XYZ"); ok || got != 0 {
		t.Fatalf("XYZ = (%v, %v), want (0, false)", got, ok)
	}
}

func TestConvertToUSDNilContext(t *testing.T) {
	server, _ := fxTestServer(t, map[string]float64{"EUR": 0.5})
	useFXTestServer(t, server)

	//lint:ignore SA1012 a nil context is the case under test
	if got, ok := ConvertToUSD(nil, 10, "EUR"); !ok || got != 20 { //nolint:staticcheck
		t.Fatalf("nil ctx EUR 10 = (%v, %v), want (20, true)", got, ok)
	}
}

// roundTripFunc adapts a function into an http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}
