package opencode

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

type credentialRow struct {
	id            string
	integrationID string
	value         string
	active        int
}

func writeCredentialFile(path string, data []byte) error {
	return os.WriteFile(path, data, 0o600)
}

// writeCredentialDatabase builds the credential table the CLI ships, with the
// same columns, so the read path is exercised against the real schema. The
// writer is closed before returning so the WAL is checkpointed away and the
// read-only connection that follows has nothing to recover.
func writeCredentialDatabase(t *testing.T, rows []credentialRow) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), databaseName)
	database, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if _, err := database.Exec(`CREATE TABLE credential (
		id text PRIMARY KEY,
		integration_id text,
		label text NOT NULL,
		value text NOT NULL,
		connector_id text,
		method_id text,
		active integer,
		time_created integer NOT NULL,
		time_updated integer NOT NULL
	)`); err != nil {
		t.Fatalf("create table: %v", err)
	}
	for _, row := range rows {
		if _, err := database.Exec(
			`INSERT INTO credential (id, integration_id, label, value, connector_id, method_id, active, time_created, time_updated)
			 VALUES (?, ?, 'label', ?, NULL, NULL, ?, 0, 0)`,
			row.id, row.integrationID, row.value, row.active,
		); err != nil {
			t.Fatalf("insert credential: %v", err)
		}
	}
	if err := database.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}
	return path
}

func oauthValue(token string) string {
	document, err := json.Marshal(map[string]any{
		"type":      "oauth",
		"methodID":  "device",
		"refresh":   "rt_" + token,
		"access":    token,
		"expires":   1797451250978,
		"metadata":  map[string]any{"orgName": "Personal"},
		"accountID": "user_synthetic",
	})
	if err != nil {
		panic(err)
	}
	return string(document)
}

func TestCredentialDatabasePrecedence(t *testing.T) {
	tests := []struct {
		name string
		rows []credentialRow
		want string
	}{
		{
			name: "go integration wins even when inactive",
			rows: []credentialRow{
				{id: "a", integrationID: "opencode", value: oauthValue("shared-token"), active: 1},
				{id: "b", integrationID: "opencode-go", value: oauthValue("go-token"), active: 0},
			},
			want: "go-token",
		},
		{
			name: "active row wins within the same integration",
			rows: []credentialRow{
				{id: "a", integrationID: "opencode", value: oauthValue("inactive-token"), active: 0},
				{id: "b", integrationID: "opencode", value: oauthValue("active-token"), active: 1},
			},
			want: "active-token",
		},
		{
			name: "api key entry",
			rows: []credentialRow{
				{id: "a", integrationID: "opencode", value: `{"type":"key","key":"key-token"}`, active: 1},
			},
			want: "key-token",
		},
		{
			name: "apiKey entry",
			rows: []credentialRow{
				{id: "a", integrationID: "opencode", value: `{"type":"key","apiKey":"camel-token"}`, active: 1},
			},
			want: "camel-token",
		},
		{
			name: "token entry",
			rows: []credentialRow{
				{id: "a", integrationID: "opencode", value: `{"token":"plain-token"}`, active: 1},
			},
			want: "plain-token",
		},
		{
			name: "unrelated integrations are ignored",
			rows: []credentialRow{
				{id: "a", integrationID: "openrouter", value: oauthValue("other-token"), active: 1},
			},
			want: "",
		},
		{
			name: "entry without a token is skipped",
			rows: []credentialRow{
				{id: "a", integrationID: "opencode", value: `{"type":"external","methodID":"claude"}`, active: 1},
			},
			want: "",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := writeCredentialDatabase(t, test.rows)
			token, err := credentialFromDatabase(path)
			if err != nil {
				t.Fatalf("read database: %v", err)
			}
			if token != test.want {
				t.Fatalf("token = %q, want %q", token, test.want)
			}
		})
	}
}

func TestCredentialDatabaseFailures(t *testing.T) {
	invalidPath := writeCredentialDatabase(t, []credentialRow{
		{id: "a", integrationID: "opencode", value: `{"access":`, active: 1},
	})
	if token, err := credentialFromDatabase(invalidPath); !errors.Is(err, errCredentialInvalid) || token != "" {
		t.Fatalf("token = %q, err = %v", token, err)
	}

	// A path that is not a database at all is "unavailable", not "signed out".
	corruptPath := filepath.Join(t.TempDir(), databaseName)
	if err := writeCredentialFile(corruptPath, []byte("not a database")); err != nil {
		t.Fatal(err)
	}
	if token, err := credentialFromDatabase(corruptPath); !errors.Is(err, errCredentialUnavailable) || token != "" {
		t.Fatalf("token = %q, err = %v", token, err)
	}

	if token, err := credentialFromDatabase(filepath.Join(t.TempDir(), "absent.db")); token != "" || err != nil {
		t.Fatalf("absent database = %q, %v", token, err)
	}
	if token, err := credentialFromDatabase(""); token != "" || err != nil {
		t.Fatalf("empty path = %q, %v", token, err)
	}
}

func TestCredentialAuthFile(t *testing.T) {
	tests := []struct {
		name     string
		document string
		want     string
		wantErr  error
	}{
		{name: "shared integration", document: `{"opencode":{"access":"file-token"}}`, want: "file-token"},
		{name: "go integration wins", document: `{"opencode":{"access":"shared"},"opencode-go":{"access":"go"}}`, want: "go"},
		{name: "api key shape", document: `{"opencode-go":{"key":"file-key"}}`, want: "file-key"},
		{name: "other integrations only", document: `{"google-agy":{"access":"other"}}`, want: ""},
		{name: "empty object", document: `{}`, want: ""},
		{name: "invalid JSON", document: `{"opencode":`, wantErr: errCredentialInvalid},
		{name: "empty file", document: ``, wantErr: errCredentialInvalid},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), authFileName)
			if err := writeCredentialFile(path, []byte(test.document)); err != nil {
				t.Fatal(err)
			}
			token, err := credentialFromAuthFile(path)
			if test.wantErr != nil {
				if !errors.Is(err, test.wantErr) {
					t.Fatalf("err = %v, want %v", err, test.wantErr)
				}
				return
			}
			if err != nil || token != test.want {
				t.Fatalf("token = %q, err = %v, want %q", token, err, test.want)
			}
		})
	}

	if token, err := credentialFromAuthFile(filepath.Join(t.TempDir(), "absent.json")); token != "" || err != nil {
		t.Fatalf("absent file = %q, %v", token, err)
	}
	if _, err := credentialFromAuthFile(filepath.Join(t.TempDir(), "missing-dir", authFileName)); err != nil {
		t.Fatalf("missing directory should read as absent, got %v", err)
	}
}

func TestResolveCredentialPriority(t *testing.T) {
	databasePath := writeCredentialDatabase(t, []credentialRow{
		{id: "a", integrationID: "opencode", value: oauthValue("database-token"), active: 1},
	})
	dir := t.TempDir()
	authPath := filepath.Join(dir, authFileName)
	if err := writeCredentialFile(authPath, []byte(`{"opencode":{"access":"file-token"}}`)); err != nil {
		t.Fatal(err)
	}
	t.Setenv(apiKeyEnvironment, "environment-token")

	credential, err := resolveCredential(databasePath, authPath, os.Getenv)
	if err != nil || credential.Token != "database-token" || credential.Source != databaseName {
		t.Fatalf("credential = %+v, err = %v", credential, err)
	}

	credential, err = resolveCredential(filepath.Join(dir, "absent.db"), authPath, os.Getenv)
	if err != nil || credential.Token != "file-token" || credential.Source != authFileName {
		t.Fatalf("credential = %+v, err = %v", credential, err)
	}

	credential, err = resolveCredential(filepath.Join(dir, "absent.db"), filepath.Join(dir, "absent.json"), os.Getenv)
	if err != nil || credential.Token != "environment-token" || credential.Source != apiKeyEnvironment {
		t.Fatalf("credential = %+v, err = %v", credential, err)
	}
}

func TestResolveCredentialWithoutAnySource(t *testing.T) {
	dir := t.TempDir()
	_, err := resolveCredential(filepath.Join(dir, "absent.db"), filepath.Join(dir, "absent.json"), func(string) string { return "  " })
	if !errors.Is(err, shared.ErrNotLoggedIn) {
		t.Fatalf("err = %v, want %v", err, shared.ErrNotLoggedIn)
	}
	if _, err := resolveCredential(filepath.Join(dir, "absent.db"), filepath.Join(dir, "absent.json"), nil); !errors.Is(err, shared.ErrNotLoggedIn) {
		t.Fatalf("nil env lookup: err = %v", err)
	}
}

func TestResolveCredentialReportsUnreadableDatabase(t *testing.T) {
	dir := t.TempDir()
	// A directory where the database should be cannot be opened as SQLite, but
	// does exist, so the failure must not read as "signed out".
	unavailable := filepath.Join(dir, databaseName)
	if err := os.MkdirAll(unavailable, 0o755); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(dir, authFileName)
	if err := writeCredentialFile(authPath, []byte(`{"opencode":{"access":"file-token"}}`)); err != nil {
		t.Fatal(err)
	}
	credential, err := resolveCredential(unavailable, authPath, nil)
	if err != nil || credential.Token != "file-token" {
		t.Fatalf("a broken database must not block the file fallback: %+v, %v", credential, err)
	}
	if _, err := resolveCredential(unavailable, filepath.Join(dir, "absent.json"), nil); !errors.Is(err, errCredentialUnavailable) {
		t.Fatalf("err = %v, want %v", err, errCredentialUnavailable)
	}
}

func TestResolveCredentialReportsInvalidStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, authFileName)
	if err := writeCredentialFile(path, []byte(`{"opencode":`)); err != nil {
		t.Fatal(err)
	}
	if _, err := resolveCredential(filepath.Join(dir, "absent.db"), path, nil); !errors.Is(err, errCredentialInvalid) {
		t.Fatalf("err = %v, want %v", err, errCredentialInvalid)
	}
}

func TestReadOnlyDSN(t *testing.T) {
	dsn := readOnlyDSN("/Users/example/.local/share/opencode/opencode.db")
	if !strings.HasPrefix(dsn, "file:") {
		t.Fatalf("dsn = %s", dsn)
	}
	if !strings.Contains(dsn, "mode=ro") || !strings.Contains(dsn, "immutable=0") {
		t.Fatalf("dsn = %s", dsn)
	}
	if strings.Contains(dsn, "?mode=ro&immutable=0&") {
		t.Fatalf("unexpected parameter order in %s", dsn)
	}
}

func TestDefaultPaths(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("no home directory: %v", err)
	}
	if want := filepath.Join(home, ".local/share/opencode", "opencode.db"); DefaultDatabasePath() != want {
		t.Fatalf("database path = %s, want %s", DefaultDatabasePath(), want)
	}
	if want := filepath.Join(home, ".local/share/opencode", "auth.json"); DefaultAuthFilePath() != want {
		t.Fatalf("auth path = %s, want %s", DefaultAuthFilePath(), want)
	}
}
