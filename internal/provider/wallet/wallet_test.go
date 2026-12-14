package walletprovider

import (
	"context"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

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

func TestRefreshFormatsCurrenciesAndSkipsMixedTotal(t *testing.T) {
	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	source.Set([]wallet.Entry{
		{ID: "deepseek", Label: "DeepSeek", Endpoint: "https://api.deepseek.com"},
		{ID: "moonshot", Label: "Moonshot", Endpoint: "https://api.moonshot.ai/v1"},
	})
	for _, id := range []string{"deepseek", "moonshot"} {
		if err := store.Save(id, "sk-"+id); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	provider := New(source)
	provider.probe = func(_ context.Context, endpoint, _ string) (wallet.Balance, error) {
		if endpoint == "https://api.deepseek.com" {
			return wallet.Balance{Amount: 8, Currency: "CNY", Text: wallet.FormatMoney(8, "CNY"), Source: "deepseek-balance"}, nil
		}
		return wallet.Balance{Amount: 2, Currency: "USD", Text: wallet.FormatMoney(2, "USD"), Source: "moonshot-balance"}, nil
	}
	snapshot, err := provider.Refresh(context.Background())
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if snapshot.Limits[0].Label != "DeepSeek ¥8.00" || snapshot.Limits[1].Label != "Moonshot $2.00" {
		t.Fatalf("labels = %q, %q", snapshot.Limits[0].Label, snapshot.Limits[1].Label)
	}
	if snapshot.Credits != nil {
		t.Fatalf("mixed currencies must not become one total: %+v", snapshot.Credits)
	}
}
