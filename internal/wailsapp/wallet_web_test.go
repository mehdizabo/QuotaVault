package wailsapp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/settings"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
	"github.com/mehdizabo/QuotaVault/internal/webview"
)

const codeByAIEndpoint = "https://www.codebyai.net/api/agent/v1"

type fakeWalletWeb struct {
	mu        sync.Mutex
	page      wallet.Page
	signedIn  []string
	forgotten []string
}

func (f *fakeWalletWeb) SignIn(_ context.Context, support wallet.WebSupport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signedIn = append(f.signedIn, support.ID)
	return nil
}

func (f *fakeWalletWeb) Read(context.Context, wallet.WebSupport) (wallet.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.page, nil
}

func (f *fakeWalletWeb) Forget(support wallet.WebSupport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgotten = append(f.forgotten, support.ID)
	return nil
}

func (f *fakeWalletWeb) seen() (signedIn, forgotten []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.signedIn), slices.Clone(f.forgotten)
}

func newWalletWebService(t *testing.T, web WalletWeb) *Service {
	t.Helper()
	store := wallet.NewMemoryStore()
	return NewService(ServiceOptions{
		Catalog:        testCatalog(t),
		SystemLanguage: i18n.English,
		Config:         settings.Default(),
		SettingsPath:   filepath.Join(t.TempDir(), "settings.json"),
		WalletStore:    store,
		WalletBalances: wallet.NewSource(store),
		WalletWeb:      web,
	})
}

func saveEntry(t *testing.T, service *Service, label, endpoint string) {
	t.Helper()
	if _, err := service.SaveWalletEntry(label, endpoint, "sk-test-secret"); err != nil {
		t.Fatalf("save %s: %v", label, err)
	}
}

func TestCheckWalletEntryReadsAWebServiceAndFlagsTheSignIn(t *testing.T) {
	web := &fakeWalletWeb{page: wallet.Page{Status: 401}}
	service := newWalletWebService(t, web)
	saveEntry(t, service, "CodeByAI", codeByAIEndpoint)

	if _, err := service.CheckWalletEntry("codebyai"); !errors.Is(err, wallet.ErrSignInRequired) {
		t.Fatalf("err = %v", err)
	}
	if balance := service.GetSnapshot().WalletBalances["codebyai"]; !balance.SignIn {
		t.Fatalf("balance = %+v", balance)
	}

	web.mu.Lock()
	web.page = wallet.Page{Status: 200, Body: []byte(`{"balance":5}`)}
	web.mu.Unlock()
	text, err := service.CheckWalletEntry("codebyai")
	if err != nil || text != "$5.00" {
		t.Fatalf("check = %q, %v", text, err)
	}
	if balance := service.GetSnapshot().WalletBalances["codebyai"]; balance.SignIn {
		t.Fatalf("balance = %+v", balance)
	}
}

func TestSignInWalletOpensAWindowOnlyForWebServices(t *testing.T) {
	web := &fakeWalletWeb{}
	service := newWalletWebService(t, web)
	saveEntry(t, service, "CodeByAI", codeByAIEndpoint)
	saveEntry(t, service, "DeepSeek", "https://api.deepseek.com")

	if err := service.SignInWallet("deepseek"); !errors.Is(err, ErrSignInUnsupported) {
		t.Fatalf("deepseek err = %v", err)
	}
	if err := service.SignInWallet("nope"); !errors.Is(err, wallet.ErrNotFound) {
		t.Fatalf("unknown err = %v", err)
	}
	if err := service.SignInWallet("codebyai"); err != nil {
		t.Fatalf("sign in: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		if signedIn, _ := web.seen(); slices.Equal(signedIn, []string{"codebyai"}) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("the sign-in window was not opened")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRemovingTheLastWebEntryForgetsItsSession(t *testing.T) {
	web := &fakeWalletWeb{}
	service := newWalletWebService(t, web)
	saveEntry(t, service, "A", codeByAIEndpoint)
	saveEntry(t, service, "B", codeByAIEndpoint)

	if _, err := service.DeleteWalletEntry("a"); err != nil {
		t.Fatalf("delete a: %v", err)
	}
	if _, forgotten := web.seen(); len(forgotten) != 0 {
		t.Fatalf("forgot %v while an entry still uses it", forgotten)
	}
	if _, err := service.DeleteWalletEntry("b"); err != nil {
		t.Fatalf("delete b: %v", err)
	}
	if _, forgotten := web.seen(); !slices.Equal(forgotten, []string{"codebyai"}) {
		t.Fatalf("forgot %v", forgotten)
	}

	saveEntry(t, service, "C", codeByAIEndpoint)
	if _, err := service.UpdateWalletEntry("c", "C", "https://api.deepseek.com", ""); err != nil {
		t.Fatalf("update c: %v", err)
	}
	if _, forgotten := web.seen(); len(forgotten) != 2 {
		t.Fatalf("forgot %v after the endpoint changed", forgotten)
	}
}

type fakeBrowser struct {
	asked     []string
	result    webview.FetchResult
	signInErr error
}

func (b *fakeBrowser) SignIn(context.Context, string, func(string) bool) error { return b.signInErr }

func (b *fakeBrowser) FetchRequests(_ context.Context, _ webview.FetchOptions, next func(int, string) (webview.FetchRequest, bool)) ([]webview.FetchResult, error) {
	request, more := next(0, "")
	if !more {
		return nil, nil
	}
	b.asked = append(b.asked, request.URL)
	return []webview.FetchResult{b.result}, nil
}

func (b *fakeBrowser) Close() error { return nil }

func TestWalletWebReadsOnlyAfterASignIn(t *testing.T) {
	browser := &fakeBrowser{result: webview.FetchResult{Status: 403, Body: "x", CF: "challenge"}}
	sessions := newWalletWebSessions(t.TempDir())
	sessions.newSession = func(string) walletBrowser { return browser }
	support, _ := wallet.WebSupportFor(codeByAIEndpoint)

	if _, err := sessions.Read(context.Background(), support); !errors.Is(err, wallet.ErrSignInRequired) {
		t.Fatalf("err = %v", err)
	}
	if len(browser.asked) != 0 {
		t.Fatalf("opened a window before any sign-in: %v", browser.asked)
	}
	if err := os.MkdirAll(sessions.profile(support), 0o700); err != nil {
		t.Fatal(err)
	}
	page, err := sessions.Read(context.Background(), support)
	if err != nil || page.Status != 403 || string(page.Body) != "x" || !page.Challenged {
		t.Fatalf("page = %+v, %v", page, err)
	}
	if !slices.Equal(browser.asked, []string{support.BalanceURL}) {
		t.Fatalf("asked %v", browser.asked)
	}
}

// The window only closes by itself on the dashboard. A user who signs in and
// closes it elsewhere still has a session worth reading.
func TestWalletWebReadsAfterTheWindowIsClosedByHand(t *testing.T) {
	browser := &fakeBrowser{signInErr: webview.ErrSignInCancelled, result: webview.FetchResult{Status: 200, Body: `{"balance":1}`}}
	sessions := newWalletWebSessions(t.TempDir())
	sessions.newSession = func(string) walletBrowser { return browser }
	support, _ := wallet.WebSupportFor(codeByAIEndpoint)

	if err := sessions.SignIn(context.Background(), support); !errors.Is(err, webview.ErrSignInCancelled) {
		t.Fatalf("err = %v", err)
	}
	if page, err := sessions.Read(context.Background(), support); err != nil || page.Status != 200 {
		t.Fatalf("page = %+v, %v", page, err)
	}
}
