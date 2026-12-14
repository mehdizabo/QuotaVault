package opencode

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	shared "github.com/mehdizabo/QuotaVault/internal/provider"
	"github.com/mehdizabo/QuotaVault/internal/security"

	_ "modernc.org/sqlite"
)

const (
	// opencodeDataDir is the per-user directory the opencode CLI keeps its
	// shared state in on every platform QuotaVault ships for.
	opencodeDataDir = ".local/share/opencode"
	databaseName    = "opencode.db"
	authFileName    = "auth.json"

	// apiKeyEnvironment names the environment variable that holds a token when
	// neither the database nor the auth file carries one.
	apiKeyEnvironment = "OPENCODE_API_KEY"

	credentialQueryTimeout = 3 * time.Second
	maxCredentialFilePath  = security.DefaultMaxJSONSize
)

// credentialQuery prefers the dedicated Go integration over the shared
// opencode account, then the most recently active row. The column order and
// the touch of `active DESC` are the selector the CLI itself applies.
const credentialQuery = `
SELECT value
FROM credential
WHERE integration_id IN ('opencode-go', 'opencode')
ORDER BY CASE integration_id WHEN 'opencode-go' THEN 0 ELSE 1 END, active DESC
`

var (
	errCredentialInvalid     = errors.New("opencode credential is invalid")
	errCredentialUnavailable = errors.New("opencode credential is unavailable")
)

// Credential is the token this provider borrows. QuotaVault never rotates it:
// the opencode CLI owns the refresh, and racing it would break both.
type Credential struct {
	Token  string
	Source string
}

// storedCredential is the JSON document the CLI writes into the credential
// table and the auth file. An OAuth row carries `access` plus refresh fields;
// an API-key row carries `key`. Every shape is read here, but only the token
// survives.
type storedCredential struct {
	Access string `json:"access"`
	Key    string `json:"key"`
	APIKey string `json:"apiKey"`
	Token  string `json:"token"`
}

func (c storedCredential) token() string {
	for _, candidate := range []string{c.Access, c.Key, c.APIKey, c.Token} {
		if value := strings.TrimSpace(candidate); value != "" {
			return value
		}
	}
	return ""
}

// DefaultDatabasePath returns the credential database location for this user.
func DefaultDatabasePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, opencodeDataDir, databaseName)
}

// DefaultAuthFilePath returns the legacy credential file location for this
// user. It predates the database and is still the only source on older CLIs.
func DefaultAuthFilePath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, opencodeDataDir, authFileName)
}

func (p *Provider) credential() (Credential, error) {
	return resolveCredential(p.databasePath, p.authFilePath, p.lookupEnv)
}

// resolveCredential walks the three sources in priority order and returns the
// first token it finds: the SQLite database, then the auth file, then the
// environment. A source that is simply absent is not an error; a source that
// is present but broken is remembered so the caller can tell "signed out"
// apart from "cannot read the credential store".
func resolveCredential(databasePath, authFilePath string, lookupEnv func(string) string) (Credential, error) {
	var failures []error

	token, err := credentialFromDatabase(databasePath)
	switch {
	case err != nil:
		failures = append(failures, err)
	case token != "":
		return Credential{Token: token, Source: databaseName}, nil
	}

	token, err = credentialFromAuthFile(authFilePath)
	switch {
	case err != nil:
		failures = append(failures, err)
	case token != "":
		return Credential{Token: token, Source: authFileName}, nil
	}

	if lookupEnv != nil {
		if token := strings.TrimSpace(lookupEnv(apiKeyEnvironment)); token != "" {
			return Credential{Token: token, Source: apiKeyEnvironment}, nil
		}
	}

	for _, failure := range failures {
		if errors.Is(failure, errCredentialInvalid) {
			return Credential{}, errCredentialInvalid
		}
	}
	if len(failures) > 0 {
		return Credential{}, errCredentialUnavailable
	}
	return Credential{}, shared.ErrNotLoggedIn
}

func credentialFromDatabase(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	if _, err := os.Stat(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", errCredentialUnavailable
	}
	// A read-only URI keeps a running opencode from ever being locked or
	// modified by this read.
	database, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return "", errCredentialUnavailable
	}
	defer database.Close()
	database.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), credentialQueryTimeout)
	defer cancel()
	rows, err := database.QueryContext(ctx, credentialQuery)
	if err != nil {
		return "", errCredentialUnavailable
	}
	defer rows.Close()

	foundInvalid := false
	for rows.Next() {
		var value string
		if err := rows.Scan(&value); err != nil {
			return "", errCredentialUnavailable
		}
		var entry storedCredential
		if json.Unmarshal([]byte(value), &entry) != nil {
			foundInvalid = true
			continue
		}
		if token := entry.token(); token != "" {
			return token, nil
		}
	}
	if err := rows.Err(); err != nil {
		return "", errCredentialUnavailable
	}
	if foundInvalid {
		return "", errCredentialInvalid
	}
	return "", nil
}

func credentialFromAuthFile(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", errCredentialUnavailable
	}
	if len(raw) == 0 || int64(len(raw)) > maxCredentialFilePath {
		return "", errCredentialInvalid
	}
	var entries map[string]storedCredential
	if json.Unmarshal(raw, &entries) != nil {
		return "", errCredentialInvalid
	}
	for _, key := range credentialIntegrationOrder(entries) {
		if token := entries[key].token(); token != "" {
			return token, nil
		}
	}
	return "", nil
}

// credentialIntegrationOrder names the integrations that carry a usable token,
// dedicated Go integration first. Any other entry is ignored: a token for a
// different provider would fail against this endpoint.
func credentialIntegrationOrder(entries map[string]storedCredential) []string {
	order := make([]string, 0, 2)
	for _, key := range []string{"opencode-go", "opencode"} {
		if _, ok := entries[key]; ok {
			order = append(order, key)
		}
	}
	return order
}

// readOnlyDSN builds the file URI SQLite can open without write access.
// immutable=0 is deliberate: the database is live and may change under us
// through its WAL, so it must not be treated as a static file.
func readOnlyDSN(path string) string {
	absolute, err := filepath.Abs(path)
	if err != nil {
		absolute = path
	}
	uri := url.URL{Scheme: "file", Path: absolute}
	query := uri.Query()
	query.Set("mode", "ro")
	query.Set("immutable", "0")
	uri.RawQuery = query.Encode()
	return uri.String()
}
