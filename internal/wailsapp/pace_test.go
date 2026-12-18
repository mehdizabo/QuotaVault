package wailsapp

import (
	"strings"
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
)

func TestComputePace(t *testing.T) {
	now := time.Date(2026, time.December, 18, 12, 0, 0, 0, time.UTC)
	claude := LaneState{Provider: model.ProviderClaude}

	t.Run("skips wallet and unknown rows", func(t *testing.T) {
		walletLane := LaneState{Provider: model.ProviderWallet}
		if got := computePace(walletLane, UsageRowState{Percent: 50, WindowMinutes: 300, ResetsAt: now.Add(2 * time.Hour)}, i18n.English, now); got.Status != "" {
			t.Fatalf("wallet pace = %+v, want empty", got)
		}
		if got := computePace(claude, UsageRowState{Percent: 50, UsageUnknown: true, WindowMinutes: 300, ResetsAt: now.Add(2 * time.Hour)}, i18n.English, now); got.Status != "" {
			t.Fatalf("unknown pace = %+v, want empty", got)
		}
	})

	t.Run("fast burn predicts depletion", func(t *testing.T) {
		// 5h window, 1h elapsed (20%), already at 50% -> projected 250%, runs out in ~1h.
		row := UsageRowState{
			Percent:       50,
			WindowMinutes: 300,
			ResetsAt:      now.Add(4 * time.Hour),
		}
		got := computePace(claude, row, i18n.Italian, now)
		if got.Status != paceStatusFast {
			t.Fatalf("status = %q, want %q", got.Status, paceStatusFast)
		}
		if got.ProjectedPercent != 250 {
			t.Fatalf("projected = %v, want 250", got.ProjectedPercent)
		}
		if !strings.Contains(got.Text, "Finisce") {
			t.Fatalf("text = %q, want Italian depletion estimate", got.Text)
		}
	})

	t.Run("weekly fast burn names weekday", func(t *testing.T) {
		// 7d window (10080m), 2 days elapsed, 50% used -> runs out in 2 days.
		row := UsageRowState{
			Percent:       50,
			WindowMinutes: 10080,
			ResetsAt:      now.Add(5 * 24 * time.Hour),
		}
		got := computePace(claude, row, i18n.English, now)
		if got.Status != paceStatusFast {
			t.Fatalf("status = %q, want %q", got.Status, paceStatusFast)
		}
		if !strings.HasPrefix(got.Text, "Runs out ") {
			t.Fatalf("text = %q, want weekday estimate", got.Text)
		}
	})

	t.Run("comfortable pace", func(t *testing.T) {
		// 5h window, 2.5h elapsed (50%), 25% used -> projected 50%.
		row := UsageRowState{
			Percent:       25,
			WindowMinutes: 300,
			ResetsAt:      now.Add(150 * time.Minute),
		}
		got := computePace(claude, row, i18n.English, now)
		if got.Status != paceStatusOK || got.ProjectedPercent != 50 {
			t.Fatalf("got %+v, want ok ~50%%", got)
		}
	})

	t.Run("tight pace", func(t *testing.T) {
		// 5h window, 2.5h elapsed (50%), 46% used -> projected 92%.
		row := UsageRowState{
			Percent:       46,
			WindowMinutes: 300,
			ResetsAt:      now.Add(150 * time.Minute),
		}
		got := computePace(claude, row, i18n.Italian, now)
		if got.Status != paceStatusTight || got.ProjectedPercent != 92 {
			t.Fatalf("got %+v, want tight ~92%%", got)
		}
	})

	t.Run("depleted", func(t *testing.T) {
		row := UsageRowState{Percent: 100, WindowMinutes: 300, ResetsAt: now.Add(time.Hour)}
		got := computePace(claude, row, i18n.Italian, now)
		if got.Status != paceStatusDepleted || got.Text != "Quota esaurita" {
			t.Fatalf("got %+v, want depleted", got)
		}
	})

	t.Run("skips right after reset", func(t *testing.T) {
		// Only 1 minute elapsed in 5h window.
		row := UsageRowState{Percent: 10, WindowMinutes: 300, ResetsAt: now.Add(299 * time.Minute)}
		if got := computePace(claude, row, i18n.English, now); got.Status != "" {
			t.Fatalf("got %+v, want empty right after reset", got)
		}
	})
}
