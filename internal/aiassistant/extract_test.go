package aiassistant

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// openAIChatAnswer is what a model replies with: a fenced JSON object with a
// string amount, the sloppiest spelling worth supporting.
const openAIChatAnswer = "```json\n{\"found\":true,\"amount\":\"12.34\",\"currency\":\"usd\",\"confidence\":\"HIGH\",\"note\":\"wallet credit\"}\n```"

func vaultFixture(t *testing.T) (*httptest.Server, *wallet.Entry, wallet.Store, *string) {
	t.Helper()
	const secret = "sk-or-test-secret"
	var chatBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			io.WriteString(w, `{"error":"invalid api key"}`)
			return
		}
		switch r.URL.Path {
		case "/api/v1/models":
			json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{
				{"id": "openai/gpt-4o", "name": "GPT-4o"},
				{"id": "nvidia/nemotron-nano-9b-v2:free"},
				{"id": "meta/llama-3:free"},
			}})
		case "/api/v1/chat/completions":
			raw, _ := io.ReadAll(r.Body)
			chatBody = string(raw)
			json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]string{"content": openAIChatAnswer}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	entry := &wallet.Entry{ID: "openrouter", Label: "OpenRouter", Endpoint: server.URL + "/api/v1"}
	store := wallet.NewMemoryStore()
	if err := store.Save(entry.ID, secret); err != nil {
		t.Fatalf("save secret: %v", err)
	}
	return server, entry, store, &chatBody
}

func TestListModelsVault(t *testing.T) {
	_, entry, store, _ := vaultFixture(t)
	client := NewClient()
	models, err := client.ListModels(context.Background(), SourceVault, entry, store)
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models) != 3 {
		t.Fatalf("models = %+v", models)
	}
	free := map[string]bool{}
	for _, model := range models {
		free[model.ID] = model.Free
		if model.Source != SourceVault {
			t.Fatalf("source = %q", model.Source)
		}
	}
	if !free["nvidia/nemotron-nano-9b-v2:free"] || free["openai/gpt-4o"] {
		t.Fatalf("free flags = %+v", free)
	}
}

func TestListModelsVaultBareHost(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"data":[{"id":"deepseek-chat"}]}`)
	}))
	defer server.Close()
	entry := &wallet.Entry{ID: "deepseek", Label: "DeepSeek", Endpoint: server.URL}
	store := wallet.NewMemoryStore()
	if err := store.Save(entry.ID, "sk-deepseek-secret"); err != nil {
		t.Fatal(err)
	}
	models, err := NewClient().ListModels(context.Background(), SourceVault, entry, store)
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models) != 1 || models[0].ID != "deepseek-chat" {
		t.Fatalf("models = %+v", models)
	}
}

func TestListModelsVaultMissingEntry(t *testing.T) {
	if _, err := NewClient().ListModels(context.Background(), SourceVault, nil, wallet.NewMemoryStore()); !errors.Is(err, ErrNoWalletEntry) {
		t.Fatalf("err = %v", err)
	}
}

func TestOrderModelsFreeFirstOnOpenRouter(t *testing.T) {
	models := []ModelInfo{{ID: "paid"}, {ID: "free", Free: true}, {ID: "other"}}
	ordered := orderModels(models, "https://openrouter.ai/api/v1")
	if ordered[0].ID != "free" {
		t.Fatalf("ordered = %+v", ordered)
	}
	same := orderModels(models, "https://api.groq.com/openai/v1")
	if same[0].ID != "paid" {
		t.Fatalf("non-OpenRouter order changed: %+v", same)
	}
}

func TestListModelsOllama(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"models":[{"name":"llama3.2:latest","model":"llama3.2:latest"},{"name":"qwen2.5-coder:7b"}]}`)
	}))
	defer server.Close()
	client := NewClient()
	client.OllamaURL = server.URL
	models, err := client.ListModels(context.Background(), SourceOllama, nil, nil)
	if err != nil {
		t.Fatalf("list models: %v", err)
	}
	if len(models) != 2 || models[1].ID != "qwen2.5-coder:7b" || models[0].Source != SourceOllama {
		t.Fatalf("models = %+v", models)
	}
}

func TestDiscoverSources(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"models":[{"name":"llama3.2:latest"}]}`)
	}))
	defer server.Close()
	client := NewClient()
	client.OllamaURL = server.URL
	client.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	client.RunCLI = func(context.Context, string, []string, string) (string, error) { return "", nil }

	sources := client.DiscoverSources(context.Background(), nil)
	if len(sources) != 7 {
		t.Fatalf("sources = %+v", sources)
	}
	if sources[0].Kind != SourceVault || sources[0].Available {
		t.Fatalf("vault = %+v", sources[0])
	}
	if sources[1].Kind != SourceOllama || !sources[1].Available || len(sources[1].Models) != 1 {
		t.Fatalf("ollama = %+v", sources[1])
	}
	for _, source := range sources[2:] {
		if source.Available {
			t.Fatalf("%s should be unavailable: %+v", source.Kind, source)
		}
	}

	entries := []wallet.Entry{{ID: "openrouter", Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1"}}
	sources = client.DiscoverSources(context.Background(), entries)
	if len(sources) != 7 || sources[0].Kind != SourceVault || !sources[0].Available || sources[0].WalletEntryID != "openrouter" {
		t.Fatalf("sources with entry = %+v", sources)
	}
}

func TestExtractBalanceVault(t *testing.T) {
	_, entry, store, chatBody := vaultFixture(t)
	client := NewClient()
	raw := "Dashboard\nAPI key: sk-or-test-secret\nEmail: mehdi@example.com\nAvailable Balance\n$12.40 USD"

	result, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind:  SourceVault,
		WalletEntry: entry,
		Store:       store,
		Model:       "test/model",
		RawText:     raw,
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !result.Found || result.Amount != 12.34 || result.Currency != "USD" {
		t.Fatalf("result = %+v", result)
	}
	if result.Formatted != "$12.34" || result.Confidence != "high" || result.ModelUsed != "test/model" || result.SourceUsed != SourceVault {
		t.Fatalf("result = %+v", result)
	}
	if strings.Contains(result.SanitizedText, "sk-or-test-secret") || strings.Contains(result.SanitizedText, "mehdi@example.com") {
		t.Fatalf("sanitized text leaked: %q", result.SanitizedText)
	}
	if !strings.Contains(result.SanitizedText, "12.40") {
		t.Fatalf("sanitized text lost the balance: %q", result.SanitizedText)
	}

	if strings.Contains(*chatBody, "sk-or-test-secret") || strings.Contains(*chatBody, "mehdi@example.com") {
		t.Fatalf("request body leaked the secret or the email: %s", *chatBody)
	}
	var payload struct {
		Model       string  `json:"model"`
		Temperature float64 `json:"temperature"`
		MaxTokens   int     `json:"max_tokens"`
		Messages    []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal([]byte(*chatBody), &payload); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if payload.Model != "test/model" || payload.Temperature != 0 || payload.MaxTokens != 200 || len(payload.Messages) != 2 {
		t.Fatalf("payload = %+v", payload)
	}
	if !strings.Contains(payload.Messages[1].Content, "12.40") {
		t.Fatalf("user message = %q", payload.Messages[1].Content)
	}
}

func TestExtractBalanceVaultErrorDoesNotLeakSecret(t *testing.T) {
	const secret = "sk-or-leaked-secret-123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid key `+secret+`"}`)
	}))
	defer server.Close()
	entry := &wallet.Entry{ID: "openrouter", Label: "OpenRouter", Endpoint: server.URL + "/api/v1"}
	store := wallet.NewMemoryStore()
	if err := store.Save(entry.ID, secret); err != nil {
		t.Fatal(err)
	}
	_, err := NewClient().ExtractBalance(context.Background(), ExtractRequest{
		SourceKind:  SourceVault,
		WalletEntry: entry,
		Store:       store,
		Model:       "test/model",
		RawText:     "Available Balance: $1.00",
	})
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), "leaked") {
		t.Fatalf("error leaked the secret: %v", err)
	}
}

func TestExtractBalanceOllama(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Model    string `json:"model"`
			Stream   bool   `json:"stream"`
			Format   string `json:"format"`
			Messages []any  `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode: %v", err)
		}
		if payload.Model != "llama3.2" || payload.Stream || payload.Format != "json" || len(payload.Messages) != 2 {
			t.Errorf("payload = %+v", payload)
		}
		json.NewEncoder(w).Encode(map[string]any{
			"message": map[string]string{"content": `{"found":true,"amount":3.5,"currency":"EUR","confidence":"medium","note":"credits"}`},
		})
	}))
	defer server.Close()
	client := NewClient()
	client.OllamaURL = server.URL
	result, err := client.ExtractBalance(context.Background(), ExtractRequest{
		SourceKind: SourceOllama,
		Model:      "llama3.2",
		RawText:    "Credit balance: €3.50",
	})
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if !result.Found || result.Amount != 3.5 || result.Currency != "EUR" || result.Formatted != "€3.50" {
		t.Fatalf("result = %+v", result)
	}
}

func TestExtractBalanceCLI(t *testing.T) {
	cases := []struct {
		name      string
		kind      string
		model     string
		bin       string
		wantArgs  []string
		wantStdin bool
		answer    string
	}{
		{
			name: "claude", kind: SourceCLIClaude, model: "haiku", bin: "claude",
			wantArgs:  []string{"-p", "--model", "haiku", "--output-format", "text", "--no-session-persistence"},
			wantStdin: true,
			answer:    openAIChatAnswer,
		},
		{
			name: "codex", kind: SourceCLICodex, model: "gpt-5.4-mini", bin: "codex",
			wantArgs:  []string{"exec", "-m", "gpt-5.4-mini", "--skip-git-repo-check", "-"},
			wantStdin: true,
			answer:    "```json\n{\"found\":false,\"amount\":0,\"currency\":\"USD\",\"confidence\":\"low\",\"note\":\"none\"}\n```",
		},
		{
			name: "opencode", kind: SourceCLIOpenCode, model: "openai/gpt-4o", bin: "opencode",
			answer: `{"found":true,"amount":1.5,"currency":"USD","confidence":"high","note":"ok"}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := NewClient()
			client.LookPath = func(name string) (string, error) { return "/fake/" + name, nil }
			var gotBin string
			var gotArgs []string
			var gotStdin string
			client.RunCLI = func(_ context.Context, bin string, args []string, stdin string) (string, error) {
				gotBin, gotArgs, gotStdin = bin, args, stdin
				return tc.answer, nil
			}
			result, err := client.ExtractBalance(context.Background(), ExtractRequest{
				SourceKind: tc.kind,
				Model:      tc.model,
				RawText:    "Available Balance: $2.00",
			})
			if err != nil {
				t.Fatalf("extract: %v", err)
			}
			if result.SourceUsed != tc.kind || result.ModelUsed != tc.model {
				t.Fatalf("result = %+v", result)
			}
			if gotBin != "/fake/"+tc.bin {
				t.Fatalf("bin = %q", gotBin)
			}
			if tc.wantArgs != nil {
				if len(gotArgs) != len(tc.wantArgs) {
					t.Fatalf("args = %v, want %v", gotArgs, tc.wantArgs)
				}
				for i, want := range tc.wantArgs {
					if gotArgs[i] != want {
						t.Fatalf("args = %v, want %v", gotArgs, tc.wantArgs)
					}
				}
			} else {
				if len(gotArgs) != 4 || gotArgs[0] != "run" || gotArgs[1] != "-m" || gotArgs[2] != tc.model {
					t.Fatalf("args = %v", gotArgs)
				}
				if !strings.Contains(gotArgs[3], "SNIPPET") {
					t.Fatalf("prompt arg = %q", gotArgs[3])
				}
			}
			if tc.wantStdin {
				if !strings.Contains(gotStdin, "SNIPPET") || !strings.Contains(gotStdin, "$2.00") {
					t.Fatalf("stdin = %q", gotStdin)
				}
			} else if gotStdin != "" {
				t.Fatalf("stdin = %q, want empty", gotStdin)
			}
		})
	}
}

func TestListModelsCLIs(t *testing.T) {
	client := NewClient()
	client.LookPath = func(string) (string, error) { return "/fake/cli", nil }

	models, err := client.ListModels(context.Background(), SourceCLIClaude, nil, nil)
	if err != nil || len(models) != 5 || models[0].ID != "haiku" {
		t.Fatalf("claude models = %+v, err = %v", models, err)
	}

	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	cache := `{"models":[{"slug":"gpt-5.4"},{"slug":"o4-mini"},{"slug":"models"}]}`
	if err := os.WriteFile(filepath.Join(home, ".codex", "models_cache.json"), []byte(cache), 0o644); err != nil {
		t.Fatal(err)
	}
	client.UserHomeDir = func() (string, error) { return home, nil }
	models, err = client.ListModels(context.Background(), SourceCLICodex, nil, nil)
	if err != nil {
		t.Fatalf("codex models: %v", err)
	}
	found := map[string]bool{}
	for _, model := range models {
		found[model.ID] = true
	}
	if !found["gpt-5.4"] || !found["o4-mini"] || found["models"] {
		t.Fatalf("codex models = %+v", models)
	}

	client.RunCLI = func(context.Context, string, []string, string) (string, error) {
		return "openai/gpt-4o\n\nanthropic/claude-sonnet-4-5\nnoise line\n", nil
	}
	models, err = client.ListModels(context.Background(), SourceCLIOpenCode, nil, nil)
	if err != nil || len(models) != 2 || models[1].ID != "anthropic/claude-sonnet-4-5" {
		t.Fatalf("opencode models = %+v, err = %v", models, err)
	}
}

func TestListModelsCLIMissingBinary(t *testing.T) {
	client := NewClient()
	client.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	if _, err := client.ListModels(context.Background(), SourceCLICodex, nil, nil); err == nil {
		t.Fatal("expected an error")
	}
}

func TestExtractBalanceGuards(t *testing.T) {
	client := NewClient()

	if _, err := client.ExtractBalance(context.Background(), ExtractRequest{SourceKind: "nope", Model: "m", RawText: "Balance: $1.00"}); !errors.Is(err, ErrUnknownSource) {
		t.Fatalf("unknown source err = %v", err)
	}
	result, err := client.ExtractBalance(context.Background(), ExtractRequest{SourceKind: SourceOllama, Model: "m", RawText: "hello there"})
	if !errors.Is(err, ErrNoRelevantText) {
		t.Fatalf("empty text err = %v", err)
	}
	if result.SanitizedText != "" {
		t.Fatalf("sanitized text = %q", result.SanitizedText)
	}
	if _, err := client.ExtractBalance(context.Background(), ExtractRequest{SourceKind: SourceOllama, RawText: "Balance: $1.00"}); !errors.Is(err, ErrModelRequired) {
		t.Fatalf("missing model err = %v", err)
	}
	if _, err := client.ExtractBalance(context.Background(), ExtractRequest{SourceKind: SourceVault, Model: "m", RawText: "Balance: $1.00"}); !errors.Is(err, ErrNoWalletEntry) {
		t.Fatalf("missing entry err = %v", err)
	}
}

func TestParseExtraction(t *testing.T) {
	cases := []struct {
		name           string
		raw            string
		wantErr        bool
		wantFound      bool
		wantAmount     float64
		wantCurrency   string
		wantConfidence string
	}{
		{name: "fenced", raw: "```json\n{\"found\":true,\"amount\":12.34,\"currency\":\"usd\",\"confidence\":\"high\",\"note\":\"n\"}\n```", wantFound: true, wantAmount: 12.34, wantCurrency: "USD", wantConfidence: "high"},
		{name: "prose and money string", raw: "Sure! Here it is:\n{\"found\":true,\"amount\":\"$1,234.56\",\"currency\":\"$\",\"confidence\":\"very high\"}\nHope it helps", wantFound: true, wantAmount: 1234.56, wantCurrency: "USD", wantConfidence: "high"},
		{name: "comma decimal", raw: `{"found":true,"amount":"12,34","currency":"eur"}`, wantFound: true, wantAmount: 12.34, wantCurrency: "EUR", wantConfidence: "medium"},
		{name: "not found", raw: `{"found":false,"amount":0,"confidence":"low"}`, wantFound: false, wantAmount: 0, wantCurrency: "USD", wantConfidence: "low"},
		{name: "amount only", raw: `{"amount":7.5}`, wantFound: true, wantAmount: 7.5, wantCurrency: "USD", wantConfidence: "medium"},
		{name: "unknown confidence", raw: `{"found":true,"amount":1,"confidence":"certain"}`, wantFound: true, wantAmount: 1, wantCurrency: "USD", wantConfidence: "medium"},
		{name: "no json", raw: "I could not find a balance.", wantErr: true},
		{name: "broken json", raw: `{"found":true, "amount": }`, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseExtraction(tc.raw)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parse: %v", err)
			}
			if got.Found != tc.wantFound || got.Amount != tc.wantAmount || got.Currency != tc.wantCurrency || got.Confidence != tc.wantConfidence {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

func TestFreeProviders(t *testing.T) {
	providers := FreeProviders()
	if len(providers) != 6 {
		t.Fatalf("providers = %d, want 6", len(providers))
	}
	wanted := []string{"openrouter", "google-ai-studio", "groq", "cerebras", "mistral", "nvidia-nim"}
	seen := map[string]bool{}
	for _, provider := range providers {
		if provider.ID == "" || provider.Name == "" || provider.SuggestedModel == "" || provider.Badge == "" || provider.FreeQuota == "" {
			t.Fatalf("incomplete provider: %+v", provider)
		}
		if !strings.HasPrefix(provider.Endpoint, "https://") || !strings.HasPrefix(provider.SignupURL, "https://") || !strings.HasPrefix(provider.DocsURL, "https://") {
			t.Fatalf("provider URLs = %+v", provider)
		}
		if len(provider.StepsEN) != 3 || len(provider.StepsIT) != 3 {
			t.Fatalf("%s steps = %d/%d", provider.ID, len(provider.StepsEN), len(provider.StepsIT))
		}
		seen[provider.ID] = true
	}
	for _, id := range wanted {
		if !seen[id] {
			t.Fatalf("provider %q missing", id)
		}
	}
}
