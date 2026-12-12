package tokenharbor

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jungdosa/QuotaDock/internal/model"
)

var errAllowanceMalformed = errors.New("tokenharbor allowance response is malformed")

// weeklyWindowMinutes is the documented plan window and the fallback whenever
// the response's own period boundaries are missing or unparsable. The live
// value is exactly seven days.
const weeklyWindowMinutes = 10080

// allowance is the /api/cli/free-tier document. Percent fields that can be
// absent are pointers so an empty object is distinguishable from a real
// all-zero answer.
type allowance struct {
	PlanName            string   `json:"plan_name"`
	Models              []string `json:"models"`
	ModelsEnabled       bool     `json:"models_enabled"`
	OnPlan              bool     `json:"on_plan"`
	Campaign            bool     `json:"campaign"`
	RequestsUsed        int      `json:"req_used"`
	ResetAt             string   `json:"reset_at"`
	Unlocked            bool     `json:"unlocked"`
	UsedPercent         *float64 `json:"used_pct"`
	Activated           bool     `json:"activated"`
	Exhausted           bool     `json:"exhausted"`
	RPMLimit            int      `json:"rpm_limit"`
	BufferPercent       int      `json:"buffer_pct"`
	PlanUsedPercent     *float64 `json:"plan_used_pct"`
	BaseSharePercent    int      `json:"base_share_pct"`
	CampaignLabel       string   `json:"campaign_label"`
	PeriodEndsAt        string   `json:"period_ends_at"`
	PlanExhausted       bool     `json:"plan_exhausted"`
	PeriodStartedAt     string   `json:"period_started_at"`
	FreeUnavailable     bool     `json:"free_unavailable"`
	FreeUnavailableNote string   `json:"free_unavailable_note"`
}

// NormalizeAllowance maps the endpoint's document onto the two allowance
// windows QuotaDock renders. The plan limit exists only while the account is
// on a plan; the free limit is the sub-allowance that keeps answering when it
// is not, so it is always emitted for a free account or once it has been used.
func NormalizeAllowance(raw []byte, fetchedAt time.Time) (model.UsageSnapshot, error) {
	var document allowance
	if err := json.Unmarshal(raw, &document); err != nil {
		return model.UsageSnapshot{}, errAllowanceMalformed
	}
	if document.PlanName == "" && document.ResetAt == "" && document.PeriodEndsAt == "" &&
		document.UsedPercent == nil && document.PlanUsedPercent == nil {
		return model.UsageSnapshot{}, errAllowanceMalformed
	}

	resetsAt := parseAllowanceTime(document.ResetAt)
	if resetsAt.IsZero() {
		resetsAt = parseAllowanceTime(document.PeriodEndsAt)
	}
	windowMinutes := allowanceWindowMinutes(document.PeriodStartedAt, document.PeriodEndsAt)

	snapshot := model.UsageSnapshot{
		Provider:  ProviderID,
		Plan:      model.NormalizePlan(ProviderID, document.PlanName),
		FetchedAt: fetchedAt.UTC(),
	}

	if document.OnPlan {
		snapshot.Limits = append(snapshot.Limits, allowanceLimit(
			"plan", "Plan", document.PlanUsedPercent, windowMinutes, resetsAt))
	}

	usedPercent := 0.0
	if document.UsedPercent != nil {
		usedPercent = *document.UsedPercent
	}
	if usedPercent > 0 || document.Exhausted || !document.OnPlan {
		limit := allowanceLimit("free", "Free", document.UsedPercent, windowMinutes, resetsAt)
		// The free tier is reported as unavailable and carries no figure:
		// show a dash instead of a confident zero.
		if document.FreeUnavailable && document.UsedPercent == nil {
			limit.UsageUnknown = true
		}
		snapshot.Limits = append(snapshot.Limits, limit)
	}

	return snapshot, nil
}

func allowanceLimit(id, label string, usedPercent *float64, windowMinutes int, resetsAt time.Time) model.UsageLimit {
	limit := model.UsageLimit{
		ID:            id,
		Label:         label,
		WindowMinutes: windowMinutes,
		ResetsAt:      resetsAt,
	}
	if usedPercent != nil {
		limit.UsedPercent, limit.RemainingPercent = model.PercentPair(*usedPercent, false)
	} else {
		// The window is known, the consumption is not: show a dash rather
		// than a confident zero.
		limit.UsageUnknown = true
	}
	return limit
}

// allowanceWindowMinutes is the plan period in minutes. Both boundaries must
// parse and describe a forward interval; anything else falls back to the
// documented week rather than inventing a window from one timestamp.
func allowanceWindowMinutes(startedAt, endsAt string) int {
	start := parseAllowanceTime(startedAt)
	end := parseAllowanceTime(endsAt)
	if start.IsZero() || end.IsZero() || !end.After(start) {
		return weeklyWindowMinutes
	}
	minutes := int(end.Sub(start).Minutes())
	if minutes <= 0 {
		return weeklyWindowMinutes
	}
	return minutes
}

// parseAllowanceTime accepts the RFC3339 timestamps the endpoint sends,
// including a numeric offset instead of Z. An unparsable value leaves the time
// unknown rather than failing the reading: the percentages are still correct.
func parseAllowanceTime(value string) time.Time {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339, trimmed)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}
