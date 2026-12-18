package wailsapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/aiassistant"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

func TestAIServiceDisabledByDefault(t *testing.T) {
	service, _ := newPersistentService(t)
	status := service.GetAIStatus()
	if status.Enabled {
		t.Fatal("AI assistant must be disabled by default")
	}
	if len(status.FreeProviders) == 0 {
		t.Fatal("expected curated free providers catalog")
	}
	if _, err := service.ExtractWalletBalanceWithAI("any", "Balance: $5.00"); !errors.Is(err, ErrAIDisabled) {
		t.Fatalf("err = %v, want ErrAIDisabled", err)
	}
}

func TestAIServicePreviewAndConfirmedBalanceFlow(t *testing.T) {
	mockLLM := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/chat/completions" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"found\":true,\"amount\":23.45,\"currency\":\"EUR\",\"confidence\":\"high\",\"note\":\"Found available balance\"}"}}]}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer mockLLM.Close()

	store := wallet.NewMemoryStore()
	source := wallet.NewSource(store)
	service, path := newPersistentService(t)
	service.walletStore = store
	service.walletBalances = source
	service.aiClient = &aiassistant.Client{
		HTTPClient: mockLLM.Client(),
		OllamaURL:  "http://127.0.0.1:1",
		LookPath:   func(string) (string, error) { return "", errors.New("not found") },
	}

	if _, err := service.SaveWalletEntry("Strange Provider", mockLLM.URL+"/v1", "sk-secret-key-999999999"); err != nil {
		t.Fatalf("save wallet entry: %v", err)
	}
	cfg := service.GetSnapshot().Config
	cfg.AIEnabled = true
	cfg.AISourceKind = aiassistant.SourceVault
	cfg.AIWalletEntryID = "strange-provider"
	cfg.AIModel = "test-model"
	if _, err := service.UpdateConfig(cfg); err != nil {
		t.Fatalf("enable AI: %v", err)
	}

	raw := "Account: user@example.com\nAPI Key: sk-live-secret-abcdef123456\nAvailable Balance: €23.45\n"
	preview := service.PreviewAISanitize(raw)
	if strings.Contains(preview.Cleaned, "user@example.com") || strings.Contains(preview.Cleaned, "sk-live-secret") {
		t.Fatalf("preview leaked sensitive data: %q", preview.Cleaned)
	}

	extracted, err := service.ExtractWalletBalanceWithAI("strange-provider", raw)
	if err != nil {
		t.Fatalf("extract balance: %v", err)
	}
	if !extracted.Found || extracted.Amount != 23.45 || extracted.Currency != "EUR" {
		t.Fatalf("unexpected extraction: %+v", extracted)
	}
	// Extraction must NOT auto-save before user confirmation.
	if _, exists := service.GetSnapshot().Config.WalletManualBalances["strange-provider"]; exists {
		t.Fatal("extraction must not auto-save before user confirmation")
	}

	// Now confirm and save.
	snap, err := service.SaveConfirmedWalletBalance("strange-provider", 23.45, "EUR")
	if err != nil {
		t.Fatalf("save confirmed balance: %v", err)
	}
	bal, ok := snap.WalletBalances["strange-provider"]
	if !ok || bal.Source != "ai-verified" || bal.Amount != 23.45 || bal.Currency != "EUR" {
		t.Fatalf("snapshot balance = %+v (ok=%v), want ai-verified 23.45 EUR", bal, ok)
	}

	reloaded := loadStored(t, path)
	if got, ok := reloaded.WalletManualBalances["strange-provider"]; !ok || got.Amount != 23.45 {
		t.Fatalf("persisted manual balances = %+v", reloaded.WalletManualBalances)
	}

	// Clear confirmed balance.
	if _, err := service.ClearConfirmedWalletBalance("strange-provider"); err != nil {
		t.Fatalf("clear confirmed balance: %v", err)
	}
	reloaded = loadStored(t, path)
	if _, ok := reloaded.WalletManualBalances["strange-provider"]; ok {
		t.Fatalf("expected manual balance to be removed, got %+v", reloaded.WalletManualBalances)
	}
	_ = context.Background()
	_ = settings.Default()
}
