package walletprovider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// useFXRates points the wallet's FX lookup at a throwaway Frankfurter-shaped
// server so provider tests never touch the real internet. It returns the hit
// counter, which proves when no conversion was needed.
func useFXRates(t *testing.T, rates map[string]float64) *atomic.Int32 {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_ = json.NewEncoder(w).Encode(map[string]any{"base": "USD", "date": "2026-12-18", "rates": rates})
	}))
	t.Cleanup(server.Close)
	t.Cleanup(wallet.SetFXClientForTest(server.URL, server.Client()))
	return &hits
}

// newCurrencyProvider builds a two-entry wallet whose mock probe reports the
// given balance per endpoint.
func newCurrencyProvider(t *testing.T, first, second wallet.Entry, balances map[string]wallet.Balance) *Provider {
	t.Helper()
	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	source.Set([]wallet.Entry{first, second})
	for _, entry := range source.Entries() {
		if err := store.Save(entry.ID, "sk-"+entry.ID); err != nil {
			t.Fatalf("seed %s: %v", entry.ID, err)
		}
	}
	provider := New(source)
	provider.probe = func(_ context.Context, endpoint, _ string) (wallet.Balance, error) {
		balance, ok := balances[endpoint]
		if !ok {
			return wallet.Balance{}, wallet.ErrNoBalance
		}
		return balance, nil
	}
	return provider
}

func newTestProvider(t *testing.T, balances map[string]float64) (*Provider, *wallet.Source) {
	t.Helper()
	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	source.Set([]wallet.Entry{
		{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"},
		{ID: "deepseek", Label: "DeepSeek", Endpoint: "https://api.deepseek.com"},
	})
	for _, entry := range source.Entries() {
		if err := store.Save(entry.ID, "sk-"+entry.ID); err != nil {
			t.Fatalf("seed %s: %v", entry.ID, err)
		}
	}
	provider := New(source)
	provider.probe = func(_ context.Context, endpoint, secret string) (wallet.Balance, error) {
		if endpoint == "" || secret == "" {
			t.Fatalf("probe called without endpoint or secret")
		}
		amount, ok := balances[endpoint]
		if !ok {
			return wallet.Balance{}, wallet.ErrNoBalance
		}
		return wallet.Balance{Amount: amount, Currency: "USD", Text: wallet.FormatMoney(amount, "USD"), Source: "test"}, nil
	}
	return provider, source
}

// TestRefreshBuildsOneRowPerEntry checks the lane shape: a row per key, the
// figure in the label and the total as the lane's credits.
func TestRefreshBuildsOneRowPerEntry(t *testing.T) {
	hits := useFXRates(t, map[string]float64{"EUR": 0.92})
	provider, _ := newTestProvider(t, map[string]float64{
		"https://openrouter.ai/api/v1": 30,
		"https://api.deepseek.com":     10,
	})
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(snapshot.Limits) != 2 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if snapshot.Limits[0].Label != "OpenRouter $30.00" || snapshot.Limits[1].Label != "DeepSeek $10.00" {
		t.Fatalf("labels = %q, %q", snapshot.Limits[0].Label, snapshot.Limits[1].Label)
	}
	if snapshot.Limits[0].UsedPercent != 75 {
		t.Fatalf("share = %v, want 75", snapshot.Limits[0].UsedPercent)
	}
	if snapshot.Credits == nil || snapshot.Credits.Balance != 40 {
		t.Fatalf("credits = %+v", snapshot.Credits)
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("a USD-only wallet must not look up FX rates, hits = %d", got)
	}
}

// TestRefreshKeepsARowForAnUnreadableService: one failing endpoint must not
// erase the other readings.
func TestRefreshKeepsARowForAnUnreadableService(t *testing.T) {
	provider, _ := newTestProvider(t, map[string]float64{
		"https://api.deepseek.com": 10,
	})
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(snapshot.Limits) != 2 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if snapshot.Limits[0].Label != "OpenRouter" {
		t.Fatalf("unreadable label = %q", snapshot.Limits[0].Label)
	}
	if snapshot.Limits[1].UsedPercent != 100 {
		t.Fatalf("only readable share = %v, want 100", snapshot.Limits[1].UsedPercent)
	}
}

func TestRefreshWithoutEntriesIsLoggedOut(t *testing.T) {
	provider := New(wallet.NewSource(wallet.NewMemoryStore()))
	if _, err := provider.Refresh(context.Background()); err == nil {
		t.Fatal("an empty wallet must report a sign-in error")
	}
	if state := provider.Inspect(context.Background()); state.Status != model.StatusLoggedOut {
		t.Fatalf("state = %+v", state)
	}
}

func TestRefreshRecordsBalancesOnTheSource(t *testing.T) {
	provider, source := newTestProvider(t, map[string]float64{
		"https://api.deepseek.com": 10,
	})
	if _, err := provider.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	balances := source.Balances()
	if len(balances) != 2 {
		t.Fatalf("balances = %+v", balances)
	}
	if balances["deepseek"].Text != "$10.00" || balances["deepseek"].Currency != "USD" || balances["deepseek"].Error != "" {
		t.Fatalf("deepseek balance = %+v", balances["deepseek"])
	}
	if balances["deepseek"].CheckedAt.IsZero() {
		t.Fatal("a reading must carry its timestamp")
	}
	if balances["openrouter"].Error != "no balance API" || balances["openrouter"].Text != "" {
		t.Fatalf("unreadable balance = %+v", balances["openrouter"])
	}
}

// TestRefreshConvertsMixedCurrenciesToUSDTotal: rows keep their own currency,
// but the wallet total and the meter shares are computed in USD.
func TestRefreshConvertsMixedCurrenciesToUSDTotal(t *testing.T) {
	useFXRates(t, map[string]float64{"CNY": 7.0})
	provider := newCurrencyProvider(t,
		wallet.Entry{ID: "deepseek", Label: "DeepSeek", Endpoint: "https://api.deepseek.com"},
		wallet.Entry{ID: "moonshot", Label: "Moonshot", Endpoint: "https://api.moonshot.ai/v1"},
		map[string]wallet.Balance{
			"https://api.deepseek.com":  {Amount: 8, Currency: "CNY", Text: wallet.FormatMoney(8, "CNY"), Source: "deepseek-balance"},
			"https://api.moonshot.ai/v1": {Amount: 2, Currency: "USD", Text: wallet.FormatMoney(2, "USD"), Source: "moonshot-balance"},
		})
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if snapshot.Limits[0].Label != "DeepSeek ¥8.00" || snapshot.Limits[1].Label != "Moonshot $2.00" {
		t.Fatalf("labels = %q, %q", snapshot.Limits[0].Label, snapshot.Limits[1].Label)
	}
	if snapshot.Credits == nil || snapshot.Credits.Currency != "USD" || snapshot.Credits.Balance != 3.14 {
		t.Fatalf("mixed currencies must convert to one USD total: %+v", snapshot.Credits)
	}
	sum := snapshot.Limits[0].UsedPercent + snapshot.Limits[1].UsedPercent
	if sum < 99 || sum > 101 {
		t.Fatalf("USD shares must sum to ~100, got %v (%v + %v)", sum, snapshot.Limits[0].UsedPercent, snapshot.Limits[1].UsedPercent)
	}
}

// TestRefreshConvertsUSDAndEURWallet reproduces the reported case: Bedrock in
// dollars, Google Cloud Credits in euros, one USD total.
func TestRefreshConvertsUSDAndEURWallet(t *testing.T) {
	useFXRates(t, map[string]float64{"EUR": 0.92})
	provider := newCurrencyProvider(t,
		wallet.Entry{ID: "bedrock", Label: "Amazon Bedrock", Endpoint: "https://bedrock.example"},
		wallet.Entry{ID: "gcp", Label: "Google Cloud Credits", Endpoint: "https://gcp.example"},
		map[string]wallet.Balance{
			"https://bedrock.example": {Amount: 199.85, Currency: "USD", Text: wallet.FormatMoney(199.85, "USD"), Source: "aws-budgets"},
			"https://gcp.example":     {Amount: 241.64, Currency: "EUR", Text: wallet.FormatMoney(241.64, "EUR"), Source: "gcp"},
		})
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if snapshot.Limits[0].Label != "Amazon Bedrock $199.85" || snapshot.Limits[1].Label != "Google Cloud Credits €241.64" {
		t.Fatalf("labels = %q, %q", snapshot.Limits[0].Label, snapshot.Limits[1].Label)
	}
	wantTotal := 199.85 + 241.64/0.92
	wantTotal = float64(int(wantTotal*100+0.5)) / 100
	if snapshot.Credits == nil || snapshot.Credits.Currency != "USD" || snapshot.Credits.Balance != wantTotal {
		t.Fatalf("credits = %+v, want USD %v", snapshot.Credits, wantTotal)
	}
	if snapshot.Limits[1].UsedPercent <= snapshot.Limits[0].UsedPercent {
		t.Fatalf("the larger EUR entry must own the larger share: %+v", snapshot.Limits)
	}
}

// TestRefreshConvertsPureEURWallet: a wallet with no USD entry still gets a
// USD total.
func TestRefreshConvertsPureEURWallet(t *testing.T) {
	useFXRates(t, map[string]float64{"EUR": 0.92})
	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	source.Set([]wallet.Entry{{ID: "gcp", Label: "Google Cloud Credits", Endpoint: "https://gcp.example"}})
	if err := store.Save("gcp", "sk-gcp"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	provider := New(source)
	provider.probe = func(context.Context, string, string) (wallet.Balance, error) {
		return wallet.Balance{Amount: 92, Currency: "EUR", Text: wallet.FormatMoney(92, "EUR"), Source: "gcp"}, nil
	}
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if snapshot.Limits[0].Label != "Google Cloud Credits €92.00" {
		t.Fatalf("label = %q", snapshot.Limits[0].Label)
	}
	if snapshot.Credits == nil || snapshot.Credits.Currency != "USD" || snapshot.Credits.Balance != 100 {
		t.Fatalf("credits = %+v, want USD 100", snapshot.Credits)
	}
	if snapshot.Limits[0].UsedPercent != 100 {
		t.Fatalf("single entry share = %v, want 100", snapshot.Limits[0].UsedPercent)
	}
}

func newWebServiceProvider(t *testing.T) (*Provider, *wallet.Source) {
	t.Helper()
	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	source.Set([]wallet.Entry{{ID: "codebyai", Label: "CodeByAI", Endpoint: "https://www.codebyai.net/api/agent/v1"}})
	if err := store.Save("codebyai", "sk-codebyai"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	return New(source), source
}

func TestRefreshMarksAnEntryThatNeedsASignIn(t *testing.T) {
	provider, source := newWebServiceProvider(t)
	if _, err := provider.Refresh(context.Background()); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	state := source.Balances()["codebyai"]
	if !state.SignIn || state.Error != "sign in required" {
		t.Fatalf("state = %+v", state)
	}
}

func TestRefreshReadsAWebServiceThroughTheBrowser(t *testing.T) {
	provider, source := newWebServiceProvider(t)
	provider.SetWebReader(func(context.Context, wallet.WebSupport) (wallet.Page, error) {
		return wallet.Page{Status: 200, Body: []byte(`{"balance":9}`)}, nil
	})
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if len(snapshot.Limits) != 1 || snapshot.Limits[0].Label != "CodeByAI $9.00" {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if state := source.Balances()["codebyai"]; state.SignIn || state.Text != "$9.00" {
		t.Fatalf("state = %+v", state)
	}
}
