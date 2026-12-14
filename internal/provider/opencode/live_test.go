package opencode

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveOpenCodeUsage talks to the real endpoint with the credential the
// opencode CLI stores. It is opt-in because it needs a signed-in opencode and
// network access, and because a live call is the only way to catch what
// fixtures cannot model: the endpoint changing shape under a fixed parser.
//
//	QUOTAVAULT_LIVE_OPENCODE=1 go test ./internal/provider/opencode -run TestLiveOpenCodeUsage -v
//
// It prints the windows but never the token.
func TestLiveOpenCodeUsage(t *testing.T) {
	if os.Getenv("QUOTAVAULT_LIVE_OPENCODE") != "1" {
		t.Skip("set QUOTAVAULT_LIVE_OPENCODE=1 to run the live opencode usage check")
	}
	provider := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	credential, err := provider.credential()
	if err != nil {
		t.Fatalf("credential resolution failed: %v", err)
	}
	t.Logf("credential source=%s token-length=%d", credential.Source, len(credential.Token))

	snapshot, err := provider.Refresh(ctx)
	if err != nil {
		t.Fatalf("live refresh failed: %v", err)
	}
	if len(snapshot.Limits) != 3 {
		t.Fatalf("live response produced %d windows, want 3: %+v", len(snapshot.Limits), snapshot.Limits)
	}
	for _, limit := range snapshot.Limits {
		t.Logf("id=%s window=%dm used=%.0f%% reset=%s (in %s)",
			limit.ID, limit.WindowMinutes, limit.UsedPercent,
			limit.ResetsAt.Local().Format("2006-01-02 15:04:05"),
			time.Until(limit.ResetsAt).Round(time.Minute))
		if !limit.ResetsAt.After(time.Now()) {
			t.Errorf("reset time is in the past for %s: %s", limit.ID, limit.ResetsAt)
		}
	}
}
