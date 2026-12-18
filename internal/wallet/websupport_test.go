package wallet

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

const codeByAIEndpoint = "https://www.codebyai.net/api/agent/v1"

func TestWebSupportForMatchesOnlyTheServiceHost(t *testing.T) {
	for _, endpoint := range []string{codeByAIEndpoint, "https://codebyai.net/v1", "HTTPS://WWW.CodeByAI.net"} {
		support, ok := WebSupportFor(endpoint)
		if !ok || support.ID != "codebyai" {
			t.Errorf("WebSupportFor(%q) = %q, %v", endpoint, support.ID, ok)
		}
	}
	for _, endpoint := range []string{"https://codebyai.net.evil.invalid/v1", "https://evilcodebyai.net", "https://api.deeprelay.ai/v1", "not a url", ""} {
		if _, ok := WebSupportFor(endpoint); ok {
			t.Errorf("WebSupportFor(%q) matched", endpoint)
		}
	}
}

func TestCodeByAISignInEndsOnlyOnTheDashboard(t *testing.T) {
	support, _ := WebSupportFor(codeByAIEndpoint)
	for _, raw := range []string{
		"https://www.codebyai.net/dashboard",
		"https://www.codebyai.net/dashboard/profile?topup=true",
		"https://www.codebyai.net/zh/dashboard",
		"https://codebyai.net/dashboard/",
	} {
		if !support.SignedIn(raw) {
			t.Errorf("SignedIn(%q) = false", raw)
		}
	}
	for _, raw := range []string{
		support.SignInURL,
		"https://www.codebyai.net/",
		"https://www.codebyai.net/docs",
		"https://www.codebyai.net/dashboard-tour",
		"http://www.codebyai.net/dashboard",
		"https://accounts.google.com/dashboard",
	} {
		if support.SignedIn(raw) {
			t.Errorf("SignedIn(%q) = true", raw)
		}
	}
}

func TestCodeByAIReadsTheProfileBalance(t *testing.T) {
	support, _ := WebSupportFor(codeByAIEndpoint)
	cases := []struct {
		name string
		page Page
		text string
		err  error
	}{
		{"number", Page{Status: 200, Body: []byte(`{"balance":12.5,"name":"x"}`)}, "$12.50", nil},
		{"string", Page{Status: 200, Body: []byte(`{"balance":"3"}`)}, "$3.00", nil},
		{"no field", Page{Status: 200, Body: []byte(`{"status":"ok"}`)}, "", ErrNoBalance},
		{"empty", Page{Status: 200, Body: []byte(`{"balance":""}`)}, "", ErrNoBalance},
		{"not json", Page{Status: 200, Body: []byte(`<html>`)}, "", ErrNoBalance},
		{"not a number", Page{Status: 200, Body: []byte(`{"balance":"NaN"}`)}, "", ErrNoBalance},
		{"signed out", Page{Status: 401, Body: []byte(`{"error":"Unauthorized"}`)}, "", ErrSignInRequired},
		{"forbidden", Page{Status: 403}, "", ErrSignInRequired},
		{"challenge", Page{Status: 403, Challenged: true}, "", ErrUnreachable},
		{"server error", Page{Status: 500}, "", ErrUnreachable},
	}
	for _, c := range cases {
		balance, err := support.Read(c.page)
		if !errors.Is(err, c.err) || balance.Text != c.text {
			t.Errorf("%s: Read = %q, %v; want %q, %v", c.name, balance.Text, err, c.text, c.err)
		}
		if err == nil && balance.Source != "codebyai-web" {
			t.Errorf("%s: source = %q", c.name, balance.Source)
		}
	}
}

func TestProberReadsAWebServiceWithoutUsingTheKey(t *testing.T) {
	var asked string
	prober := Prober{Web: func(_ context.Context, support WebSupport) (Page, error) {
		asked = support.BalanceURL
		return Page{Status: 200, Body: []byte(`{"balance":7}`)}, nil
	}}
	balance, err := prober.Probe(context.Background(), codeByAIEndpoint, "sk-never-sent")
	if err != nil || balance.Text != "$7.00" {
		t.Fatalf("Probe = %q, %v", balance.Text, err)
	}
	if asked != "https://www.codebyai.net/api/user/profile" {
		t.Fatalf("read %q", asked)
	}
}

func TestProberAsksToSignInWithoutABrowser(t *testing.T) {
	_, err := Prober{}.Probe(context.Background(), codeByAIEndpoint, "sk-test")
	if !errors.Is(err, ErrSignInRequired) {
		t.Fatalf("err = %v", err)
	}
	if reason := DescribeBalanceError(err); reason != "sign in required" {
		t.Fatalf("reason = %q", reason)
	}
}

func TestProberPassesOnAReaderFailure(t *testing.T) {
	prober := Prober{Web: func(context.Context, WebSupport) (Page, error) {
		return Page{}, context.DeadlineExceeded
	}}
	if _, err := prober.Probe(context.Background(), codeByAIEndpoint, "sk-test"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
}

func TestProberKeepsTheAPIPathForOtherServices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/balance" {
			_, _ = w.Write([]byte(`{"balance":4}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()
	prober := Prober{Web: func(context.Context, WebSupport) (Page, error) {
		t.Fatal("browser used for a service with an API")
		return Page{}, nil
	}}
	balance, err := prober.Probe(context.Background(), server.URL, "sk-test")
	if err != nil || balance.Text != "$4.00" {
		t.Fatalf("Probe = %q, %v", balance.Text, err)
	}
}
