package tokenharbor

import (
	"testing"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
)

var liveResetAt = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)

func TestNormalizeAllowanceMapsPlanAndFree(t *testing.T) {
	fetchedAt := time.Date(2026, 12, 12, 20, 0, 0, 0, time.UTC)
	snapshot, err := NormalizeAllowance([]byte(allowanceFixture), fetchedAt)
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if snapshot.Provider != ProviderID || snapshot.Plan != model.NormalizePlan(ProviderID, "Agent Pass") {
		t.Fatalf("header = %+v", snapshot)
	}
	if !snapshot.FetchedAt.Equal(fetchedAt) {
		t.Fatalf("fetchedAt = %s", snapshot.FetchedAt)
	}
	if len(snapshot.Limits) != 2 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	plan := snapshot.Limits[0]
	if plan.ID != "plan" || plan.Label != "Plan" || plan.UsedPercent != 42 || plan.RemainingPercent != 58 {
		t.Fatalf("plan limit = %+v", plan)
	}
	if plan.WindowMinutes != 10080 || !plan.ResetsAt.Equal(liveResetAt) || plan.UsageUnknown {
		t.Fatalf("plan window = %+v", plan)
	}
	free := snapshot.Limits[1]
	if free.ID != "free" || free.Label != "Free" || free.UsedPercent != 26 || free.RemainingPercent != 74 {
		t.Fatalf("free limit = %+v", free)
	}
	if free.WindowMinutes != 10080 || !free.ResetsAt.Equal(liveResetAt) || free.UsageUnknown {
		t.Fatalf("free window = %+v", free)
	}
}

func TestNormalizeAllowanceShowsZeroFreeTier(t *testing.T) {
	// The free tier is its own bucket: a zero is a real reading and stays
	// visible next to the plan.
	body := `{"plan_name":"Agent Pass","on_plan":true,"used_pct":0,"plan_used_pct":42,` +
		`"reset_at":"2026-12-19T12:00:00+00:00","period_started_at":"2026-12-12T12:00:00+00:00",` +
		`"period_ends_at":"2026-12-19T12:00:00+00:00"}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 2 || snapshot.Limits[0].ID != "plan" || snapshot.Limits[1].ID != "free" {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if free := snapshot.Limits[1]; free.UsedPercent != 0 || free.RemainingPercent != 100 {
		t.Fatalf("free limit = %+v", free)
	}
}

func TestNormalizeAllowanceFreeOnly(t *testing.T) {
	body := `{"plan_name":"Agent Pass","on_plan":false,"used_pct":0,"reset_at":"2026-12-19T12:00:00Z"}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 1 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	limit := snapshot.Limits[0]
	if limit.ID != "free" || limit.Label != "Free" || limit.UsedPercent != 0 || limit.RemainingPercent != 100 {
		t.Fatalf("free limit = %+v", limit)
	}
}

func TestNormalizeAllowanceExhaustedFreeTierIsShown(t *testing.T) {
	body := `{"plan_name":"Agent Pass","on_plan":true,"used_pct":0,"exhausted":true,"plan_used_pct":10,` +
		`"reset_at":"2026-12-19T12:00:00Z"}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 2 || snapshot.Limits[1].ID != "free" {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
}

func TestNormalizeAllowanceUnavailableFreeTierIsUnknown(t *testing.T) {
	body := `{"plan_name":"Agent Pass","on_plan":false,"free_unavailable":true,` +
		`"free_unavailable_note":"free tier paused","reset_at":"2026-12-19T12:00:00Z"}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 1 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
	if limit := snapshot.Limits[0]; !limit.UsageUnknown || limit.UsedPercent != 0 {
		t.Fatalf("free limit = %+v", limit)
	}
}

func TestNormalizeAllowanceMissingPercentIsUnknown(t *testing.T) {
	body := `{"plan_name":"Agent Pass","on_plan":true,"reset_at":"2026-12-19T12:00:00Z"}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 1 || !snapshot.Limits[0].UsageUnknown {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
}

func TestNormalizeAllowanceWindowMinutes(t *testing.T) {
	tests := []struct {
		name      string
		startedAt string
		endsAt    string
		want      int
	}{
		{name: "seven days", startedAt: "2026-12-12T12:00:00+00:00", endsAt: "2026-12-19T12:00:00+00:00", want: 10080},
		{name: "three days", startedAt: "2026-12-12T12:00:00Z", endsAt: "2026-12-15T12:00:00Z", want: 4320},
		{name: "offset crosses midnight", startedAt: "2026-12-12T23:00:00-05:00", endsAt: "2026-12-19T23:00:00-05:00", want: 10080},
		{name: "missing start", startedAt: "", endsAt: "2026-12-19T12:00:00Z", want: 10080},
		{name: "missing end", startedAt: "2026-12-12T12:00:00Z", endsAt: "", want: 10080},
		{name: "reversed", startedAt: "2026-12-19T12:00:00Z", endsAt: "2026-12-12T12:00:00Z", want: 10080},
		{name: "unparsable", startedAt: "yesterday", endsAt: "tomorrow", want: 10080},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := allowanceWindowMinutes(test.startedAt, test.endsAt); got != test.want {
				t.Fatalf("window = %d, want %d", got, test.want)
			}
		})
	}
}

func TestNormalizeAllowanceResetFallback(t *testing.T) {
	body := `{"plan_name":"Agent Pass","on_plan":true,"plan_used_pct":1,` +
		`"reset_at":"not-a-time","period_ends_at":"2026-12-19T12:00:00+00:00"}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if !snapshot.Limits[0].ResetsAt.Equal(liveResetAt) {
		t.Fatalf("reset = %s, want %s", snapshot.Limits[0].ResetsAt, liveResetAt)
	}

	body = `{"plan_name":"Agent Pass","on_plan":true,"plan_used_pct":1}`
	snapshot, err = NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if !snapshot.Limits[0].ResetsAt.IsZero() {
		t.Fatalf("reset = %s, want zero", snapshot.Limits[0].ResetsAt)
	}
}

func TestNormalizeAllowanceClampsPercentages(t *testing.T) {
	body := `{"plan_name":"Agent Pass","on_plan":true,"used_pct":140,"plan_used_pct":-5}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if plan := snapshot.Limits[0]; plan.UsedPercent != 0 || plan.RemainingPercent != 100 {
		t.Fatalf("plan = %+v", plan)
	}
	if free := snapshot.Limits[1]; free.UsedPercent != 100 || free.RemainingPercent != 0 {
		t.Fatalf("free = %+v", free)
	}
}

func TestNormalizeAllowanceRejectsMalformedDocuments(t *testing.T) {
	for _, body := range []string{"", "not json", `{"plan_name":`, `{}`, `null`, `[]`, `"text"`} {
		if snapshot, err := NormalizeAllowance([]byte(body), time.Now()); err == nil {
			t.Errorf("body %q produced %+v, want an error", body, snapshot)
		}
	}
}

func TestNormalizeAllowanceAcceptsLiveShapeWithOptionalFields(t *testing.T) {
	// free_unavailable/free_unavailable_note may appear and must not break the
	// reading; the live document also carries every field below.
	body := `{"plan_name":"Agent Pass","models":["m"],"models_enabled":true,"on_plan":true,` +
		`"campaign":true,"req_used":7,"reset_at":"2026-12-19T12:00:00+00:00","unlocked":false,` +
		`"used_pct":5,"activated":true,"exhausted":false,"rpm_limit":30,"buffer_pct":0,` +
		`"plan_used_pct":50,"base_share_pct":5,"campaign_label":"Winter",` +
		`"period_ends_at":"2026-12-19T12:00:00+00:00","plan_exhausted":false,` +
		`"period_started_at":"2026-12-12T12:00:00+00:00","free_unavailable":false,"free_unavailable_note":""}`
	snapshot, err := NormalizeAllowance([]byte(body), time.Now())
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if len(snapshot.Limits) != 2 {
		t.Fatalf("limits = %+v", snapshot.Limits)
	}
}
