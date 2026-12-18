package aiassistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// The kinds of source the assistant can run on.
const (
	// SourceVault is a key saved in QuotaVault's wallet.
	SourceVault = "vault"
	// SourceOllama is a model served by a local Ollama daemon.
	SourceOllama = "ollama"
	// SourceCLIClaude is the Claude Code CLI.
	SourceCLIClaude = "cli-claude"
	// SourceCLICodex is the Codex CLI.
	SourceCLICodex = "cli-codex"
	// SourceCLIOpenCode is the OpenCode CLI.
	SourceCLIOpenCode = "cli-opencode"
	// SourceBedrock is AWS Bedrock through a bearer token or the aws CLI.
	SourceBedrock = "bedrock"
	// SourceVertex is Google Vertex AI through an API key or the gcloud CLI.
	SourceVertex = "vertex"
)

// DefaultOllamaURL is where a stock Ollama daemon listens.
const DefaultOllamaURL = "http://127.0.0.1:11434"

const (
	// ollamaProbeTimeout keeps discovery snappy when nothing is listening.
	ollamaProbeTimeout = 1500 * time.Millisecond
	// modelsRequestTimeout bounds one /models round trip.
	modelsRequestTimeout = 20 * time.Second
	// opencodeModelsTimeout bounds the `opencode models` listing.
	opencodeModelsTimeout = 4 * time.Second
	// cliExtractTimeout bounds one CLI extraction.
	cliExtractTimeout = 2 * time.Minute
	// maxModels bounds a provider that returns an endless catalog.
	maxModels = 200
	// maxOpenCodeModels is the cap for `opencode models` output.
	maxOpenCodeModels = 60
)

// aiUserAgent: several gateways behind Cloudflare reject Go's default
// User-Agent, so every assistant request presents a normal browser one.
const aiUserAgent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"

var (
	// ErrUnknownSource means the source kind is not one this build knows.
	ErrUnknownSource = errors.New("aiassistant: unknown assistant source")
	// ErrModelRequired means the request named no model.
	ErrModelRequired = errors.New("aiassistant: a model is required")
	// ErrNoWalletEntry means a Vault source was used without an entry.
	ErrNoWalletEntry = errors.New("aiassistant: no wallet entry selected")
	// ErrNoStore means a Vault source was used without a store.
	ErrNoStore = errors.New("aiassistant: no wallet store")
	// ErrEmptyResponse means the model answered nothing usable.
	ErrEmptyResponse = errors.New("aiassistant: the assistant returned nothing")
)

// ModelInfo is one selectable model.
type ModelInfo struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Source string `json:"source"`
	Free   bool   `json:"free,omitempty"`
}

// SourceInfo is one assistant backend the UI can offer.
type SourceInfo struct {
	Kind          string      `json:"kind"`
	Label         string      `json:"label"`
	Available     bool        `json:"available"`
	Detail        string      `json:"detail,omitempty"`
	WalletEntryID string      `json:"walletEntryId,omitempty"`
	Models        []ModelInfo `json:"models,omitempty"`
}

// Client talks to every assistant backend. Each field is injectable so tests
// (and a locked-down machine) can replace the network, the binaries and the
// home directory.
type Client struct {
	HTTPClient  *http.Client
	OllamaURL   string
	LookPath    func(string) (string, error)
	RunCLI      func(ctx context.Context, bin string, args []string, stdin string) (string, error)
	UserHomeDir func() (string, error)
	// Cloud carries the AWS/Google settings shared by every cloud call. Each
	// field falls back to an environment variable when empty.
	Cloud CloudConfig
	// Getenv reads the environment; tests inject a map here.
	Getenv func(string) string
	// BedrockBaseURL overrides both the Bedrock control and runtime hosts.
	BedrockBaseURL string
	// VertexBaseURL overrides the Vertex AI host.
	VertexBaseURL string
}

// NewClient returns a client with real defaults. LookPath also searches the
// per-user bin directories a Finder-launched macOS app does not inherit.
func NewClient() *Client {
	home, _ := os.UserHomeDir()
	return &Client{
		HTTPClient:  &http.Client{Timeout: modelsRequestTimeout},
		OllamaURL:   DefaultOllamaURL,
		LookPath:    userPathLookPath(home),
		RunCLI:      defaultRunCLI,
		UserHomeDir: os.UserHomeDir,
		Getenv:      os.Getenv,
	}
}

// userPathDirs are the directories a GUI-launched macOS app misses because it
// inherits launchd's minimal PATH. They are searched on every OS; the ones that
// do not exist are skipped.
func userPathDirs(home string) []string {
	dirs := []string{"/opt/homebrew/bin", "/usr/local/bin"}
	if home != "" {
		dirs = append(dirs,
			filepath.Join(home, ".local", "bin"),
			filepath.Join(home, ".bun", "bin"),
			filepath.Join(home, "go", "bin"),
		)
	}
	return dirs
}

// userPathLookPath searches the user bin directories before the process PATH.
func userPathLookPath(home string) func(string) (string, error) {
	dirs := userPathDirs(home)
	return func(name string) (string, error) {
		if strings.ContainsRune(name, os.PathSeparator) || filepath.IsAbs(name) {
			return exec.LookPath(name)
		}
		for _, dir := range dirs {
			if found := executableIn(dir, name); found != "" {
				return found, nil
			}
		}
		return exec.LookPath(name)
	}
}

// executableIn resolves name inside one directory, honouring Windows
// executable extensions.
func executableIn(dir, name string) string {
	candidates := []string{name}
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		candidates = []string{name + ".exe", name + ".cmd", name + ".bat", name}
	}
	for _, candidate := range candidates {
		full := filepath.Join(dir, candidate)
		info, err := os.Stat(full)
		if err != nil || info.IsDir() {
			continue
		}
		if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
			continue
		}
		return full
	}
	return ""
}

// defaultRunCLI runs a CLI in a fresh empty directory so no project file can
// change the model's answer.
func defaultRunCLI(ctx context.Context, bin string, args []string, stdin string) (string, error) {
	dir, err := os.MkdirTemp("", "quotavault-ai-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	command := exec.CommandContext(ctx, bin, args...)
	command.Dir = dir
	if stdin != "" {
		command.Stdin = strings.NewReader(stdin)
	}
	var stdout strings.Builder
	command.Stdout = &stdout
	command.Stderr = io.Discard
	if err := command.Run(); err != nil {
		return stdout.String(), err
	}
	return stdout.String(), nil
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return &http.Client{Timeout: modelsRequestTimeout}
}

func (c *Client) ollamaBase() string {
	if c != nil && strings.TrimSpace(c.OllamaURL) != "" {
		return strings.TrimRight(strings.TrimSpace(c.OllamaURL), "/")
	}
	return DefaultOllamaURL
}

func (c *Client) resolveBinary(name string) (string, error) {
	look := exec.LookPath
	if c != nil && c.LookPath != nil {
		look = c.LookPath
	}
	return look(name)
}

func (c *Client) homeDir() (string, error) {
	if c != nil && c.UserHomeDir != nil {
		return c.UserHomeDir()
	}
	return os.UserHomeDir()
}

// runCLI resolves the binary, applies a timeout and runs it through RunCLI.
func (c *Client) runCLI(ctx context.Context, timeout time.Duration, bin string, args []string, stdin string) (string, error) {
	resolved, err := c.resolveBinary(bin)
	if err != nil {
		return "", fmt.Errorf("aiassistant: %s is not installed: %w", bin, err)
	}
	run := defaultRunCLI
	if c != nil && c.RunCLI != nil {
		run = c.RunCLI
	}
	cliCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output, err := run(cliCtx, resolved, args, stdin)
	if err != nil {
		if ctx.Err() == nil && errors.Is(cliCtx.Err(), context.DeadlineExceeded) {
			return "", fmt.Errorf("aiassistant: %s timed out after %s", bin, timeout)
		}
		return "", fmt.Errorf("aiassistant: %s failed: %w", bin, err)
	}
	return output, nil
}

// getJSON performs one GET and returns the body plus the status code.
func (c *Client) getJSON(ctx context.Context, address string, headers map[string]string) ([]byte, int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", aiUserAgent)
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := c.httpClient().Do(request)
	if err != nil {
		return nil, 0, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, response.StatusCode, err
	}
	return raw, response.StatusCode, nil
}

// DiscoverSources reports which backends are usable right now: the saved
// wallet entries, a local Ollama daemon, the three supported CLIs and the two
// cloud providers (AWS Bedrock, Google Vertex AI).
func (c *Client) DiscoverSources(ctx context.Context, entries []wallet.Entry) []SourceInfo {
	return c.DiscoverSourcesWithCloud(ctx, entries, c.cloudConfig())
}

// DiscoverSourcesWithCloud is DiscoverSources with explicit cloud settings.
// Empty CloudConfig fields fall back to the client's own Cloud and then to the
// environment.
func (c *Client) DiscoverSourcesWithCloud(ctx context.Context, entries []wallet.Entry, cloud CloudConfig) []SourceInfo {
	sources := make([]SourceInfo, 0, len(entries)+6)
	if len(entries) == 0 {
		sources = append(sources, SourceInfo{Kind: SourceVault, Label: "Vault key", Available: false, Detail: "no saved key"})
	}
	for _, entry := range entries {
		sources = append(sources, SourceInfo{
			Kind:          SourceVault,
			Label:         entry.Label,
			Available:     true,
			Detail:        entry.Endpoint,
			WalletEntryID: entry.ID,
		})
	}

	ollama := SourceInfo{Kind: SourceOllama, Label: "Ollama (local)"}
	if models, err := c.ollamaModels(ctx); err != nil {
		ollama.Detail = "not running"
	} else {
		ollama.Available = true
		ollama.Models = models
		ollama.Detail = fmt.Sprintf("%d local models", len(models))
		if len(models) == 0 {
			ollama.Detail = "running, no models pulled"
		}
	}
	sources = append(sources, ollama)

	for _, cli := range []struct{ kind, label, bin string }{
		{SourceCLIClaude, "Claude Code CLI", "claude"},
		{SourceCLICodex, "Codex CLI", "codex"},
		{SourceCLIOpenCode, "OpenCode CLI", "opencode"},
	} {
		info := SourceInfo{Kind: cli.kind, Label: cli.label}
		if path, err := c.resolveBinary(cli.bin); err == nil {
			info.Available = true
			info.Detail = path
		} else {
			info.Detail = cli.bin + " not installed"
		}
		sources = append(sources, info)
	}
	sources = append(sources, c.bedrockSourceInfo(cloud), c.vertexSourceInfo(cloud))
	return sources
}

// ListModels lists the models one source offers. The Vault source uses the
// saved secret for the endpoint's OpenAI-compatible /models call; nothing here
// ever returns the secret.
func (c *Client) ListModels(ctx context.Context, sourceKind string, entry *wallet.Entry, store wallet.Store) ([]ModelInfo, error) {
	return c.ListModelsWithCloud(ctx, sourceKind, entry, store, c.cloudConfig())
}

// ListModelsWithCloud is ListModels with explicit cloud settings.
func (c *Client) ListModelsWithCloud(ctx context.Context, sourceKind string, entry *wallet.Entry, store wallet.Store, cloud CloudConfig) ([]ModelInfo, error) {
	switch sourceKind {
	case SourceVault:
		return c.listVaultModels(ctx, entry, store)
	case SourceOllama:
		return c.ollamaModels(ctx)
	case SourceCLIClaude:
		if _, err := c.resolveBinary("claude"); err != nil {
			return nil, fmt.Errorf("aiassistant: claude is not installed: %w", err)
		}
		return claudeModels(), nil
	case SourceCLICodex:
		if _, err := c.resolveBinary("codex"); err != nil {
			return nil, fmt.Errorf("aiassistant: codex is not installed: %w", err)
		}
		return c.codexModels(), nil
	case SourceCLIOpenCode:
		if _, err := c.resolveBinary("opencode"); err != nil {
			return nil, fmt.Errorf("aiassistant: opencode is not installed: %w", err)
		}
		return c.openCodeModels(ctx)
	case SourceBedrock:
		return c.listBedrockModels(ctx, cloud)
	case SourceVertex:
		return c.listVertexModels(ctx, cloud)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownSource, sourceKind)
	}
}

func (c *Client) listVaultModels(ctx context.Context, entry *wallet.Entry, store wallet.Store) ([]ModelInfo, error) {
	if entry == nil {
		return nil, ErrNoWalletEntry
	}
	if store == nil {
		return nil, ErrNoStore
	}
	secret, err := store.Load(entry.ID)
	if err != nil {
		return nil, fmt.Errorf("aiassistant: the wallet key for %q is not available: %w", entry.Label, err)
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return nil, wallet.ErrSecretRequired
	}

	requestCtx, cancel := context.WithTimeout(ctx, modelsRequestTimeout)
	defer cancel()

	var lastErr error
	for _, address := range modelsURLs(entry.Endpoint) {
		raw, status, err := c.getJSON(requestCtx, address, map[string]string{"Authorization": "Bearer " + secret})
		if err != nil {
			lastErr = fmt.Errorf("aiassistant: models request failed: %w", err)
			continue
		}
		if status < 200 || status >= 300 {
			lastErr = fmt.Errorf("aiassistant: models request answered %d%s", status, errorDetail(raw, secret))
			continue
		}
		models := parseModelsDocument(raw, SourceVault)
		if len(models) == 0 {
			lastErr = ErrEmptyResponse
			continue
		}
		return orderModels(models, entry.Endpoint), nil
	}
	if lastErr == nil {
		lastErr = ErrEmptyResponse
	}
	return nil, lastErr
}

// modelRecord is one row of an OpenAI-compatible /models answer.
type modelRecord struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	Model       string `json:"model"`
}

func parseModelsDocument(raw []byte, source string) []ModelInfo {
	var document struct {
		Data   []modelRecord `json:"data"`
		Models []modelRecord `json:"models"`
	}
	records := []modelRecord{}
	if err := json.Unmarshal(raw, &document); err == nil {
		records = append(records, document.Data...)
		if len(records) == 0 {
			records = append(records, document.Models...)
		}
	}
	if len(records) == 0 {
		var plain []modelRecord
		if err := json.Unmarshal(raw, &plain); err == nil {
			records = plain
		}
	}

	seen := make(map[string]struct{}, len(records))
	models := make([]ModelInfo, 0, len(records))
	for _, record := range records {
		id := strings.TrimSpace(record.ID)
		if id == "" {
			id = strings.TrimSpace(record.Model)
		}
		if id == "" {
			continue
		}
		if _, duplicate := seen[id]; duplicate {
			continue
		}
		seen[id] = struct{}{}
		name := strings.TrimSpace(record.DisplayName)
		if name == "" {
			name = strings.TrimSpace(record.Name)
		}
		if name == "" {
			name = id
		}
		models = append(models, ModelInfo{
			ID:     id,
			Name:   name,
			Source: source,
			Free:   isFreeModel(id),
		})
		if len(models) == maxModels {
			break
		}
	}
	return models
}

// isFreeModel recognises OpenRouter's ":free" suffix.
func isFreeModel(id string) bool {
	return strings.Contains(strings.ToLower(id), ":free")
}

// orderModels puts free models first, but only on OpenRouter where the suffix
// means something.
func orderModels(models []ModelInfo, endpoint string) []ModelInfo {
	if len(models) < 2 || !strings.Contains(strings.ToLower(endpoint), "openrouter.ai") {
		return models
	}
	ordered := append([]ModelInfo(nil), models...)
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].Free && !ordered[j].Free })
	return ordered
}

// modelsURLs normalises the saved endpoint into /models candidates. A base that
// already names a version path gets one candidate; a bare host gets two, since
// gateways disagree on whether /models lives at the root or under /v1.
func modelsURLs(endpoint string) []string {
	base := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if base == "" {
		return nil
	}
	if strings.HasSuffix(base, "/models") {
		return []string{base}
	}
	if hasAPIVersionSuffix(base) {
		return []string{base + "/models"}
	}
	return []string{base + "/models", base + "/v1/models"}
}

// hasAPIVersionSuffix reports a base URL that already ends in an API version
// path, so only the final segment has to be appended.
func hasAPIVersionSuffix(base string) bool {
	for _, suffix := range []string{"/v1", "/openai", "/v1beta", "/v2", "/api"} {
		if strings.HasSuffix(base, suffix) {
			return true
		}
	}
	return false
}

// chatCompletionsURLs mirrors modelsURLs for the chat call.
func chatCompletionsURLs(endpoint string) []string {
	base := strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if base == "" {
		return nil
	}
	if strings.HasSuffix(base, "/chat/completions") {
		return []string{base}
	}
	if hasAPIVersionSuffix(base) {
		return []string{base + "/chat/completions"}
	}
	return []string{base + "/chat/completions", base + "/v1/chat/completions"}
}

// ollamaModels lists what the local daemon has pulled.
func (c *Client) ollamaModels(ctx context.Context) ([]ModelInfo, error) {
	probeCtx, cancel := context.WithTimeout(ctx, ollamaProbeTimeout)
	defer cancel()
	raw, status, err := c.getJSON(probeCtx, c.ollamaBase()+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("aiassistant: ollama answered %d", status)
	}
	var document struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, fmt.Errorf("aiassistant: ollama answered with an unreadable document")
	}
	models := make([]ModelInfo, 0, len(document.Models))
	for _, record := range document.Models {
		id := strings.TrimSpace(record.Model)
		if id == "" {
			id = strings.TrimSpace(record.Name)
		}
		if id == "" {
			continue
		}
		models = append(models, ModelInfo{ID: id, Name: id, Source: SourceOllama})
	}
	return models, nil
}

// claudeModels are the aliases the Claude Code CLI accepts.
func claudeModels() []ModelInfo {
	return []ModelInfo{
		{ID: "haiku", Name: "Claude Haiku", Source: SourceCLIClaude},
		{ID: "sonnet", Name: "Claude Sonnet", Source: SourceCLIClaude},
		{ID: "opus", Name: "Claude Opus", Source: SourceCLIClaude},
		{ID: "claude-sonnet-4-5", Name: "Claude Sonnet 4.5", Source: SourceCLIClaude},
		{ID: "claude-haiku-4-5", Name: "Claude Haiku 4.5", Source: SourceCLIClaude},
	}
}

// codexFallbackModels are used when the CLI has no model cache on disk.
var codexFallbackModels = []string{"gpt-5.4-mini", "gpt-5.4", "o4-mini"}

// codexModels reads the CLI's own model cache when it exists, so the list
// follows the installed version instead of a hard-coded guess.
func (c *Client) codexModels() []ModelInfo {
	slugs := codexFallbackModels
	if home, err := c.homeDir(); err == nil {
		if raw, err := os.ReadFile(filepath.Join(home, ".codex", "models_cache.json")); err == nil {
			if found := codexSlugs(raw); len(found) > 0 {
				slugs = found
			}
		}
	}
	models := make([]ModelInfo, 0, len(slugs))
	for _, slug := range slugs {
		models = append(models, ModelInfo{ID: slug, Name: slug, Source: SourceCLICodex})
	}
	return models
}

// codexSlugs pulls plausible model slugs out of the cache document, which has
// no stable schema across CLI releases.
func codexSlugs(raw []byte) []string {
	var document any
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil
	}
	seen := map[string]struct{}{}
	var slugs []string
	walkStrings(document, func(value string) {
		trimmed := strings.TrimSpace(value)
		if !plausibleSlug(trimmed) {
			return
		}
		if _, duplicate := seen[trimmed]; duplicate {
			return
		}
		seen[trimmed] = struct{}{}
		slugs = append(slugs, trimmed)
	})
	sort.Strings(slugs)
	return slugs
}

// slugNoise are document keys that look like slugs but are not models.
var slugNoise = map[string]bool{
	"models": true, "model": true, "data": true, "object": true, "id": true,
	"slug": true, "name": true, "display_name": true, "version": true,
	"provider": true, "openai": true, "codex": true, "cached_at": true,
	"created_at": true, "updated_at": true, "default": true,
}

func plausibleSlug(value string) bool {
	if len(value) < 3 || len(value) > 64 {
		return false
	}
	if strings.ContainsAny(value, " \t\n/:@,{}[]\"") {
		return false
	}
	if slugNoise[strings.ToLower(value)] {
		return false
	}
	return strings.ContainsAny(value, "0123456789-.")
}

func walkStrings(value any, visit func(string)) {
	switch typed := value.(type) {
	case string:
		visit(typed)
	case []any:
		for _, item := range typed {
			walkStrings(item, visit)
		}
	case map[string]any:
		for _, item := range typed {
			walkStrings(item, visit)
		}
	}
}

// openCodeModels runs `opencode models` and keeps the provider/model lines.
func (c *Client) openCodeModels(ctx context.Context) ([]ModelInfo, error) {
	output, err := c.runCLI(ctx, opencodeModelsTimeout, "opencode", []string{"models"}, "")
	if err != nil {
		return nil, err
	}
	models := make([]ModelInfo, 0, 8)
	seen := map[string]struct{}{}
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || !strings.Contains(trimmed, "/") {
			continue
		}
		if _, duplicate := seen[trimmed]; duplicate {
			continue
		}
		seen[trimmed] = struct{}{}
		models = append(models, ModelInfo{ID: trimmed, Name: trimmed, Source: SourceCLIOpenCode})
		if len(models) == maxOpenCodeModels {
			break
		}
	}
	return models, nil
}
