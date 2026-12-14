package wallet

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeEndpoint(t *testing.T) {
	cases := map[string]string{
		"https://router.huggingface.co/v1/": "https://router.huggingface.co/v1",
		" api.deepseek.com ":                "https://api.deepseek.com",
		"http://localhost:8080":             "http://localhost:8080",
		"HTTPS://API.OpenRouter.AI/api/v1":  "https://api.openrouter.ai/api/v1",
		"":                                  "",
		"not a url at all":                  "",
		"ftp://example.com":                 "",
		"https://" + strings.Repeat("a", 300) + ".com": "",
	}
	for input, want := range cases {
		if got := NormalizeEndpoint(input); got != want {
			t.Errorf("NormalizeEndpoint(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestPrepare(t *testing.T) {
	entry, err := Prepare("  HF  router ", "router.huggingface.co/v1/", "  hf_abcdefghijklmnoprWCH ")
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if entry.ID != "hf-router" || entry.Label != "HF router" {
		t.Fatalf("entry = %+v", entry)
	}
	if entry.Endpoint != "https://router.huggingface.co/v1" {
		t.Fatalf("endpoint = %q", entry.Endpoint)
	}
	if entry.Preview != "hf••••rWCH" {
		t.Fatalf("preview = %q", entry.Preview)
	}

	for name, tc := range map[string]struct {
		label, endpoint, secret string
		want                    error
	}{
		"no label":    {"   ", "api.example.com", "key", ErrLabelRequired},
		"bad url":     {"x", "ftp://example.com", "key", ErrEndpointInvalid},
		"no secret":   {"x", "api.example.com", "   ", ErrSecretRequired},
		"long secret": {"x", "api.example.com", strings.Repeat("k", MaxSecretRunes+1), ErrSecretTooLong},
	} {
		if _, err := Prepare(tc.label, tc.endpoint, tc.secret); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
}

func TestPreviewShortSecret(t *testing.T) {
	if got := Preview("short"); got != "••••" {
		t.Fatalf("preview = %q", got)
	}
}

func TestNormalizeEntryList(t *testing.T) {
	entries := NormalizeEntryList([]Entry{
		{Label: "OpenRouter", Endpoint: "https://openrouter.ai/api/v1", Preview: "sk••••abcd"},
		{Label: "openrouter", Endpoint: "https://other.example", Preview: "dup"}, // duplicate id after slug
		{Label: "  ", Endpoint: "https://example.com"},
		{Label: "DeepSeek", Endpoint: "not a url"},
		{Label: "DeepSeek", Endpoint: "api.deepseek.com"},
	})
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].ID != "openrouter" || entries[0].Preview != "sk••••abcd" {
		t.Fatalf("first = %+v", entries[0])
	}
	if entries[1].ID != "deepseek" || entries[1].Endpoint != "https://api.deepseek.com" {
		t.Fatalf("second = %+v", entries[1])
	}
}

func TestMemoryStore(t *testing.T) {
	store := NewMemoryStore()
	if err := store.Save("id", "secret"); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got, err := store.Load("id"); err != nil || got != "secret" {
		t.Fatalf("load = %q, %v", got, err)
	}
	if err := store.Delete("id"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Load("id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("load after delete = %v", err)
	}
}
