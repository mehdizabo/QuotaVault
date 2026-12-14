package tokenharbor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

const (
	// apiKeyEnvironment names the variable that wins over every file source.
	apiKeyEnvironment = "TOKEN_HARBOR_API_KEY"

	opencodeConfigName = "opencode.json"
	hermesConfigName   = "config.yaml"

	minKeyLength = 8
)

// providerBlockNames are the spellings the two local configs use for this
// provider. "trokenharbor" is not a typo here: it is the block Hermes wrote on
// this machine and the reference dashboard reads it too.
var providerBlockNames = []string{"tokenharbor", "trokenharbor", "token-harbor"}

var envNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// credential is a usable key plus the source that supplied it. The key never
// leaves this package: only the source is ever logged.
type credential struct {
	key    string
	source string
}

// defaultOpencodeConfigPath returns the OpenCode config for this user. The
// OPENCODE_CONFIG override mirrors the CLI's own variable.
func defaultOpencodeConfigPath() string {
	if path := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG")); path != "" {
		return expandHome(path)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".config", "opencode", opencodeConfigName)
}

// defaultHermesConfigPath returns the Hermes config for this user, honouring
// HERMES_HOME the same way the reference dashboard does.
func defaultHermesConfigPath() string {
	if home := strings.TrimSpace(os.Getenv("HERMES_HOME")); home != "" {
		return filepath.Join(expandHome(home), hermesConfigName)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".hermes", hermesConfigName)
}

func defaultLookupEnv(name string) string { return os.Getenv(name) }

// credential walks the three sources in priority order: the dedicated
// environment variable, the OpenCode config and the Hermes config. A missing
// or unreadable source is skipped, never fatal; only the absence of every
// source reads as "not logged in".
func (p *Provider) credential() (credential, error) {
	if key := validKey(p.lookupEnv(apiKeyEnvironment)); key != "" {
		return credential{key: key, source: apiKeyEnvironment}, nil
	}
	if key := opencodeConfigKey(p.opencodeConfigPath, p.lookupEnv); key != "" {
		return credential{key: key, source: opencodeConfigName}, nil
	}
	if key := hermesConfigKey(p.hermesConfigPath, p.lookupEnv); key != "" {
		return credential{key: key, source: hermesConfigName}, nil
	}
	return credential{}, shared.ErrNotLoggedIn
}

// validKey accepts only a trimmed, printable-ASCII key of the minimum length.
// Anything shorter or containing whitespace/control characters is a malformed
// entry, not a key, and is skipped so the next source can answer.
func validKey(raw string) string {
	key := strings.TrimSpace(raw)
	if len(key) < minKeyLength {
		return ""
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 33 || key[i] > 126 {
			return ""
		}
	}
	return key
}

// opencodeEntry is the subset of an OpenCode provider block that can hold a
// key. Different OpenCode versions write the key at different depths, so every
// known shape is read rather than assuming one.
type opencodeEntry struct {
	Options     map[string]any `json:"options"`
	Settings    map[string]any `json:"settings"`
	APIKey      any            `json:"apiKey"`
	Key         any            `json:"key"`
	APIKeySnake any            `json:"api_key"`
}

type opencodeDocument struct {
	Provider  map[string]opencodeEntry `json:"provider"`
	Providers map[string]opencodeEntry `json:"providers"`
}

func opencodeConfigKey(path string, lookupEnv func(string) string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return ""
	}
	var document opencodeDocument
	if json.Unmarshal(raw, &document) != nil {
		return ""
	}
	baseDir := filepath.Dir(path)
	for _, entries := range []map[string]opencodeEntry{document.Provider, document.Providers} {
		if entries == nil {
			continue
		}
		for _, name := range providerBlockNames {
			entry, ok := entries[name]
			if !ok {
				continue
			}
			candidates := []any{entry.Options["apiKey"], entry.Options["key"], entry.Options["api_key"],
				entry.Settings["apiKey"], entry.Settings["key"], entry.Settings["api_key"],
				entry.APIKey, entry.Key, entry.APIKeySnake}
			if key := firstValidKey(candidates, baseDir, lookupEnv); key != "" {
				return key
			}
		}
	}
	return ""
}

// firstValidKey resolves reference-shaped values and returns the first usable
// key. Literals are accepted as-is; `{file:...}`, `{env:...}` and `${VAR}` are
// resolved without a shell.
func firstValidKey(candidates []any, baseDir string, lookupEnv func(string) string) string {
	for _, candidate := range candidates {
		text, ok := candidate.(string)
		if !ok {
			continue
		}
		if key := validKey(resolveReference(text, baseDir, lookupEnv)); key != "" {
			return key
		}
	}
	return ""
}

var (
	fileReferencePattern = regexp.MustCompile(`^\{file:(.+)\}$`)
	envReferencePattern  = regexp.MustCompile(`^\{env:([A-Za-z_][A-Za-z0-9_]*)\}$`)
	varReferencePattern  = regexp.MustCompile(`^\$\{([A-Za-z_][A-Za-z0-9_]*)\}$`)
)

// resolveReference expands the reference forms the config writers emit. An
// arbitrary `!command` is never executed: only a plain read is in scope.
func resolveReference(value, baseDir string, lookupEnv func(string) string) string {
	text := strings.TrimSpace(value)
	if text == "" {
		return ""
	}
	if match := fileReferencePattern.FindStringSubmatch(text); match != nil {
		return readFileValue(match[1], baseDir)
	}
	if match := envReferencePattern.FindStringSubmatch(text); match != nil {
		if lookupEnv != nil {
			return strings.TrimSpace(lookupEnv(match[1]))
		}
		return ""
	}
	if match := varReferencePattern.FindStringSubmatch(text); match != nil {
		if lookupEnv != nil {
			return strings.TrimSpace(lookupEnv(match[1]))
		}
		return ""
	}
	if text[0] == '!' || strings.HasPrefix(text, "op://") {
		// Command substitutions and vault references are not ours to resolve.
		return ""
	}
	return text
}

func readFileValue(path, baseDir string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = expandHome(path)
	if !filepath.IsAbs(path) && baseDir != "" {
		path = filepath.Join(baseDir, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return path
		}
		if path == "~" {
			return home
		}
		return filepath.Join(home, path[2:])
	}
	return path
}

// hermesConfigKey reads the Token Harbor block of ~/.hermes/config.yaml. A
// full YAML parser is overkill for one block, so the indented map is read
// line-wise: the direct children of the block header, nothing deeper.
func hermesConfigKey(path string, lookupEnv func(string) string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	block := yamlBlock(string(raw), providerBlockNames)
	if len(block) == 0 {
		return ""
	}
	if baseURL := block["base_url"]; baseURL != "" &&
		!strings.Contains(strings.ToLower(baseURL), "tokenharbor") {
		return ""
	}
	baseDir := filepath.Dir(path)
	if key := validKey(resolveReference(block["api_key"], baseDir, lookupEnv)); key != "" {
		return key
	}
	name := strings.TrimSpace(block["key_env"])
	if name == "" {
		name = strings.TrimSpace(block["api_key_env"])
	}
	if envNamePattern.MatchString(name) && lookupEnv != nil {
		return validKey(lookupEnv(name))
	}
	return ""
}

// yamlBlock returns the direct children of the first top-level block whose
// key matches one of names. Header indentation is taken from the header
// itself, so a block nested one level deeper still parses; a line at the same
// or lower indentation ends the block.
func yamlBlock(text string, names []string) map[string]string {
	lines := strings.Split(text, "\n")
	for index, line := range lines {
		indent, key, rest, ok := splitYAMLKey(line)
		if !ok || !matchesName(key, names) || strings.TrimSpace(stripYAMLComment(rest)) != "" {
			continue
		}
		block := make(map[string]string)
		childIndent := -1
		for _, child := range lines[index+1:] {
			if strings.TrimSpace(child) == "" {
				continue
			}
			childLineIndent, childKey, childValue, childOK := splitYAMLKey(child)
			if childLineIndent <= indent {
				break
			}
			if !childOK {
				// A list item or a multi-line scalar inside the block.
				continue
			}
			if childIndent == -1 {
				childIndent = childLineIndent
			}
			if childLineIndent != childIndent {
				continue
			}
			if strings.TrimSpace(stripYAMLComment(childValue)) == "" {
				// A nested map's header, not a scalar child.
				continue
			}
			block[childKey] = cleanYAMLScalar(childValue)
		}
		return block
	}
	return nil
}

func matchesName(key string, names []string) bool {
	for _, name := range names {
		if key == name {
			return true
		}
	}
	return false
}

// splitYAMLKey splits one `key: value` line. Indentation is spaces only; a tab
// or a line without a colon is not a mapping entry.
func splitYAMLKey(line string) (indent int, key, rest string, ok bool) {
	indent = countIndent(line)
	trimmed := line[indent:]
	colon := strings.IndexByte(trimmed, ':')
	if colon <= 0 {
		return indent, "", "", false
	}
	key = strings.TrimSpace(trimmed[:colon])
	if !envNamePattern.MatchString(strings.ReplaceAll(key, "-", "_")) {
		return indent, "", "", false
	}
	return indent, key, trimmed[colon+1:], true
}

func countIndent(line string) int {
	indent := 0
	for indent < len(line) && line[indent] == ' ' {
		indent++
	}
	return indent
}

// stripYAMLComment drops a trailing `# comment`, leaving a `#` that is part of
// the value (there is none in the keys read here) alone.
func stripYAMLComment(value string) string {
	if index := strings.Index(value, " #"); index >= 0 {
		return value[:index]
	}
	return value
}

func cleanYAMLScalar(value string) string {
	value = strings.TrimSpace(stripYAMLComment(value))
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			value = value[1 : len(value)-1]
		}
	}
	return strings.TrimSpace(value)
}
