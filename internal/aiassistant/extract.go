package aiassistant

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"github.com/mehdizabo/QuotaVault/internal/wallet"
)

// ErrNoRelevantText means the paste held nothing about money after
// sanitizing, so no model was called.
var ErrNoRelevantText = errors.New("aiassistant: no balance-relevant text after sanitizing")

// ExtractRequest is one balance extraction: which backend, which model and
// the raw text the user pasted.
type ExtractRequest struct {
	SourceKind  string
	WalletEntry *wallet.Entry
	Store       wallet.Store
	Model       string
	RawText     string
	// Cloud overrides the client's CloudConfig field by field when non-empty.
	Cloud CloudConfig
}

// BalanceExtraction is the parsed answer plus the provenance the UI shows.
type BalanceExtraction struct {
	Found         bool    `json:"found"`
	Amount        float64 `json:"amount"`
	Currency      string  `json:"currency"`
	Formatted     string  `json:"formatted"`
	Confidence    string  `json:"confidence"`
	Note          string  `json:"note"`
	SanitizedText string  `json:"sanitizedText"`
	ModelUsed     string  `json:"modelUsed"`
	SourceUsed    string  `json:"sourceUsed"`
}

// extractionSystemPrompt is deliberately tiny: small local models follow a
// short contract far better than a long one.
const extractionSystemPrompt = `You read one sanitized text snippet and report the spendable wallet balance it contains.
Answer with ONE JSON object and nothing else, no markdown, no prose:
{"found":true,"amount":12.34,"currency":"USD","confidence":"high","note":"short reason"}
Rules:
- Report only the balance the user can spend (wallet, credits, prepaid, remaining). Never a price, a rate limit, a plan price or a usage percentage, unless it is the only balance in the snippet.
- amount is a plain number with a dot decimal separator, no symbols and no thousands separators.
- currency is a 3-letter ISO code (USD, EUR, CNY, GBP, JPY, ...). Infer it from the symbol or words, default USD.
- confidence is exactly one of high, medium, low.
- If the snippet holds no balance at all: {"found":false,"amount":0,"currency":"USD","confidence":"low","note":"no balance in the text"}`

// extractionUserTemplate wraps the snippet. The snippet is already sanitized.
const extractionUserTemplate = "SNIPPET:\n```\n%s\n```\nJSON:"

// ExtractBalance sanitizes the paste, asks the selected backend for the balance
// and parses its JSON answer. The wallet secret is used only in the request
// header and never reaches the result or an error.
func (c *Client) ExtractBalance(ctx context.Context, req ExtractRequest) (BalanceExtraction, error) {
	result := BalanceExtraction{
		SourceUsed: req.SourceKind,
		ModelUsed:  req.Model,
		Currency:   "USD",
		Confidence: "low",
	}
	sanitized := SanitizeForBalance(req.RawText)
	result.SanitizedText = sanitized.Cleaned
	if strings.TrimSpace(sanitized.Cleaned) == "" {
		return result, ErrNoRelevantText
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		return result, ErrModelRequired
	}

	var (
		answer string
		err    error
	)
	switch req.SourceKind {
	case SourceVault:
		answer, err = c.vaultChat(ctx, req, model, sanitized.Cleaned)
	case SourceOllama:
		answer, err = c.ollamaChat(ctx, model, sanitized.Cleaned)
	case SourceCLIClaude:
		answer, err = c.runCLI(ctx, cliExtractTimeout, "claude",
			[]string{"-p", "--model", model, "--output-format", "text", "--no-session-persistence"},
			buildPrompt(sanitized.Cleaned))
	case SourceCLICodex:
		answer, err = c.runCLI(ctx, cliExtractTimeout, "codex",
			[]string{"exec", "-m", model, "--skip-git-repo-check", "-"},
			buildPrompt(sanitized.Cleaned))
	case SourceCLIOpenCode:
		answer, err = c.runCLI(ctx, cliExtractTimeout, "opencode",
			[]string{"run", "-m", model, buildPrompt(sanitized.Cleaned)}, "")
	case SourceBedrock:
		answer, err = c.bedrockChat(ctx, c.cloudFor(req), model, sanitized.Cleaned)
	case SourceVertex:
		answer, err = c.vertexChat(ctx, c.cloudFor(req), model, sanitized.Cleaned)
	default:
		return result, fmt.Errorf("%w: %q", ErrUnknownSource, req.SourceKind)
	}
	if err != nil {
		return result, err
	}
	if strings.TrimSpace(answer) == "" {
		return result, ErrEmptyResponse
	}

	parsed, err := parseExtraction(answer)
	if err != nil {
		return result, err
	}
	parsed.SanitizedText = sanitized.Cleaned
	parsed.ModelUsed = model
	parsed.SourceUsed = req.SourceKind
	return parsed, nil
}

// cloudFor merges the request's CloudConfig over the client's: a non-empty
// request field wins.
func (c *Client) cloudFor(req ExtractRequest) CloudConfig {
	cloud := c.cloudConfig()
	if value := strings.TrimSpace(req.Cloud.BedrockRegion); value != "" {
		cloud.BedrockRegion = value
	}
	if value := strings.TrimSpace(req.Cloud.VertexProject); value != "" {
		cloud.VertexProject = value
	}
	if value := strings.TrimSpace(req.Cloud.VertexLocation); value != "" {
		cloud.VertexLocation = value
	}
	return cloud
}

// buildPrompt is the single-shot prompt used by the CLIs.
func buildPrompt(snippet string) string {
	return extractionSystemPrompt + "\n\n" + fmt.Sprintf(extractionUserTemplate, snippet)
}

// vaultChat calls the Vault entry's OpenAI-compatible chat endpoint.
func (c *Client) vaultChat(ctx context.Context, req ExtractRequest, model, snippet string) (string, error) {
	if req.WalletEntry == nil {
		return "", ErrNoWalletEntry
	}
	if req.Store == nil {
		return "", ErrNoStore
	}
	secret, err := req.Store.Load(req.WalletEntry.ID)
	if err != nil {
		return "", fmt.Errorf("aiassistant: the wallet key for %q is not available: %w", req.WalletEntry.Label, err)
	}
	secret = strings.TrimSpace(secret)
	if secret == "" {
		return "", wallet.ErrSecretRequired
	}

	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": extractionSystemPrompt},
			{"role": "user", "content": fmt.Sprintf(extractionUserTemplate, snippet)},
		},
		"temperature": 0,
		"max_tokens":  200,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	var lastErr error
	for _, address := range chatCompletionsURLs(req.WalletEntry.Endpoint) {
		answer, retry, err := c.postOpenAIChat(ctx, address, secret, body)
		if err == nil {
			return answer, nil
		}
		lastErr = err
		if !retry {
			break
		}
	}
	if lastErr == nil {
		lastErr = ErrEmptyResponse
	}
	return "", lastErr
}

// postOpenAIChat performs one chat completion and reports whether another path
// is worth trying (a 404/405 usually means the endpoint lives elsewhere).
func (c *Client) postOpenAIChat(ctx context.Context, address, secret string, body []byte) (string, bool, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Authorization", "Bearer "+secret)
	request.Header.Set("User-Agent", aiUserAgent)

	response, err := c.httpClient().Do(request)
	if err != nil {
		return "", false, fmt.Errorf("aiassistant: the assistant endpoint did not answer: %w", err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 256<<10))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		retry := response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed
		return "", retry, fmt.Errorf("aiassistant: the assistant endpoint answered %s%s", response.Status, errorDetail(raw, secret))
	}

	var document struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Text string `json:"text"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", false, fmt.Errorf("aiassistant: the assistant answered with an unreadable document")
	}
	if len(document.Choices) == 0 {
		return "", false, ErrEmptyResponse
	}
	answer := strings.TrimSpace(document.Choices[0].Message.Content)
	if answer == "" {
		answer = strings.TrimSpace(document.Choices[0].Text)
	}
	if answer == "" {
		return "", false, ErrEmptyResponse
	}
	return answer, false, nil
}

// ollamaChat calls the local daemon's /api/chat in JSON mode.
func (c *Client) ollamaChat(ctx context.Context, model, snippet string) (string, error) {
	payload := map[string]any{
		"model": model,
		"messages": []map[string]string{
			{"role": "system", "content": extractionSystemPrompt},
			{"role": "user", "content": fmt.Sprintf(extractionUserTemplate, snippet)},
		},
		"stream": false,
		"format": "json",
		"options": map[string]any{
			"temperature": 0,
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	address := c.ollamaBase() + "/api/chat"
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", aiUserAgent)

	response, err := c.httpClient().Do(request)
	if err != nil {
		return "", fmt.Errorf("aiassistant: ollama did not answer: %w", err)
	}
	defer response.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(response.Body, 256<<10))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("aiassistant: ollama answered %s%s", response.Status, errorDetail(raw, ""))
	}
	var document struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
		Response string `json:"response"`
		Error    string `json:"error"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return "", fmt.Errorf("aiassistant: ollama answered with an unreadable document")
	}
	if strings.TrimSpace(document.Error) != "" {
		return "", fmt.Errorf("aiassistant: ollama: %s", trimDetail(maskText(document.Error)))
	}
	answer := strings.TrimSpace(document.Message.Content)
	if answer == "" {
		answer = strings.TrimSpace(document.Response)
	}
	if answer == "" {
		return "", ErrEmptyResponse
	}
	return answer, nil
}

// errorDetail renders a short, masked body excerpt for an error message. The
// secret itself is scrubbed too, in case a provider echoes it back.
func errorDetail(body []byte, secret string) string {
	detail := trimDetail(maskText(string(body)))
	if secret != "" && len(secret) >= 8 {
		detail = strings.ReplaceAll(detail, secret, "[REDACTED]")
	}
	if detail == "" {
		return ""
	}
	return " - " + detail
}

// trimDetail collapses whitespace and caps the length.
func trimDetail(text string) string {
	detail := strings.Join(strings.Fields(text), " ")
	runes := []rune(detail)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return detail
}

// parseExtraction reads the model's answer, tolerating markdown fences, prose
// around the object and amounts sent as strings.
func parseExtraction(raw string) (BalanceExtraction, error) {
	object := extractJSONObject(raw)
	if object == "" {
		return BalanceExtraction{}, fmt.Errorf("aiassistant: the assistant did not answer with JSON")
	}
	var document map[string]any
	if err := json.Unmarshal([]byte(object), &document); err != nil {
		return BalanceExtraction{}, fmt.Errorf("aiassistant: the assistant answered with invalid JSON")
	}

	out := BalanceExtraction{Currency: "USD", Confidence: "medium"}
	amount, hasAmount := parseAmountValue(document["amount"])
	out.Amount = amount
	if found, ok := document["found"].(bool); ok {
		out.Found = found
	} else {
		out.Found = hasAmount && amount > 0
	}
	if currency := normalizeCurrency(document["currency"]); currency != "" {
		out.Currency = currency
	}
	out.Confidence = normalizeConfidence(document["confidence"], out.Found)
	out.Note = trimDetail(stringValue(document["note"]))
	if out.Found {
		out.Formatted = wallet.FormatMoney(out.Amount, out.Currency)
	}
	return out, nil
}

// extractJSONObject strips a markdown fence and keeps the outermost object.
func extractJSONObject(raw string) string {
	text := strings.TrimSpace(raw)
	if index := strings.Index(text, "```"); index >= 0 {
		rest := text[index+3:]
		if newline := strings.IndexByte(rest, '\n'); newline >= 0 {
			rest = rest[newline+1:]
		}
		if end := strings.Index(rest, "```"); end >= 0 {
			rest = rest[:end]
		}
		text = strings.TrimSpace(rest)
	}
	start := strings.Index(text, "{")
	end := strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return ""
	}
	return text[start : end+1]
}

// parseAmountValue accepts a JSON number or any decimal string the model sends
// ("$12.34", "1,234.56", "12,34").
func parseAmountValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		return parseAmountString(typed)
	}
	return 0, false
}

func parseAmountString(raw string) (float64, bool) {
	var digits strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) || r == '.' || r == ',' || r == '-' {
			digits.WriteRune(r)
		}
	}
	cleaned := digits.String()
	switch {
	case strings.Contains(cleaned, ",") && strings.Contains(cleaned, "."):
		// Both separators: the comma groups thousands.
		cleaned = strings.ReplaceAll(cleaned, ",", "")
	case strings.Contains(cleaned, ","):
		index := strings.LastIndex(cleaned, ",")
		if len(cleaned)-index-1 <= 2 {
			cleaned = cleaned[:index] + "." + cleaned[index+1:]
		} else {
			cleaned = strings.ReplaceAll(cleaned, ",", "")
		}
	}
	amount, err := strconv.ParseFloat(cleaned, 64)
	if err != nil {
		return 0, false
	}
	return amount, true
}

// currencySymbolsToCodes maps the money signs a snippet may carry.
var currencySymbolsToCodes = []struct{ symbol, code string }{
	{"€", "EUR"},
	{"£", "GBP"},
	{"$", "USD"},
	{"₩", "KRW"},
	{"₹", "INR"},
	{"¥", "CNY"},
}

// normalizeCurrency turns "usd", "USD$", "$" or "US$" into an ISO code.
func normalizeCurrency(value any) string {
	raw := strings.TrimSpace(stringValue(value))
	if raw == "" {
		return ""
	}
	for _, pair := range currencySymbolsToCodes {
		if strings.Contains(raw, pair.symbol) {
			return pair.code
		}
	}
	var letters strings.Builder
	for _, r := range raw {
		if unicode.IsLetter(r) {
			letters.WriteRune(unicode.ToUpper(r))
		}
	}
	code := letters.String()
	if len(code) < 3 {
		return ""
	}
	code = code[:3]
	if code == "RMB" {
		return "CNY"
	}
	return code
}

// normalizeConfidence clamps whatever the model said to the three levels.
func normalizeConfidence(value any, found bool) string {
	text := strings.ToLower(strings.TrimSpace(stringValue(value)))
	switch {
	case strings.Contains(text, "high"):
		return "high"
	case strings.Contains(text, "medium"), strings.Contains(text, "med"):
		return "medium"
	case strings.Contains(text, "low"):
		return "low"
	}
	if found {
		return "medium"
	}
	return "low"
}

// stringValue reads a JSON scalar as text.
func stringValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	}
	return ""
}
