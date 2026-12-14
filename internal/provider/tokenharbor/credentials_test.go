package tokenharbor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/model"
	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

// configProvider builds a provider whose both config files live in fresh
// temporary directories, so no test can pick up this machine's real key.
func configProvider(t *testing.T, lookupEnv func(string) string) *Provider {
	t.Helper()
	provider := New(nil)
	dir := t.TempDir()
	provider.opencodeConfigPath = filepath.Join(dir, opencodeConfigName)
	provider.hermesConfigPath = filepath.Join(dir, hermesConfigName)
	provider.lookupEnv = lookupEnv
	return provider
}

func envMap(values map[string]string) func(string) string {
	return func(name string) string { return values[name] }
}

func TestValidKey(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "trimmed literal", raw: "  sk-tokenharbor-0123456789  ", want: "sk-tokenharbor-0123456789"},
		{name: "minimum length", raw: "12345678", want: "12345678"},
		{name: "too short", raw: "1234567", want: ""},
		{name: "empty", raw: "", want: ""},
		{name: "whitespace only", raw: "   \n\t", want: ""},
		{name: "inner space", raw: "sk token 1234", want: ""},
		{name: "newline inside", raw: "sk-token\n1234", want: ""},
		{name: "non ascii", raw: "sk-token-èèè", want: ""},
		{name: "control character", raw: "sk-token\x00-1234", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validKey(test.raw); got != test.want {
				t.Fatalf("validKey(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}

func TestResolveReference(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "keys", "tokenharbor"), "  file-key-0123456789\n")
	lookup := envMap(map[string]string{"TH_TEST_KEY": "env-key-0123456789"})

	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "file relative", raw: "{file:keys/tokenharbor}", want: "file-key-0123456789"},
		{name: "file absolute", raw: "{file:" + filepath.Join(dir, "keys", "tokenharbor") + "}", want: "file-key-0123456789"},
		{name: "file missing", raw: "{file:keys/absent}", want: ""},
		{name: "env form", raw: "{env:TH_TEST_KEY}", want: "env-key-0123456789"},
		{name: "var form", raw: "${TH_TEST_KEY}", want: "env-key-0123456789"},
		{name: "unknown env", raw: "${TH_ABSENT}", want: ""},
		{name: "literal", raw: " literal-key-0123456789 ", want: "literal-key-0123456789"},
		{name: "command is never run", raw: "!cat /etc/passwd", want: ""},
		{name: "vault reference is not resolved", raw: "op://vault/item/key", want: ""},
		{name: "empty", raw: "", want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := resolveReference(test.raw, dir, lookup); got != test.want {
				t.Fatalf("resolveReference(%q) = %q, want %q", test.raw, got, test.want)
			}
		})
	}
}

const opencodeLiteralConfig = `{
  "providers": {
    "tokenharbor": {
      "name": "Token Harbor",
      "settings": {"baseURL": "https://tokenharbor.ai/v1", "apiKey": "opencode-literal-0123456789"}
    }
  }
}`

const opencodeFileReferenceConfig = `{
  "provider": {
    "tokenharbor": {
      "options": {"apiKey": "{file:keys/tokenharbor}"}
    }
  }
}`

func TestOpencodeConfigKeyShapes(t *testing.T) {
	tests := []struct {
		name     string
		document string
		setup    func(t *testing.T, dir string)
		want     string
	}{
		{name: "settings apiKey literal", document: opencodeLiteralConfig, want: "opencode-literal-0123456789"},
		{name: "options apiKey file reference", document: opencodeFileReferenceConfig, want: "file-key-0123456789",
			setup: func(t *testing.T, dir string) {
				writeTestFile(t, filepath.Join(dir, "keys", "tokenharbor"), "file-key-0123456789")
			}},
		{name: "block apiKey", document: `{"providers":{"tokenharbor":{"apiKey":"block-key-0123456789"}}}`, want: "block-key-0123456789"},
		{name: "block key", document: `{"providers":{"tokenharbor":{"key":"plain-key-0123456789"}}}`, want: "plain-key-0123456789"},
		{name: "block api_key", document: `{"providers":{"tokenharbor":{"api_key":"snake-key-0123456789"}}}`, want: "snake-key-0123456789"},
		{name: "settings key", document: `{"providers":{"tokenharbor":{"settings":{"key":"settings-key-0123456789"}}}}`, want: "settings-key-0123456789"},
		{name: "spelling variant", document: `{"providers":{"trokenharbor":{"apiKey":"variant-key-0123456789"}}}`, want: "variant-key-0123456789"},
		{name: "hyphenated variant", document: `{"providers":{"token-harbor":{"apiKey":"hyphen-key-0123456789"}}}`, want: "hyphen-key-0123456789"},
		{name: "first usable entry wins", document: `{"providers":{"tokenharbor":{"apiKey":"short","key":"second-key-0123456789"}}}`, want: "second-key-0123456789"},
		{name: "invalid json", document: `{"providers":`, want: ""},
		{name: "no block", document: `{"providers":{"other":{"apiKey":"other-key-0123456789"}}}`, want: ""},
		{name: "empty object", document: `{}`, want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if test.setup != nil {
				test.setup(t, dir)
			}
			path := filepath.Join(dir, opencodeConfigName)
			writeTestFile(t, path, test.document)
			if got := opencodeConfigKey(path, envMap(nil)); got != test.want {
				t.Fatalf("key = %q, want %q", got, test.want)
			}
		})
	}
}

const hermesConfig = `provider: trokenharbor
providers:
  trokenharbor:
    name: Token Harbor
    base_url: https://tokenharbor.ai/v1
    model: claude-sonnet-4.6
    models:
      claude-sonnet-4.6: {}
      grok-4.6: {}
    api_key: "hermes-literal-0123456789"
  other:
    base_url: https://example.invalid/v1
`

func TestHermesConfigKey(t *testing.T) {
	tests := []struct {
		name     string
		document string
		lookup   func(string) string
		setup    func(t *testing.T, dir string)
		want     string
	}{
		{name: "quoted literal", document: hermesConfig, want: "hermes-literal-0123456789"},
		{name: "key_env", document: `providers:
  trokenharbor:
    base_url: https://tokenharbor.ai/v1
    key_env: TH_CONFIG_KEY
`, lookup: envMap(map[string]string{"TH_CONFIG_KEY": "env-from-config-0123456789"}), want: "env-from-config-0123456789"},
		{name: "api_key_env", document: `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1
    api_key_env: TH_ALT_KEY
`, lookup: envMap(map[string]string{"TH_ALT_KEY": "alt-env-key-0123456789"}), want: "alt-env-key-0123456789"},
		{name: "file reference relative to config dir", document: `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1
    api_key: "{file:secret.txt}"
`, setup: func(t *testing.T, dir string) {
			writeTestFile(t, filepath.Join(dir, "secret.txt"), "hermes-file-key-0123456789\n")
		}, want: "hermes-file-key-0123456789"},
		{name: "no quotes with inline comment", document: `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1 # edge
    api_key: comment-key-0123456789 # the key
`, want: "comment-key-0123456789"},
		{name: "wrong base url is ignored", document: `providers:
  tokenharbor:
    base_url: https://example.invalid/v1
    api_key: wrong-host-key-0123456789
`, want: ""},
		{name: "missing base url still accepted", document: `providers:
  tokenharbor:
    api_key: no-base-url-key-0123456789
`, want: "no-base-url-key-0123456789"},
		{name: "no block", document: `providers:
  other:
    api_key: other-key-0123456789
`, want: ""},
		{name: "block ends at next section", document: `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1
other:
  api_key: not-ours-key-0123456789
`, want: ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if test.setup != nil {
				test.setup(t, dir)
			}
			path := filepath.Join(dir, hermesConfigName)
			writeTestFile(t, path, test.document)
			if got := hermesConfigKey(path, test.lookup); got != test.want {
				t.Fatalf("key = %q, want %q", got, test.want)
			}
		})
	}
}

func TestHermesConfigIgnoresNestedKeys(t *testing.T) {
	// A key-shaped scalar deeper than the block's direct children must not be
	// mistaken for the provider's own api_key.
	document := `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1
    models:
      nested:
        api_key: nested-key-0123456789
`
	dir := t.TempDir()
	path := filepath.Join(dir, hermesConfigName)
	writeTestFile(t, path, document)
	if got := hermesConfigKey(path, envMap(nil)); got != "" {
		t.Fatalf("nested key = %q, want empty", got)
	}
}

func TestCredentialPriority(t *testing.T) {
	dir := t.TempDir()
	opencodePath := filepath.Join(dir, opencodeConfigName)
	writeTestFile(t, opencodePath, `{"providers":{"tokenharbor":{"apiKey":"opencode-key-0123456789"}}}`)
	hermesPath := filepath.Join(dir, hermesConfigName)
	writeTestFile(t, hermesPath, `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1
    api_key: hermes-key-0123456789
`)
	values := map[string]string{apiKeyEnvironment: "env-key-0123456789"}

	provider := configProvider(t, envMap(values))
	provider.opencodeConfigPath, provider.hermesConfigPath = opencodePath, hermesPath
	credential, err := provider.credential()
	if err != nil || credential.key != "env-key-0123456789" || credential.source != apiKeyEnvironment {
		t.Fatalf("env credential = %+v, %v", credential, err)
	}

	delete(values, apiKeyEnvironment)
	credential, err = provider.credential()
	if err != nil || credential.key != "opencode-key-0123456789" || credential.source != opencodeConfigName {
		t.Fatalf("opencode credential = %+v, %v", credential, err)
	}

	provider.opencodeConfigPath = filepath.Join(dir, "absent.json")
	credential, err = provider.credential()
	if err != nil || credential.key != "hermes-key-0123456789" || credential.source != hermesConfigName {
		t.Fatalf("hermes credential = %+v, %v", credential, err)
	}

	provider.hermesConfigPath = filepath.Join(dir, "absent.yaml")
	if _, err := provider.credential(); !errors.Is(err, shared.ErrNotLoggedIn) {
		t.Fatalf("err = %v, want %v", err, shared.ErrNotLoggedIn)
	}
}

func TestCredentialSkipsBrokenOpencodeAndUsesHermes(t *testing.T) {
	dir := t.TempDir()
	opencodePath := filepath.Join(dir, opencodeConfigName)
	writeTestFile(t, opencodePath, `{"providers":{"tokenharbor":{"apiKey":"{file:keys/absent}"}}}`)
	hermesPath := filepath.Join(dir, hermesConfigName)
	writeTestFile(t, hermesPath, `providers:
  tokenharbor:
    base_url: https://tokenharbor.ai/v1
    key_env: TH_FALLBACK
`)
	provider := configProvider(t, envMap(map[string]string{"TH_FALLBACK": "fallback-key-0123456789"}))
	provider.opencodeConfigPath, provider.hermesConfigPath = opencodePath, hermesPath
	credential, err := provider.credential()
	if err != nil || credential.key != "fallback-key-0123456789" || credential.source != hermesConfigName {
		t.Fatalf("credential = %+v, %v", credential, err)
	}
}

func TestNoCredentialSource(t *testing.T) {
	provider := configProvider(t, envMap(nil))
	if _, err := provider.credential(); !errors.Is(err, shared.ErrNotLoggedIn) {
		t.Fatalf("err = %v, want %v", err, shared.ErrNotLoggedIn)
	}
	state := provider.Inspect(nil)
	if state.Status != model.StatusUnavailable || state.Error != model.ErrNotLoggedIn || state.ErrorKey != "error.not_logged_in" {
		t.Fatalf("inspect state = %+v", state)
	}
}

func TestConfigPathsAreInjectable(t *testing.T) {
	// Guards against a future default drifting into the real home directory
	// during tests: both defaults must honour their override variables.
	temp := t.TempDir()
	t.Setenv("OPENCODE_CONFIG", filepath.Join(temp, "custom", opencodeConfigName))
	t.Setenv("HERMES_HOME", filepath.Join(temp, "hermes-home"))
	if got := defaultOpencodeConfigPath(); !strings.HasSuffix(got, filepath.Join("custom", opencodeConfigName)) {
		t.Fatalf("opencode path = %s", got)
	}
	if got := defaultHermesConfigPath(); got != filepath.Join(temp, "hermes-home", hermesConfigName) {
		t.Fatalf("hermes path = %s", got)
	}
}
