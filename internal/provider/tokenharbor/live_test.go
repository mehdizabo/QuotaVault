package tokenharbor

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestLiveTokenHarborAllowance talks to the real endpoint with the key this
// machine already stores. It is opt-in because it needs network access and a
// usable key, and because a live call is the only way to catch what fixtures
// cannot model: the endpoint changing shape under a fixed parser.
//
//	QUOTAVAULT_LIVE_TOKENHARBOR=1 go test ./internal/provider/tokenharbor -run TestLiveTokenHarborAllowance -v
//
// It prints the plan and the windows but never the key.
func TestLiveTokenHarborAllowance(t *testing.T) {
	if os.Getenv("QUOTAVAULT_LIVE_TOKENHARBOR") != "1" {
		t.Skip("set QUOTAVAULT_LIVE_TOKENHARBOR=1 to run the live Token Harbor check")
	}
	provider := New(nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	credential, err := provider.credential()
	if err != nil {
		t.Fatalf("credential resolution failed: %v", err)
	}
	t.Logf("credential source=%s key-length=%d", credential.source, len(credential.key))

	snapshot, err := provider.Refresh(ctx)
	if err != nil {
		t.Fatalf("live refresh failed: %v", err)
	}
	if len(snapshot.Limits) == 0 {
		t.Fatalf("live response produced no allowance windows: %+v", snapshot)
	}
	t.Logf("plan=%s fetched=%s", snapshot.Plan, snapshot.FetchedAt.Format(time.RFC3339))
	for _, limit := range snapshot.Limits {
		t.Logf("id=%s window=%dm used=%.0f%% unknown=%t reset=%s",
			limit.ID, limit.WindowMinutes, limit.UsedPercent, limit.UsageUnknown,
			limit.ResetsAt.Local().Format("2006-01-02 15:04:05"))
		if !limit.ResetsAt.IsZero() && !limit.ResetsAt.After(time.Now()) {
			t.Errorf("reset time is in the past for %s: %s", limit.ID, limit.ResetsAt)
		}
	}
}
