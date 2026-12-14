package wallet

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVaultRoundTripPersistsEncrypted(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)

	if _, err := vault.Load("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("empty vault load = %v", err)
	}
	if _, err := keys.Load(VaultKeyAccount); !errors.Is(err, ErrNotFound) {
		t.Fatalf("reading an empty vault must not create a key: %v", err)
	}

	secret := "sk-or-secret-value-123456"
	if err := vault.Save("openrouter", secret); err != nil {
		t.Fatalf("save: %v", err)
	}
	if err := vault.Save("deepseek", "sk-ds-other-secret"); err != nil {
		t.Fatalf("save second: %v", err)
	}
	if got, err := vault.Load("openrouter"); err != nil || got != secret {
		t.Fatalf("load = %q, %v", got, err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read vault file: %v", err)
	}
	if strings.Contains(string(raw), secret) || strings.Contains(string(raw), "sk-ds-other-secret") {
		t.Fatal("the vault file contains a plaintext secret")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat vault: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("vault permissions = %o, want 600", perm)
	}
	if storedKey, err := keys.Load(VaultKeyAccount); err != nil {
		t.Fatalf("master key not stored: %v", err)
	} else if decoded, decodeErr := base64.StdEncoding.DecodeString(storedKey); decodeErr != nil || len(decoded) != vaultKeySize {
		t.Fatalf("master key = %q, %v", storedKey, decodeErr)
	}

	// A fresh instance over the same files decrypts the same secrets.
	reopened := NewVaultStore(path, keys)
	if got, err := reopened.Load("deepseek"); err != nil || got != "sk-ds-other-secret" {
		t.Fatalf("reopened load = %q, %v", got, err)
	}
	if err := reopened.Delete("openrouter"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := reopened.Load("openrouter"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load after delete = %v", err)
	}
	if got, err := reopened.Load("deepseek"); err != nil || got != "sk-ds-other-secret" {
		t.Fatalf("other entry after delete = %q, %v", got, err)
	}
}

func TestVaultRejectsTampering(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	if err := vault.Save("openrouter", "sk-or-secret"); err != nil {
		t.Fatalf("save: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var envelope vaultEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	sealed, err := base64.StdEncoding.DecodeString(envelope.Data)
	if err != nil || len(sealed) == 0 {
		t.Fatalf("decode data: %v", err)
	}
	sealed[0] ^= 0xff
	envelope.Data = base64.StdEncoding.EncodeToString(sealed)
	corrupt, _ := json.Marshal(envelope)
	if err := os.WriteFile(path, corrupt, 0o600); err != nil {
		t.Fatalf("write tampered: %v", err)
	}
	if _, err := vault.Load("openrouter"); !errors.Is(err, ErrVaultCorrupt) {
		t.Fatalf("tampered load = %v, want corrupt", err)
	}
	// A tampered vault must not be overwritten by a save that cannot read it.
	if err := vault.Save("another", "sk-another"); !errors.Is(err, ErrVaultCorrupt) {
		t.Fatalf("save over tampered vault = %v", err)
	}
}

func TestVaultRefusesMissingOrWrongKey(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	if err := vault.Save("openrouter", "sk-or-secret"); err != nil {
		t.Fatalf("save: %v", err)
	}

	emptyKeys := NewMemoryStore()
	if _, err := NewVaultStore(path, emptyKeys).Load("openrouter"); !errors.Is(err, ErrVaultKeyMissing) {
		t.Fatalf("missing key load = %v, want key missing", err)
	}
	if _, err := emptyKeys.Load(VaultKeyAccount); !errors.Is(err, ErrNotFound) {
		t.Fatal("a missing key must not be regenerated over an existing vault")
	}

	wrongKeys := NewMemoryStore()
	if err := wrongKeys.Save(VaultKeyAccount, base64.StdEncoding.EncodeToString([]byte(strings.Repeat("k", vaultKeySize)))); err != nil {
		t.Fatalf("seed wrong key: %v", err)
	}
	if _, err := NewVaultStore(path, wrongKeys).Load("openrouter"); !errors.Is(err, ErrVaultCorrupt) {
		t.Fatalf("wrong key load = %v, want corrupt", err)
	}

	brokenKeys := NewMemoryStore()
	if err := brokenKeys.Save(VaultKeyAccount, "not-base64"); err != nil {
		t.Fatalf("seed broken key: %v", err)
	}
	if _, err := NewVaultStore(path, brokenKeys).Load("openrouter"); !errors.Is(err, ErrVaultKeyCorrupt) {
		t.Fatalf("broken key load = %v, want key corrupt", err)
	}
}

func TestVaultMigratesLegacyKeychainEntries(t *testing.T) {
	legacy := NewMemoryStore()
	for id, secret := range map[string]string{
		"openrouter": "sk-or-legacy",
		"deepseek":   "sk-ds-legacy",
		"orphan":     "sk-orphan",
	} {
		if err := legacy.Save(id, secret); err != nil {
			t.Fatalf("seed legacy %s: %v", id, err)
		}
	}
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	entries := []Entry{
		{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"},
		{ID: "deepseek", Label: "DeepSeek", Endpoint: "https://api.deepseek.com"},
		{ID: "never-stored", Label: "Never", Endpoint: "https://example.com"},
	}

	moved, err := vault.MigrateLegacy(legacy, entries)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if moved != 2 {
		t.Fatalf("moved = %d, want 2", moved)
	}
	if got, err := vault.Load("openrouter"); err != nil || got != "sk-or-legacy" {
		t.Fatalf("vault load = %q, %v", got, err)
	}
	if _, err := legacy.Load("openrouter"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy copy survived: %v", err)
	}
	if _, err := legacy.Load("deepseek"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("legacy copy survived: %v", err)
	}
	if got, err := legacy.Load("orphan"); err != nil || got != "sk-orphan" {
		t.Fatalf("an unlisted legacy id was touched: %q, %v", got, err)
	}
	if moved, err := vault.MigrateLegacy(legacy, entries); err != nil || moved != 0 {
		t.Fatalf("second migrate = %d, %v; want 0, nil", moved, err)
	}
}
