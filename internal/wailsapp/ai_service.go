package wailsapp

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/aiassistant"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// ErrAIDisabled is returned when an AI action runs while the assistant is off.
var ErrAIDisabled = errors.New("AI assistant is disabled")

// AIStatusDTO describes the current 3-level local AI configuration, the curated
// free-tier provider catalog, and all detected local/vault sources.
type AIStatusDTO struct {
	Enabled               bool                       `json:"enabled"`
	SelectedSource        string                     `json:"selectedSource"`
	SelectedWalletEntryID string                     `json:"selectedWalletEntryId"`
	SelectedModel         string                     `json:"selectedModel"`
	FreeProviders         []aiassistant.FreeProvider `json:"freeProviders"`
	Sources               []aiassistant.SourceInfo   `json:"sources"`
}

func (s *Service) aiClientOrDefault() *aiassistant.Client {
	if s.aiClient != nil {
		return s.aiClient
	}
	return aiassistant.NewClient()
}

func cloudConfigFrom(config settings.Config) aiassistant.CloudConfig {
	return aiassistant.CloudConfig{
		BedrockRegion:  config.AIBedrockRegion,
		VertexProject:  config.AIVertexProject,
		VertexLocation: config.AIVertexLocation,
	}
}

// GetAIStatus returns the AI toggle state, curated free providers, and live
// discovery of Vault entries, local CLIs, Ollama, and cloud providers.
func (s *Service) GetAIStatus() AIStatusDTO {
	s.mu.RLock()
	config := s.config
	s.mu.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sources := s.aiClientOrDefault().DiscoverSourcesWithCloud(ctx, config.WalletEntries, cloudConfigFrom(config))
	return AIStatusDTO{
		Enabled:               config.AIEnabled,
		SelectedSource:        config.AISourceKind,
		SelectedWalletEntryID: config.AIWalletEntryID,
		SelectedModel:         config.AIModel,
		FreeProviders:         aiassistant.FreeProviders(),
		Sources:               sources,
	}
}

// ListAIModels fetches the live model list for the chosen level/source.
func (s *Service) ListAIModels(sourceKind, walletEntryID string) ([]aiassistant.ModelInfo, error) {
	s.mu.RLock()
	config := s.config
	store := s.walletStore
	s.mu.RUnlock()

	var entry *wallet.Entry
	if sourceKind == aiassistant.SourceVault {
		for i := range config.WalletEntries {
			if config.WalletEntries[i].ID == walletEntryID {
				copyEntry := config.WalletEntries[i]
				entry = &copyEntry
				break
			}
		}
		if entry == nil {
			return nil, wallet.ErrNotFound
		}
		if store == nil {
			return nil, ErrWalletUnavailable
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return s.aiClientOrDefault().ListModelsWithCloud(ctx, sourceKind, entry, store, cloudConfigFrom(config))
}

// PreviewAISanitize runs the local PII/key scrubber and returns the exact
// sanitized snippet that would be sent to the user's chosen model.
func (s *Service) PreviewAISanitize(rawText string) aiassistant.SanitizeResult {
	return aiassistant.SanitizeForBalance(rawText)
}

// ExtractWalletBalanceWithAI sanitizes rawText locally and asks the user's
// configured AI source to extract the spendable wallet balance. It never
// saves the result automatically: the user must confirm it first.
func (s *Service) ExtractWalletBalanceWithAI(walletEntryID, rawText string) (aiassistant.BalanceExtraction, error) {
	s.mu.RLock()
	config := s.config
	store := s.walletStore
	s.mu.RUnlock()

	if !config.AIEnabled {
		return aiassistant.BalanceExtraction{}, ErrAIDisabled
	}

	// Ensure the target wallet entry exists so results always anchor to a real row.
	targetExists := false
	for _, entry := range config.WalletEntries {
		if entry.ID == walletEntryID {
			targetExists = true
			break
		}
	}
	if !targetExists {
		return aiassistant.BalanceExtraction{}, wallet.ErrNotFound
	}

	var aiEntry *wallet.Entry
	if config.AISourceKind == aiassistant.SourceVault {
		for i := range config.WalletEntries {
			if config.WalletEntries[i].ID == config.AIWalletEntryID {
				copyEntry := config.WalletEntries[i]
				aiEntry = &copyEntry
				break
			}
		}
		if aiEntry == nil {
			return aiassistant.BalanceExtraction{}, aiassistant.ErrNoWalletEntry
		}
		if store == nil {
			return aiassistant.BalanceExtraction{}, ErrWalletUnavailable
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	return s.aiClientOrDefault().ExtractBalance(ctx, aiassistant.ExtractRequest{
		SourceKind:  config.AISourceKind,
		WalletEntry: aiEntry,
		Store:       store,
		Model:       config.AIModel,
		RawText:     rawText,
		Cloud:       cloudConfigFrom(config),
	})
}

// SaveConfirmedWalletBalance persists a user-verified balance (after the
// mandatory "check if it's right" step) for a wallet entry and refreshes the
// wallet lane immediately.
func (s *Service) SaveConfirmedWalletBalance(walletEntryID string, amount float64, currency string) (AppSnapshot, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) {
		return s.GetSnapshot(), errors.New("invalid balance amount")
	}
	cur := strings.ToUpper(strings.TrimSpace(currency))
	if cur == "" {
		cur = "USD"
	}
	if len(cur) > 10 {
		cur = cur[:10]
	}

	s.walletMu.Lock()
	defer s.walletMu.Unlock()

	s.mu.RLock()
	config := s.config
	s.mu.RUnlock()

	found := false
	for _, entry := range config.WalletEntries {
		if entry.ID == walletEntryID {
			found = true
			break
		}
	}
	if !found {
		return s.GetSnapshot(), wallet.ErrNotFound
	}

	now := s.now().UTC()
	nextManual := make(map[string]wallet.ManualBalance, len(config.WalletManualBalances)+1)
	for id, item := range config.WalletManualBalances {
		nextManual[id] = item
	}
	nextManual[walletEntryID] = wallet.ManualBalance{
		Amount:    amount,
		Currency:  cur,
		Source:    "ai-verified",
		UpdatedAt: now.Format(time.RFC3339),
	}
	config.WalletManualBalances = nextManual

	if err := s.applyConfig(config.Validated()); err != nil {
		return s.GetSnapshot(), err
	}
	if s.walletBalances != nil {
		s.walletBalances.ClearProposal(walletEntryID)
		s.walletBalances.RecordBalance(walletEntryID, wallet.BalanceState{
			Amount:    amount,
			Currency:  cur,
			Text:      wallet.FormatMoney(amount, cur),
			Source:    "ai-verified",
			CheckedAt: now,
		})
	}
	if s.walletRepair != nil {
		s.walletRepair.Forget(walletEntryID)
	}
	snapshot := s.publish()
	s.refreshWalletLane()
	return snapshot, nil
}

// ClearConfirmedWalletBalance removes a stored manual/AI-verified balance
// fallback for a wallet entry and triggers a fresh probe.
func (s *Service) ClearConfirmedWalletBalance(walletEntryID string) (AppSnapshot, error) {
	s.walletMu.Lock()
	defer s.walletMu.Unlock()

	s.mu.RLock()
	config := s.config
	s.mu.RUnlock()

	if len(config.WalletManualBalances) > 0 {
		nextManual := make(map[string]wallet.ManualBalance, len(config.WalletManualBalances))
		for id, item := range config.WalletManualBalances {
			if id == walletEntryID {
				continue
			}
			nextManual[id] = item
		}
		config.WalletManualBalances = nextManual
		if err := s.applyConfig(config.Validated()); err != nil {
			return s.GetSnapshot(), err
		}
	}
	if s.walletBalances != nil {
		s.walletBalances.ClearProposal(walletEntryID)
	}
	if s.walletRepair != nil {
		s.walletRepair.Forget(walletEntryID)
	}
	snapshot := s.publish()
	s.refreshWalletLane()
	return snapshot, nil
}

// DismissWalletBalanceProposal clears a pending AI self-healing balance
// proposal for a wallet entry without saving it and suppresses re-proposing the
// same broken page during the repair cooldown.
func (s *Service) DismissWalletBalanceProposal(walletEntryID string) (AppSnapshot, error) {
	if strings.TrimSpace(walletEntryID) == "" {
		return s.GetSnapshot(), wallet.ErrNotFound
	}
	if s.walletBalances != nil {
		s.walletBalances.ClearProposal(walletEntryID)
	}
	if s.walletRepair != nil {
		s.walletRepair.Dismiss(walletEntryID)
	}
	return s.publish(), nil
}

// extractForRepair is the RepairExtractor wired into the wallet lane when a
// WebView or API balance parser fails on a healthy 2xx response. It runs ONLY
// when the user explicitly enabled and configured the local AI assistant, and
// always passes the raw response through aiassistant.SanitizeForBalance first.
func (s *Service) extractForRepair(ctx context.Context, rawText string) (wallet.BalanceProposal, bool, error) {
	if s == nil {
		return wallet.BalanceProposal{}, false, nil
	}
	s.mu.RLock()
	config := s.config
	store := s.walletStore
	s.mu.RUnlock()

	if !config.AIEnabled || strings.TrimSpace(config.AISourceKind) == "" || strings.TrimSpace(config.AIModel) == "" {
		return wallet.BalanceProposal{}, false, nil
	}

	var aiEntry *wallet.Entry
	if config.AISourceKind == aiassistant.SourceVault {
		for i := range config.WalletEntries {
			if config.WalletEntries[i].ID == config.AIWalletEntryID {
				copyEntry := config.WalletEntries[i]
				aiEntry = &copyEntry
				break
			}
		}
		if aiEntry == nil || store == nil {
			return wallet.BalanceProposal{}, false, nil
		}
	}

	res, err := s.aiClientOrDefault().ExtractBalance(ctx, aiassistant.ExtractRequest{
		SourceKind:  config.AISourceKind,
		WalletEntry: aiEntry,
		Store:       store,
		Model:       config.AIModel,
		RawText:     rawText,
		Cloud:       cloudConfigFrom(config),
	})
	if err != nil || !res.Found {
		return wallet.BalanceProposal{}, false, err
	}
	return wallet.BalanceProposal{
		Amount:     res.Amount,
		Currency:   res.Currency,
		Confidence: res.Confidence,
		Note:       res.Note,
		ModelUsed:  res.ModelUsed,
		SourceUsed: res.SourceUsed,
	}, true, nil
}

// GetCloudConnections probes local AWS Bedrock and Google Vertex AI CLI/token
// connection status in parallel so the Connections settings pane can display
// live status and 1-click OAuth/SSO login triggers.
func (s *Service) GetCloudConnections() []aiassistant.CloudConnectionStatus {
	s.mu.RLock()
	config := s.config
	s.mu.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	return s.aiClientOrDefault().ProbeCloudConnections(ctx, cloudConfigFrom(config))
}

// StartCloudLogin launches the official local CLI browser login flow
// (`aws sso login` for bedrock, `gcloud auth application-default login` for
// vertex) in a detached process without blocking Wails.
func (s *Service) StartCloudLogin(provider string) (aiassistant.CloudLoginResult, error) {
	return aiassistant.StartCloudLogin(provider)
}
