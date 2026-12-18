package aiassistant

import (
	"strings"
	"testing"
)

func TestSanitizeForBalanceRedactsSecrets(t *testing.T) {
	jwt := "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U"
	cases := []struct {
		name   string
		secret string
		input  string
	}{
		{"openrouter key", "sk-or-v1-0123456789abcdef", "API key: sk-or-v1-0123456789abcdef"},
		{"anthropic key", "sk-ant-api03-abcdefghijkl", "key=sk-ant-api03-abcdefghijkl"},
		{"openai key", "sk-proj-abcdefghijklmnop", "sk-proj-abcdefghijklmnop"},
		{"sideren key", "sdn_live_0123456789abcdef", "Sideren: sdn_live_0123456789abcdef"},
		{"groq key", "gsk_0123456789abcdefgh", "GROQ_API_KEY=gsk_0123456789abcdefgh"},
		{"google key", "AIzaSyD-0123456789abcdef", "key AIzaSyD-0123456789abcdef"},
		{"huggingface key", "hf_0123456789abcdef", "hf_0123456789abcdef"},
		{"github key", "ghp_0123456789abcdef", "ghp_0123456789abcdef"},
		{"slack key", "xoxb-1234567890-abcdefgh", "xoxb-1234567890-abcdefgh"},
		{"jwt", jwt, "session token: " + jwt},
		{"authorization header", "Bearer abcdef0123456789", "Authorization: Bearer abcdef0123456789"},
		{"json api key", "sk-live-abcdefghijklmnop", `{"api_key": "sk-live-abcdefghijklmnop", "balance": 5.00}`},
		{"kv secret", "hunter2hunter2", "secret=hunter2hunter2\nBalance: 1.00"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result := SanitizeForBalance("Available balance $5.00\n" + tc.input)
			if strings.Contains(result.Cleaned, tc.secret) {
				t.Fatalf("secret survived sanitizing: %q", result.Cleaned)
			}
			if result.RemovedCounts["keys"] == 0 {
				t.Fatalf("keys count = 0, cleaned = %q", result.Cleaned)
			}
		})
	}
}

func TestSanitizeForBalanceRedactsEmails(t *testing.T) {
	result := SanitizeForBalance("Contact mehdi.zabo+test@example.co.uk - balance $3.00")
	if strings.Contains(result.Cleaned, "@") || strings.Contains(result.Cleaned, "mehdi") {
		t.Fatalf("email survived: %q", result.Cleaned)
	}
	if !strings.Contains(result.Cleaned, "[email]") {
		t.Fatalf("placeholder missing: %q", result.Cleaned)
	}
	if !strings.Contains(result.Cleaned, "$3.00") {
		t.Fatalf("balance lost: %q", result.Cleaned)
	}
	if result.RemovedCounts["emails"] != 1 {
		t.Fatalf("emails = %d, want 1", result.RemovedCounts["emails"])
	}
}

func TestSanitizeForBalanceRedactsPersonalData(t *testing.T) {
	input := strings.Join([]string{
		"Customer ID: 884422",
		"Name: Mehdi Zabo",
		"Address: 12 Via Roma, Milano",
		"Card: 4111 1111 1111 1111",
		"Phone: +39 333 1234567",
		"Server: 192.168.1.10",
		`{"user_id": "usr_123", "balance": 42.50, "currency": "USD"}`,
	}, "\n")
	result := SanitizeForBalance(input)
	for _, leaked := range []string{"Mehdi", "Via Roma", "4111", "192.168", "333 1234567", "884422", "usr_123"} {
		if strings.Contains(result.Cleaned, leaked) {
			t.Fatalf("%q survived: %q", leaked, result.Cleaned)
		}
	}
	if !strings.Contains(result.Cleaned, "42.50") {
		t.Fatalf("balance lost: %q", result.Cleaned)
	}
	if result.RemovedCounts["personal"] < 5 {
		t.Fatalf("personal = %d, want at least 5", result.RemovedCounts["personal"])
	}
}

func TestSanitizeForBalanceHTMLDashboard(t *testing.T) {
	input := `<html><head><style>.row{color:red}</style><script>const apiKey = "sk-live-0123456789abcdef";</script></head>
<body><h1>Billing</h1><div class="row">Available Balance&nbsp;<br/>$12.40 USD</div>
<p>Account holder: Mehdi Zabo</p><p>Email: mehdi@example.com</p>
<table><tr><td>Credits remaining</td><td>1,250</td></tr></table></body></html>`
	result := SanitizeForBalance(input)
	for _, leaked := range []string{"sk-live", "Mehdi", "mehdi@example.com", "color:red", "<div", "&nbsp;"} {
		if strings.Contains(result.Cleaned, leaked) {
			t.Fatalf("%q survived: %q", leaked, result.Cleaned)
		}
	}
	for _, want := range []string{"$12.40 USD", "Credits remaining", "1,250"} {
		if !strings.Contains(result.Cleaned, want) {
			t.Fatalf("%q missing from %q", want, result.Cleaned)
		}
	}
}

func TestSanitizeForBalanceKeepsLabelThenValue(t *testing.T) {
	result := SanitizeForBalance("Available Balance\n$12.40\n\nSomething unrelated\nmore text")
	want := "Available Balance\n$12.40"
	if result.Cleaned != want {
		t.Fatalf("cleaned = %q, want %q", result.Cleaned, want)
	}
}

func TestSanitizeForBalanceKeepsBareNumberAfterLabel(t *testing.T) {
	result := SanitizeForBalance("Remaining credits\n1250\nunrelated")
	if result.Cleaned != "Remaining credits\n1250" {
		t.Fatalf("cleaned = %q", result.Cleaned)
	}
}

func TestSanitizeForBalanceJSON(t *testing.T) {
	input := `{"user":{"name":"Alex Demo","email":"alex@example.com","customer_id":"cus_123"},"balance":12.34,"currency":"USD","api_key":"AIzaSyD-0123456789abcdef"}`
	result := SanitizeForBalance(input)
	for _, leaked := range []string{"AIzaSy", "Alex", "alex@example.com", "cus_123"} {
		if strings.Contains(result.Cleaned, leaked) {
			t.Fatalf("%q survived: %q", leaked, result.Cleaned)
		}
	}
	if !strings.Contains(result.Cleaned, "12.34") {
		t.Fatalf("balance lost: %q", result.Cleaned)
	}
}

func TestSanitizeForBalanceTruncates(t *testing.T) {
	input := strings.Repeat("Available balance: $1.00\n", 500)
	result := SanitizeForBalance(input)
	if !result.Truncated {
		t.Fatal("Truncated = false")
	}
	if got := len([]rune(result.Cleaned)); got > MaxSanitizedRunes {
		t.Fatalf("cleaned is %d runes, want <= %d", got, MaxSanitizedRunes)
	}
}

func TestSanitizeForBalanceEmptyAndCounters(t *testing.T) {
	if result := SanitizeForBalance("   \n\t "); result.Cleaned != "" || result.LineCount != 0 || result.CharCount != 0 {
		t.Fatalf("blank input = %+v", result)
	}
	if result := SanitizeForBalance("hello world, nothing about money"); result.Cleaned != "" {
		t.Fatalf("noise survived: %q", result.Cleaned)
	}
	input := "line one\nline two\nline three"
	result := SanitizeForBalance(input)
	if result.LineCount != 3 {
		t.Fatalf("LineCount = %d, want 3", result.LineCount)
	}
	if result.CharCount != len([]rune(input)) {
		t.Fatalf("CharCount = %d, want %d", result.CharCount, len([]rune(input)))
	}
	for _, key := range []string{"keys", "emails", "personal"} {
		if _, ok := result.RemovedCounts[key]; !ok {
			t.Fatalf("RemovedCounts[%q] missing: %+v", key, result.RemovedCounts)
		}
	}
}

func TestSanitizeForBalanceNeverReturnsRawSecrets(t *testing.T) {
	input := "Authorization: Bearer sk-or-v1-0123456789abcdef\n" +
		"cookie: session=abcdef0123456789\n" +
		"email: someone@example.com\n" +
		"Balance: $9.99"
	result := SanitizeForBalance(input)
	for _, leaked := range []string{"sk-or-v1", "abcdef0123456789", "someone@example.com", "Bearer sk"} {
		if strings.Contains(result.Cleaned, leaked) {
			t.Fatalf("%q survived: %q", leaked, result.Cleaned)
		}
	}
	if !strings.Contains(result.Cleaned, "$9.99") {
		t.Fatalf("balance lost: %q", result.Cleaned)
	}
}
