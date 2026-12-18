package wailsapp

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// openWalletStore builds the encrypted wallet vault next to settings.json and
// folds any secrets still in the older per-entry keychain layout into it. When
// no config directory can be resolved it falls back to the keychain store so
// keys stay reachable.
func openWalletStore(entries []wallet.Entry, language string) wallet.Store {
	keychain := wallet.NewKeyringStore(appID)
	configDir, err := os.UserConfigDir()
	if err != nil {
		slog.Warn("wallet vault unavailable, storing keys in the system keychain", "error", err)
		return keychain
	}
	vault := wallet.NewVaultStore(filepath.Join(configDir, "QuotaVault", "wallet.vault"), keychain)
	reason := "unlock the API key vault"
	if strings.HasPrefix(strings.ToLower(language), "it") {
		reason = "sbloccare il vault delle chiavi API"
	}
	vault.SetAuthenticator(func() error {
		return wallet.AuthenticateBiometric(reason)
	})
	moved, err := vault.MigrateLegacy(keychain, entries)
	if err != nil {
		slog.Warn("wallet key migration failed", "error", err)
	} else if moved > 0 {
		slog.Info("wallet entries moved into the encrypted vault", "count", moved)
	}
	return vault
}
