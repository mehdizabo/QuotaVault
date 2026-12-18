package wailsapp

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"sync"

	"github.com/mehdizabo/QuotaVault/internal/diagnostics"
	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/wallet"
	"github.com/mehdizabo/QuotaVault/internal/webview"
)

// WalletWeb reads the wallet services that only their website shows, with a
// browser session of their own inside the app.
type WalletWeb interface {
	SignIn(ctx context.Context, support wallet.WebSupport) error
	Read(ctx context.Context, support wallet.WebSupport) (wallet.Page, error)
	Forget(support wallet.WebSupport) error
}

type walletBrowser interface {
	SignIn(ctx context.Context, startURL string, ready func(string) bool) error
	FetchRequests(ctx context.Context, opts webview.FetchOptions, next func(index int, previous string) (webview.FetchRequest, bool)) ([]webview.FetchResult, error)
	Close() error
}

type walletWebSessions struct {
	dataDir    string
	newSession func(dir string) walletBrowser
	clear      func(dir string) error
	// reading keeps two entries of one service from opening the same browser
	// profile at once.
	reading sync.Mutex
}

func newWalletWebSessions(dataDir string) *walletWebSessions {
	return &walletWebSessions{
		dataDir:    dataDir,
		newSession: func(dir string) walletBrowser { return webview.NewSession(dir) },
		clear:      webview.ClearProfile,
	}
}

// newWalletWeb is the app's reader, or nil where the embedded browser is not
// available.
func newWalletWeb() WalletWeb {
	dataDir, err := diagnostics.LocalDataDirectory()
	if err != nil || !webview.DetectRuntime().Present {
		return nil
	}
	return newWalletWebSessions(dataDir)
}

// profile is the browser folder of one service. It appears with the first
// sign-in.
func (w *walletWebSessions) profile(support wallet.WebSupport) string {
	return webviewProfileDir(w.dataDir, model.ProviderID("wallet-"+support.ID))
}

// SignIn opens the visible window and waits for the user to finish. The profile
// folder is made however the window ends: someone who signs in and closes it by
// hand has a session too, and without one the service simply answers 401.
func (w *walletWebSessions) SignIn(ctx context.Context, support wallet.WebSupport) error {
	dir := w.profile(support)
	session := w.newSession(dir)
	defer session.Close()
	err := session.SignIn(ctx, support.SignInURL, support.SignedIn)
	if mkdirErr := os.MkdirAll(dir, 0o700); err == nil {
		err = mkdirErr
	}
	return err
}

// Read asks the service for the balance page. Without a sign-in no window is
// opened at all.
func (w *walletWebSessions) Read(ctx context.Context, support wallet.WebSupport) (wallet.Page, error) {
	dir := w.profile(support)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return wallet.Page{}, wallet.ErrSignInRequired
	}
	w.reading.Lock()
	defer w.reading.Unlock()
	session := w.newSession(dir)
	defer session.Close()
	results, err := session.FetchRequests(ctx, webview.FetchOptions{}, func(index int, _ string) (webview.FetchRequest, bool) {
		return webview.FetchRequest{URL: support.BalanceURL}, index == 0
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return wallet.Page{}, context.DeadlineExceeded
		}
		slog.Warn("wallet.web read failed", "service", support.ID, "error", err)
		return wallet.Page{}, wallet.ErrUnreachable
	}
	if len(results) == 0 {
		return wallet.Page{}, wallet.ErrUnreachable
	}
	result := results[0]
	return wallet.Page{Status: result.Status, Body: []byte(result.Body), Challenged: result.CF == "challenge"}, nil
}

// Forget erases the saved session of a service no entry uses any more.
func (w *walletWebSessions) Forget(support wallet.WebSupport) error {
	return w.clear(w.profile(support))
}

// forgetUnusedWalletSessions signs out of the web services that had an entry
// before a change and have none after it.
func (s *Service) forgetUnusedWalletSessions(before, after []wallet.Entry) {
	if s.walletWeb == nil {
		return
	}
	done := make(map[string]bool)
	for _, entry := range after {
		if support, ok := wallet.WebSupportFor(entry.Endpoint); ok {
			done[support.ID] = true
		}
	}
	for _, entry := range before {
		support, ok := wallet.WebSupportFor(entry.Endpoint)
		if !ok || done[support.ID] {
			continue
		}
		done[support.ID] = true
		if err := s.walletWeb.Forget(support); err != nil {
			slog.Warn("wallet.web forget failed", "service", support.ID, "error", err)
		}
	}
}

// SignInWallet opens the sign-in window of a saved service whose balance only
// its website shows, then reads the wallet again.
func (s *Service) SignInWallet(id string) error {
	var support wallet.WebSupport
	found, supported := false, false
	for _, entry := range s.configValue().Validated().WalletEntries {
		if entry.ID == id {
			found = true
			support, supported = wallet.WebSupportFor(entry.Endpoint)
			break
		}
	}
	if !found {
		return wallet.ErrNotFound
	}
	if !supported {
		return ErrSignInUnsupported
	}
	if s.demo {
		return nil
	}
	if s.walletWeb == nil {
		return ErrSignInUnsupported
	}
	s.signInMu.Lock()
	if s.signingIn {
		s.signInMu.Unlock()
		return ErrSignInInProgress
	}
	ctx, cancel := context.WithTimeout(context.Background(), signInTimeout)
	s.signInCancel = cancel
	s.signingIn = true
	s.signInMu.Unlock()

	go func() {
		err := s.walletWeb.SignIn(ctx, support)
		slog.Info("web.signin", "provider", "wallet-"+support.ID, "ok", err == nil, "canceled", errors.Is(ctx.Err(), context.Canceled))
		cancel()
		s.signInMu.Lock()
		s.signingIn = false
		s.signInCancel = nil
		s.signInMu.Unlock()
		s.refreshWalletLane()
	}()
	return nil
}
