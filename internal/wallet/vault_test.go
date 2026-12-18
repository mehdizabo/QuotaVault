package wallet

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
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

func TestVaultLockedWhenAuthenticatorFails(t *testing.T) {
	authErr := errors.New("user cancelled Touch ID")

	// A locked empty vault must not create a master key or write a file.
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	vault.SetAuthenticator(func() error { return authErr })
	err := vault.Save("openrouter", "sk-secret")
	if !errors.Is(err, ErrWalletLocked) {
		t.Fatalf("save with failing authenticator = %v, want ErrWalletLocked", err)
	}
	if !errors.Is(err, authErr) {
		t.Fatalf("save error = %v, want it to wrap the authenticator cause", err)
	}
	if _, err := keys.Load(VaultKeyAccount); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a failed authentication must not store the master key: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a failed authentication must not write the vault: %v", err)
	}

	// A locked existing vault must refuse to decrypt.
	seedKeys := NewMemoryStore()
	seedPath := filepath.Join(t.TempDir(), "seeded.vault")
	if err := NewVaultStore(seedPath, seedKeys).Save("openrouter", "sk-secret"); err != nil {
		t.Fatalf("seed vault: %v", err)
	}
	locked := NewVaultStore(seedPath, seedKeys)
	locked.SetAuthenticator(func() error { return authErr })
	if _, err := locked.Load("openrouter"); !errors.Is(err, ErrWalletLocked) {
		t.Fatalf("load with failing authenticator = %v, want ErrWalletLocked", err)
	} else if !errors.Is(err, authErr) {
		t.Fatalf("load error = %v, want it to wrap the authenticator cause", err)
	}
}

func TestVaultAuthenticatorCalledOnceAndKeyCached(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	calls := 0
	vault.SetAuthenticator(func() error {
		calls++
		return nil
	})

	if err := vault.Save("openrouter", "sk-one"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if calls != 1 {
		t.Fatalf("authenticator calls after save = %d, want 1", calls)
	}
	if got, err := vault.Load("openrouter"); err != nil || got != "sk-one" {
		t.Fatalf("load = %q, %v", got, err)
	}
	if _, err := vault.Load("missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load missing = %v, want ErrNotFound", err)
	}
	if err := vault.Save("deepseek", "sk-two"); err != nil {
		t.Fatalf("save second: %v", err)
	}
	if got, err := vault.Load("deepseek"); err != nil || got != "sk-two" {
		t.Fatalf("load second = %q, %v", got, err)
	}
	if err := vault.Delete("openrouter"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if calls != 1 {
		t.Fatalf("authenticator calls = %d, want 1 (key should stay cached)", calls)
	}
}

func TestVaultLockClearsCachedKey(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	calls := 0
	vault.SetAuthenticator(func() error {
		calls++
		return nil
	})

	if err := vault.Save("openrouter", "sk-one"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if calls != 1 {
		t.Fatalf("authenticator calls = %d, want 1", calls)
	}
	vault.Lock()
	if got, err := vault.Load("openrouter"); err != nil || got != "sk-one" {
		t.Fatalf("load after lock = %q, %v", got, err)
	}
	if calls != 2 {
		t.Fatalf("authenticator calls after Lock = %d, want 2", calls)
	}
	if _, err := vault.Load("openrouter"); err != nil {
		t.Fatalf("second load after lock: %v", err)
	}
	if calls != 2 {
		t.Fatalf("authenticator calls = %d, want 2", calls)
	}
}

func TestVaultConcurrentLoadsShareOneAuthentication(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	vault := NewVaultStore(path, keys)
	if err := vault.Save("openrouter", "sk-one"); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	calls := 0
	vault.SetAuthenticator(func() error {
		calls++
		return nil
	})

	const workers = 8
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := vault.Load("openrouter"); err != nil || got != "sk-one" {
				errs <- errors.New("unexpected load result")
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("authenticator calls for %d parallel loads = %d, want 1", workers, calls)
	}
}

func TestVaultAuthFailureCooldown(t *testing.T) {
	keys := NewMemoryStore()
	path := filepath.Join(t.TempDir(), "wallet.vault")
	if err := NewVaultStore(path, keys).Save("openrouter", "sk-one"); err != nil {
		t.Fatalf("seed save: %v", err)
	}
	vault := NewVaultStore(path, keys)
	authErr := errors.New("user cancelled Touch ID")
	calls := 0
	vault.SetAuthenticator(func() error {
		calls++
		return authErr
	})
	now := time.Unix(1_700_000_000, 0)
	vault.now = func() time.Time { return now }

	if _, err := vault.Load("openrouter"); !errors.Is(err, ErrWalletLocked) {
		t.Fatalf("first locked load = %v, want ErrWalletLocked", err)
	}
	if _, err := vault.Load("openrouter"); !errors.Is(err, ErrWalletLocked) {
		t.Fatalf("second locked load = %v, want ErrWalletLocked", err)
	}
	if calls != 1 {
		t.Fatalf("authenticator calls within cooldown = %d, want 1", calls)
	}
	now = now.Add(authFailureCooldown + time.Second)
	if _, err := vault.Load("openrouter"); !errors.Is(err, ErrWalletLocked) {
		t.Fatalf("load after cooldown = %v, want ErrWalletLocked", err)
	}
	if calls != 2 {
		t.Fatalf("authenticator calls after cooldown = %d, want 2", calls)
	}
}
