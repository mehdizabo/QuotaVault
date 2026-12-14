//go:build windows || darwin

package claude

import (
	"context"
	"testing"

	"github.com/mehdizabo/QuotaVault/internal/model"
	shared "github.com/mehdizabo/QuotaVault/internal/provider"
)

// The embedded webview session used by the web auth path runs on Windows and macOS.
func TestWebAuthEmptyUsageKeepsTheLaneConnected(t *testing.T) {
	session := &stubWebSession{
		replies:  []string{`[{"uuid":"org-test","capabilities":["chat"]}]`, `{}`},
		statuses: []int{200, 200},
	}
	fetcher := &WebAuthFetcher{userDataDir: t.TempDir(), newSession: func(string) webSession { return session }}
	provider := newProvider(&fakeClient{versionErr: shared.ErrNotInstalled}, nil, "2.0.0")
	provider.SetWebAuth(fetcher)
	lane := provider.AdditionalProviders()[model.ProviderClaudeAuth]
	snapshot, err := lane.Refresh(context.Background())
	if err != nil || len(snapshot.Limits) != 0 {
		t.Fatalf("empty usage = %+v, error = %v", snapshot.Limits, err)
	}
	state := lane.Inspect(context.Background())
	if state.Status != model.StatusConnected || state.Error != model.ErrNone {
		t.Fatalf("empty usage lane state = %+v", state)
	}
}
