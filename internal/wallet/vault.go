package wallet

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	// VaultKeyAccount names the keychain item holding the vault master key.
	// Leading underscores keep it outside the slug space of entry ids, so no
	// crafted label can collide with it.
	VaultKeyAccount = "__quotavault_vault_key__"
	vaultVersion    = 1
	vaultAAD        = "quotavault-wallet-vault-v1"
	vaultKeySize    = 32
	// authFailureCooldown keeps a cancelled unlock prompt from being retried
	// on every parallel provider load at startup.
	authFailureCooldown = 10 * time.Second
)

var (
	// ErrVaultCorrupt means the vault file failed authentication: it was
	// tampered with, truncated, or encrypted under another key.
	ErrVaultCorrupt = errors.New("wallet: the encrypted vault could not be decrypted")
	// ErrVaultKeyMissing means a vault file exists but its key does not.
	ErrVaultKeyMissing = errors.New("wallet: the vault key is missing from the keychain")
	// ErrVaultKeyCorrupt means the keychain holds something that is not a
	// 256-bit vault key.
	ErrVaultKeyCorrupt = errors.New("wallet: the vault key in the keychain is invalid")
	// ErrWalletLocked means the vault's authentication gate (Touch ID on
	// macOS) refused to unlock the master key.
	ErrWalletLocked = errors.New("wallet: the vault is locked")
)

// VaultStore keeps every saved secret inside one AES-256-GCM encrypted file.
// The 256-bit key decrypting it lives in the OS keychain (Apple Keychain on
// macOS, Credential Manager on Windows, Secret Service on Linux), so neither
// the vault file nor settings.json ever carries a readable key.
type VaultStore struct {
	path string
	keys Store
	mu   sync.Mutex

	// authMu serializes the unlock gate and the in-memory key cache, so
	// parallel loads share one authentication prompt.
	authMu        sync.Mutex
	authenticator func() error
	cachedKey     []byte
	authFailErr   error
	authFailedAt  time.Time
	now           func() time.Time
}

// NewVaultStore builds the encrypted store at path, using keys only for the
// single master-key item.
func NewVaultStore(path string, keys Store) *VaultStore {
	return &VaultStore{path: path, keys: keys}
}

// SetAuthenticator installs the gate that must succeed before the master key
// is read or generated (Touch ID on macOS). With a nil function the vault is
// unguarded, as before.
func (v *VaultStore) SetAuthenticator(fn func() error) {
	v.authMu.Lock()
	defer v.authMu.Unlock()
	v.authenticator = fn
	v.clearKeyLocked()
	v.authFailErr = nil
	v.authFailedAt = time.Time{}
}

// Lock forgets the cached master key, so the next operation authenticates
// again.
func (v *VaultStore) Lock() {
	v.authMu.Lock()
	defer v.authMu.Unlock()
	v.clearKeyLocked()
	v.authFailErr = nil
	v.authFailedAt = time.Time{}
}

func (v *VaultStore) clearKeyLocked() {
	for i := range v.cachedKey {
		v.cachedKey[i] = 0
	}
	v.cachedKey = nil
}

func (v *VaultStore) currentTime() time.Time {
	if v.now != nil {
		return v.now()
	}
	return time.Now()
}

type vaultEnvelope struct {
	Version int    `json:"version"`
	Nonce   string `json:"nonce"`
	Data    string `json:"data"`
}

// Save encrypts and writes one secret into the vault.
func (v *VaultStore) Save(id, secret string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("wallet: an entry id is required")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	secrets, err := v.readLocked()
	if err != nil {
		return err
	}
	secrets[id] = secret
	return v.writeLocked(secrets)
}

// Load decrypts the vault and returns one secret.
func (v *VaultStore) Load(id string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	secrets, err := v.readLocked()
	if err != nil {
		return "", err
	}
	secret, ok := secrets[id]
	if !ok {
		return "", ErrNotFound
	}
	return secret, nil
}

// Delete removes one secret from the vault.
func (v *VaultStore) Delete(id string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	secrets, err := v.readLocked()
	if err != nil {
		return err
	}
	if _, ok := secrets[id]; !ok {
		return nil
	}
	delete(secrets, id)
	return v.writeLocked(secrets)
}

// MigrateLegacy moves secrets stored one-by-one in an older Store (the
// per-entry keychain layout) into the vault, then deletes the old copies so
// no plaintext keychain item is left behind. Only ids named by entries are
// touched.
func (v *VaultStore) MigrateLegacy(legacy Store, entries []Entry) (int, error) {
	if legacy == nil {
		return 0, nil
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	secrets, err := v.readLocked()
	if err != nil {
		return 0, err
	}
	moved := 0
	legacyIDs := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.ID == "" || entry.ID == VaultKeyAccount {
			continue
		}
		if existing, ok := secrets[entry.ID]; !ok || strings.TrimSpace(existing) == "" {
			secret, loadErr := legacy.Load(entry.ID)
			switch {
			case loadErr == nil && strings.TrimSpace(secret) != "":
				secrets[entry.ID] = secret
				moved++
			case loadErr == nil || errors.Is(loadErr, ErrNotFound):
				continue
			default:
				return 0, loadErr
			}
		}
		legacyIDs = append(legacyIDs, entry.ID)
	}
	if moved > 0 {
		if err := v.writeLocked(secrets); err != nil {
			return 0, err
		}
	}
	for _, id := range legacyIDs {
		_ = legacy.Delete(id)
	}
	return moved, nil
}

func (v *VaultStore) readLocked() (map[string]string, error) {
	raw, err := os.ReadFile(v.path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("wallet: read vault: %w", err)
	}
	var envelope vaultEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, ErrVaultCorrupt
	}
	if envelope.Version != vaultVersion {
		return nil, ErrVaultCorrupt
	}
	nonce, err := base64.StdEncoding.DecodeString(envelope.Nonce)
	if err != nil || len(nonce) != 12 {
		return nil, ErrVaultCorrupt
	}
	data, err := base64.StdEncoding.DecodeString(envelope.Data)
	if err != nil {
		return nil, ErrVaultCorrupt
	}
	aead, err := v.aeadLocked()
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nonce, data, []byte(vaultAAD))
	if err != nil {
		return nil, ErrVaultCorrupt
	}
	var secrets map[string]string
	if err := json.Unmarshal(plain, &secrets); err != nil {
		return nil, ErrVaultCorrupt
	}
	if secrets == nil {
		secrets = map[string]string{}
	}
	return secrets, nil
}

func (v *VaultStore) writeLocked(secrets map[string]string) error {
	aead, err := v.aeadLocked()
	if err != nil {
		return err
	}
	plain, err := json.Marshal(secrets)
	if err != nil {
		return err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	sealed := aead.Seal(nil, nonce, plain, []byte(vaultAAD))
	envelope := vaultEnvelope{
		Version: vaultVersion,
		Nonce:   base64.StdEncoding.EncodeToString(nonce),
		Data:    base64.StdEncoding.EncodeToString(sealed),
	}
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(v.path), 0o700); err != nil {
		return fmt.Errorf("wallet: create vault directory: %w", err)
	}
	temp := v.path + ".tmp"
	file, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("wallet: write vault: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		_ = os.Remove(temp)
		return err
	}
	if _, err := file.Write(encoded); err != nil {
		_ = file.Close()
		_ = os.Remove(temp)
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		_ = os.Remove(temp)
		return err
	}
	if err := file.Close(); err != nil {
		_ = os.Remove(temp)
		return err
	}
	if err := os.Rename(temp, v.path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

func (v *VaultStore) aeadLocked() (cipher.AEAD, error) {
	key, err := v.masterKeyLocked()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func (v *VaultStore) masterKeyLocked() ([]byte, error) {
	v.authMu.Lock()
	defer v.authMu.Unlock()
	if len(v.cachedKey) == vaultKeySize {
		return append([]byte(nil), v.cachedKey...), nil
	}
	if v.authenticator != nil {
		if !v.authFailedAt.IsZero() && v.currentTime().Sub(v.authFailedAt) < authFailureCooldown {
			return nil, fmt.Errorf("%w: %w", ErrWalletLocked, v.authFailErr)
		}
		if err := v.authenticator(); err != nil {
			v.authFailErr = err
			v.authFailedAt = v.currentTime()
			return nil, fmt.Errorf("%w: %w", ErrWalletLocked, err)
		}
		v.authFailErr = nil
		v.authFailedAt = time.Time{}
	}
	key, err := v.loadOrCreateMasterKeyLocked()
	if err != nil {
		return nil, err
	}
	v.cachedKey = append([]byte(nil), key...)
	return key, nil
}

func (v *VaultStore) loadOrCreateMasterKeyLocked() ([]byte, error) {
	encoded, err := v.keys.Load(VaultKeyAccount)
	if err == nil {
		key, decodeErr := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
		if decodeErr != nil || len(key) != vaultKeySize {
			return nil, ErrVaultKeyCorrupt
		}
		return key, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	// A vault file without its key cannot be decrypted: generating a fresh key
	// would silently orphan every saved secret, so refuse instead.
	if _, statErr := os.Stat(v.path); statErr == nil {
		return nil, ErrVaultKeyMissing
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return nil, statErr
	}
	key := make([]byte, vaultKeySize)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	if err := v.keys.Save(VaultKeyAccount, base64.StdEncoding.EncodeToString(key)); err != nil {
		return nil, err
	}
	return key, nil
}
