package opencode

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/model"
)

var errUsageMalformed = errors.New("opencode usage response is malformed")

// The endpoint reports three fixed windows: the rolling five-hour session
// window, the seven-day window, and the billing month. Each is a percentage
// already spent, so nothing has to be derived.
const (
	rollingWindowMinutes = 300
	weeklyWindowMinutes  = 10080
	monthlyWindowMinutes = 43200
)

type usageWindow struct {
	Status   string   `json:"status"`
	Percent  *float64 `json:"percent"`
	ResetsAt string   `json:"resetsAt"`
}

type usageEnvelope struct {
	Usage struct {
		Rolling *usageWindow `json:"rolling"`
		Weekly  *usageWindow `json:"weekly"`
		Monthly *usageWindow `json:"monthly"`
	} `json:"usage"`
}

// NormalizeUsage turns the endpoint's document into a snapshot. It mirrors the
// Claude provider's five-hour and seven-day mapping and adds the billing month
// as a third limit.
func NormalizeUsage(raw []byte, fetchedAt time.Time) (model.UsageSnapshot, error) {
	var envelope usageEnvelope
	if json.Unmarshal(raw, &envelope) != nil {
		return model.UsageSnapshot{}, errUsageMalformed
	}
	if envelope.Usage.Rolling == nil && envelope.Usage.Weekly == nil && envelope.Usage.Monthly == nil {
		return model.UsageSnapshot{}, errUsageMalformed
	}
	snapshot := model.UsageSnapshot{
		Provider:  ProviderID,
		Plan:      model.PlanUnknown,
		FetchedAt: fetchedAt.UTC(),
	}
	appendWindow := func(id, label string, windowMinutes int, entry *usageWindow) {
		if entry == nil {
			return
		}
		limit := model.UsageLimit{
			ID:            id,
			Label:         label,
			WindowMinutes: windowMinutes,
			ResetsAt:      parseResetTime(entry.ResetsAt),
		}
		if entry.Percent == nil {
			// The window is known, the consumption is not. Say so instead of
			// reporting a confident zero.
			limit.UsageUnknown = true
		} else {
			limit.UsedPercent, limit.RemainingPercent = model.PercentPair(*entry.Percent, false)
		}
		snapshot.Limits = append(snapshot.Limits, limit)
	}
	appendWindow("five_hour", "5 hour", rollingWindowMinutes, envelope.Usage.Rolling)
	appendWindow("seven_day", "7 day", weeklyWindowMinutes, envelope.Usage.Weekly)
	appendWindow("monthly", model.UsageWindowLabel(monthlyWindowMinutes), monthlyWindowMinutes, envelope.Usage.Monthly)
	return snapshot, nil
}

// parseResetTime accepts the RFC3339 timestamp with milliseconds the endpoint
// sends. An unparsable value leaves the reset time unknown rather than failing
// the whole reading: the percentage is still correct.
func parseResetTime(value string) time.Time {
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
