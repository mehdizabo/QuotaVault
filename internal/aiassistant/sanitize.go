// Package aiassistant is QuotaVault's local AI assistant: the user's own
// free-tier key, a key saved in the Vault, or a local CLI/Ollama model. There
// is no QuotaVault server behind it, and every snippet is sanitized before it
// leaves the process.
package aiassistant

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/mehdizabo/QuotaVault/internal/security"
)

const (
	// MaxSanitizedRunes bounds SanitizeResult.Cleaned so one huge paste cannot
	// blow up the prompt sent to a small local model.
	MaxSanitizedRunes = 3000
	// maxJSONSnippetBytes is the size under which a redacted JSON paste keeps
	// its structure-aware filtering instead of the line heuristic.
	maxJSONSnippetBytes = 2000
)

// SanitizeResult is the redacted, filtered snippet plus the counters the UI
// shows next to it. RemovedCounts always carries the keys "keys", "emails" and
// "personal" (possibly zero). LineCount and CharCount describe the raw input.
type SanitizeResult struct {
	Cleaned       string         `json:"cleaned"`
	RemovedCounts map[string]int `json:"removedCounts"`
	LineCount     int            `json:"lineCount"`
	CharCount     int            `json:"charCount"`
	Truncated     bool           `json:"truncated"`
}

// SanitizeForBalance turns a pasted provider page or API response into the
// smallest useful prompt fragment: HTML is stripped, secrets, emails and
// personal identifiers are removed locally, everything that is not about
// money/quotas is dropped, and the result is capped at MaxSanitizedRunes.
// Raw keys and emails never survive it.
func SanitizeForBalance(raw string) SanitizeResult {
	result := SanitizeResult{RemovedCounts: map[string]int{"keys": 0, "emails": 0, "personal": 0}}
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if strings.TrimSpace(normalized) == "" {
		return result
	}
	result.LineCount = strings.Count(normalized, "\n") + 1
	result.CharCount = len([]rune(normalized))

	text, counts := redact(stripHTML(normalized))
	result.RemovedCounts = counts

	cleaned := strings.TrimSpace(filterBalanceLines(text))
	runes := []rune(cleaned)
	if len(runes) > MaxSanitizedRunes {
		cleaned = strings.TrimSpace(string(runes[:MaxSanitizedRunes]))
		result.Truncated = true
	}
	result.Cleaned = cleaned
	return result
}

// maskText redacts secrets from a short string that is about to be shown in an
// error message. It never returns a raw key or email.
func maskText(text string) string {
	masked, _ := redact(text)
	return masked
}

// --- HTML -----------------------------------------------------------------

var (
	htmlScriptStyle = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script\s*>|<style\b[^>]*>.*?</style\s*>`)
	htmlComment     = regexp.MustCompile(`(?s)<!--.*?-->`)
	htmlBlockTag    = regexp.MustCompile(`(?i)</?(?:br|p|div|li|ul|ol|tr|td|th|table|thead|tbody|h[1-6]|section|article|header|footer|main|nav|dl|dt|dd|pre|blockquote|form)\b[^>]*>`)
	htmlTag         = regexp.MustCompile(`</?[A-Za-z][^<>]*>|<!DOCTYPE[^>]*>`)
	htmlEntity      = strings.NewReplacer(
		"&nbsp;", " ",
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", `"`,
		"&#39;", "'",
		"&#x27;", "'",
		"&apos;", "'",
	)
)

// stripHTML removes script/style bodies, comments and tags, keeping block
// boundaries as newlines and unescaping the basic entities a dashboard paste
// carries.
func stripHTML(raw string) string {
	text := htmlScriptStyle.ReplaceAllString(raw, "\n")
	text = htmlComment.ReplaceAllString(text, "")
	text = htmlBlockTag.ReplaceAllString(text, "\n")
	text = htmlTag.ReplaceAllString(text, "")
	return htmlEntity.Replace(text)
}

// --- redaction ------------------------------------------------------------

var (
	skAntPattern  = regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_\-]{8,}`)
	skOrPattern   = regexp.MustCompile(`\bsk-or-[A-Za-z0-9_\-]{6,}`)
	skPattern     = regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{8,}`)
	sdnPattern    = regexp.MustCompile(`\bsdn_[A-Za-z0-9_\-]{8,}`)
	gskPattern    = regexp.MustCompile(`\bgsk_[A-Za-z0-9_\-]{8,}`)
	aizaPattern   = regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{10,}`)
	hfPattern     = regexp.MustCompile(`\bhf_[A-Za-z0-9]{8,}`)
	ghpPattern    = regexp.MustCompile(`\bghp_[A-Za-z0-9]{8,}`)
	xoxPattern    = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9\-]{6,}`)
	jwtPattern    = regexp.MustCompile(`\beyJ[A-Za-z0-9_\-]{4,}\.[A-Za-z0-9_\-]{4,}\.[A-Za-z0-9_\-]{2,}`)
	bearerPattern = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=\-]{8,}`)
	// authorizationPattern keeps the header name so the redacted line still
	// reads like the original document.
	authorizationPattern = regexp.MustCompile(`(?i)\b(authorization\s*[:=]\s*)[^\s,;"'}]+`)
	cookiePattern        = regexp.MustCompile(`(?i)\b((?:set-)?cookie\s*[:=]\s*)[^\n]+`)
	kvSecretPattern      = regexp.MustCompile(`(?i)\b(api[_-]?key|api[_-]?secret|secret[_-]?key|client[_-]?secret|access[_-]?token|refresh[_-]?token|password|passwd|token|secret)(["']?\s*[:=]\s*["']?)[A-Za-z0-9._\-+/=]{6,}["']?`)

	emailPattern = regexp.MustCompile(`(?i)\b[a-z0-9.!#$%&'*+/=?^_{|}~-]+@[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+\b`)

	personalJSONField = regexp.MustCompile(`(?i)("(?:full[_-]?name|first[_-]?name|last[_-]?name|display[_-]?name|name|user(?:name)?|owner|account[_-]?holder|billing[_-]?name|address|phone|customer[_-]?id|org[_-]?id|organization|user[_-]?id)"\s*:\s*)("[^"]*"|-?\d+(?:\.\d+)?)`)
	personalLineField = regexp.MustCompile(`(?im)^[ \t]*(full[ _-]?name|first[ _-]?name|last[ _-]?name|name|user(?:name)?|owner|account[ _-]?holder|billing[ _-]?name|address|phone|customer[ _-]?id|org[ _-]?id|organization|user[ _-]?id)[ \t]*[:=][ \t]*(.+?)[ \t]*$`)

	ipv4Pattern  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	cardPattern  = regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`)
	phonePattern = regexp.MustCompile(`\+?\d[\d ().-]{8,}\d`)
	dateLike     = regexp.MustCompile(`^(?:\d{4}-\d{1,2}-\d{1,2}|\d{1,2}/\d{1,2}/\d{4})`)
	moneyTail    = regexp.MustCompile(`[.,]\d{2}$`)
)

// secretRules run in order: the specific key shapes first, the generic
// header/field shapes last.
var secretRules = []struct {
	pattern     *regexp.Regexp
	replacement string
}{
	{skAntPattern, "[REDACTED_KEY]"},
	{skOrPattern, "[REDACTED_KEY]"},
	{skPattern, "[REDACTED_KEY]"},
	{sdnPattern, "[REDACTED_KEY]"},
	{gskPattern, "[REDACTED_KEY]"},
	{aizaPattern, "[REDACTED_KEY]"},
	{hfPattern, "[REDACTED_KEY]"},
	{ghpPattern, "[REDACTED_KEY]"},
	{xoxPattern, "[REDACTED_KEY]"},
	{jwtPattern, "[REDACTED_KEY]"},
	{bearerPattern, "Bearer [REDACTED]"},
	{authorizationPattern, "${1}[REDACTED]"},
	{cookiePattern, "${1}[REDACTED]"},
	{kvSecretPattern, "${1}${2}[REDACTED]"},
}

// redact removes secrets, emails and personal identifiers. It is the single
// place that decides what may not leave the process.
func redact(text string) (string, map[string]int) {
	counts := map[string]int{"keys": 0, "emails": 0, "personal": 0}
	for _, rule := range secretRules {
		var removed int
		text, removed = replaceCounting(rule.pattern, text, rule.replacement)
		counts["keys"] += removed
	}

	// The shared security masker catches spellings the local rules do not.
	masked := security.MaskSecrets(text)
	if masked != text {
		if added := strings.Count(masked, "[REDACTED]") - strings.Count(text, "[REDACTED]"); added > 0 {
			counts["keys"] += added
		}
		counts["emails"] += strings.Count(masked, "[REDACTED_EMAIL]")
		text = strings.ReplaceAll(masked, "[REDACTED_EMAIL]", "[email]")
	}

	var removed int
	text, removed = replaceCounting(emailPattern, text, "[email]")
	counts["emails"] += removed

	text, removed = replaceCounting(personalJSONField, text, `${1}"[personal]"`)
	counts["personal"] += removed
	text, removed = replaceCounting(personalLineField, text, "${1}: [personal]")
	counts["personal"] += removed

	text, removed = redactIPv4(text)
	counts["personal"] += removed
	text, removed = replaceCounting(cardPattern, text, "[personal]")
	counts["personal"] += removed
	text, removed = redactPhones(text)
	counts["personal"] += removed
	return text, counts
}

// replaceCounting is ReplaceAllString plus the number of matches replaced.
func replaceCounting(pattern *regexp.Regexp, text, replacement string) (string, int) {
	count := len(pattern.FindAllStringIndex(text, -1))
	if count == 0 {
		return text, 0
	}
	return pattern.ReplaceAllString(text, replacement), count
}

// redactIPv4 only replaces dotted quads whose octets are real IPv4 octets, so
// a version string like 1.2.3.4.5 is left alone.
func redactIPv4(text string) (string, int) {
	count := 0
	output := ipv4Pattern.ReplaceAllStringFunc(text, func(match string) string {
		for _, part := range strings.Split(match, ".") {
			octet, err := strconv.Atoi(part)
			if err != nil || octet > 255 {
				return match
			}
		}
		count++
		return "[personal]"
	})
	return output, count
}

// redactPhones replaces phone-shaped runs while leaving dates, timestamps and
// money amounts alone.
func redactPhones(text string) (string, int) {
	count := 0
	output := phonePattern.ReplaceAllStringFunc(text, func(match string) string {
		digits := 0
		for _, r := range match {
			if unicode.IsDigit(r) {
				digits++
			}
		}
		if digits < 9 || digits > 15 || strings.Contains(match, ":") {
			return match
		}
		trimmed := strings.TrimSpace(match)
		if dateLike.MatchString(trimmed) {
			return match
		}
		if moneyTail.MatchString(trimmed) && !strings.HasPrefix(trimmed, "+") && !strings.ContainsAny(trimmed, "()") {
			return match
		}
		count++
		return "[personal]"
	})
	return output, count
}

// --- relevance filter -----------------------------------------------------

// balanceKeywords are the words that make a line worth reading for a balance,
// in English, Italian and the usual Spanish spellings.
var balanceKeywords = []string{
	"balance", "credit", "credits", "wallet", "saldo", "credito", "crediti",
	"remaining", "available", "total", "used", "usage", "spent", "limit",
	"quota", "grant", "plan", "billing", "amount", "funds", "topup", "top-up",
	"charge", "cost", "residuo", "disponibile", "rimanente", "prepaid", "bonus",
	"promotional", "purchased", "debt", "owed", "payg", "currency",
}

// currencyWords are ISO-ish codes a dashboard prints next to a figure.
var currencyWords = []string{
	"usd", "eur", "cny", "gbp", "jpy", "rmb", "krw", "chf", "cad", "aud",
	"inr", "hkd", "sgd", "brl", "mxn", "nzd", "zar", "sek", "nok", "dkk",
	"pln", "czk", "ils", "aed", "thb", "php", "myr", "idr", "vnd", "kr",
}

const currencySymbols = "$€£¥₩₹₽₺"

// moneyNumber matches a decimal amount or a thousands-grouped figure.
var moneyNumber = regexp.MustCompile(`\d+[.,]\d{1,2}\b|\d{1,3}(?:[.,]\d{3})+(?:[.,]\d{1,2})?`)

// filterBalanceLines keeps only the lines that can carry a balance. A keyword
// line without digits pulls in the next non-empty line, which is how dashboards
// copy out ("Available Balance" / "$12.40").
func filterBalanceLines(text string) string {
	lines := strings.Split(text, "\n")
	keep := make([]bool, len(lines))
	jsonDocument := jsonValidSnippet(text)

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if jsonDocument {
			keep[i] = hasDigit(trimmed) || hasCurrency(trimmed) || containsBalanceKeyword(trimmed)
			continue
		}
		keep[i] = containsBalanceKeyword(trimmed) || hasCurrency(trimmed) || moneyNumber.MatchString(trimmed)
	}

	for i := range lines {
		if !keep[i] || hasDigit(lines[i]) {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "" {
				continue
			}
			keep[j] = true
			break
		}
	}

	output := make([]string, 0, len(lines))
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if keep[i] && trimmed != "" {
			output = append(output, trimmed)
		}
	}
	return strings.Join(output, "\n")
}

func containsBalanceKeyword(line string) bool {
	lower := strings.ToLower(line)
	for _, keyword := range balanceKeywords {
		if containsWord(lower, keyword) {
			return true
		}
	}
	return false
}

func hasCurrency(line string) bool {
	if strings.ContainsAny(line, currencySymbols) {
		return true
	}
	lower := strings.ToLower(line)
	for _, code := range currencyWords {
		if containsWord(lower, code) {
			return true
		}
	}
	return false
}

func hasDigit(text string) bool {
	return strings.IndexFunc(text, func(r rune) bool { return unicode.IsDigit(r) }) >= 0
}

// containsWord finds needle in haystack only when it is not glued to another
// letter, so "plan" does not match "explain".
func containsWord(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	start := 0
	for {
		index := strings.Index(haystack[start:], needle)
		if index < 0 {
			return false
		}
		index += start
		beforeOK := index == 0 || !isLetter(rune(haystack[index-1]))
		after := index + len(needle)
		afterOK := after >= len(haystack) || !isLetter(rune(haystack[after]))
		if beforeOK && afterOK {
			return true
		}
		start = index + 1
	}
}

func isLetter(r rune) bool {
	return unicode.IsLetter(r)
}

// jsonValidSnippet reports whether the redacted text is still a JSON document
// small enough to filter line by line.
func jsonValidSnippet(text string) bool {
	return len(text) <= maxJSONSnippetBytes && json.Valid([]byte(text))
}
