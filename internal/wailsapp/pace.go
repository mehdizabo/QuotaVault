package wailsapp

import (
	"fmt"
	"math"
	"time"

	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
)

const (
	paceStatusOK       = "ok"
	paceStatusTight    = "tight"
	paceStatusFast     = "fast"
	paceStatusDepleted = "depleted"
)

type paceProjection struct {
	Status           string
	Text             string
	ProjectedPercent float64
}

// computePace estimates how fast a quota window is burning based on elapsed
// time vs used percentage — purely local arithmetic, no AI call needed.
func computePace(lane LaneState, row UsageRowState, language i18n.Language, now time.Time) paceProjection {
	if lane.Provider == model.ProviderWallet || row.UsageUnknown || row.WindowMinutes <= 0 {
		return paceProjection{}
	}

	isItalian := language == i18n.Italian

	if row.Percent >= 99.5 {
		text := "Quota reached"
		if isItalian {
			text = "Quota esaurita"
		}
		return paceProjection{
			Status:           paceStatusDepleted,
			Text:             text,
			ProjectedPercent: 100,
		}
	}

	window := time.Duration(row.WindowMinutes) * time.Minute
	var elapsed time.Duration
	if row.DisplayOverride {
		remainingPct := model.ClampPercent(row.DisplayRemainingPercent)
		elapsedShare := (100 - remainingPct) / 100
		if elapsedShare <= 0 || elapsedShare >= 1 {
			return paceProjection{}
		}
		elapsed = time.Duration(elapsedShare * float64(window))
	} else {
		if row.ResetsAt.IsZero() {
			return paceProjection{}
		}
		remaining := row.ResetsAt.Sub(now)
		if remaining <= 0 || remaining >= window {
			return paceProjection{}
		}
		elapsed = window - remaining
	}

	// Avoid noisy projections right after a reset or with near-zero consumption.
	minElapsed := max(5*time.Minute, window/100)
	if elapsed < minElapsed || row.Percent < 1.5 {
		return paceProjection{}
	}

	elapsedShare := elapsed.Minutes() / float64(row.WindowMinutes)
	if elapsedShare <= 0 || elapsedShare >= 1 {
		return paceProjection{}
	}

	projected := row.Percent / elapsedShare
	cappedProjected := math.Min(999, math.Round(projected))

	if projected > 105 {
		ratePerMin := row.Percent / elapsed.Minutes()
		minsLeft := (100 - row.Percent) / ratePerMin
		if minsLeft < 1 {
			minsLeft = 1
		}
		depletesAt := now.Add(time.Duration(minsLeft * float64(time.Minute)))
		return paceProjection{
			Status:           paceStatusFast,
			Text:             formatDepletionText(minsLeft, depletesAt, isItalian),
			ProjectedPercent: cappedProjected,
		}
	}

	if projected >= 85 {
		if isItalian {
			return paceProjection{
				Status:           paceStatusTight,
				Text:             fmt.Sprintf("Al limite (~%.0f%% al reset)", cappedProjected),
				ProjectedPercent: cappedProjected,
			}
		}
		return paceProjection{
			Status:           paceStatusTight,
			Text:             fmt.Sprintf("Close to limit (~%.0f%% by reset)", cappedProjected),
			ProjectedPercent: cappedProjected,
		}
	}

	if isItalian {
		return paceProjection{
			Status:           paceStatusOK,
			Text:             fmt.Sprintf("Ritmo ok (~%.0f%% al reset)", cappedProjected),
			ProjectedPercent: cappedProjected,
		}
	}
	return paceProjection{
		Status:           paceStatusOK,
		Text:             fmt.Sprintf("On pace (~%.0f%% by reset)", cappedProjected),
		ProjectedPercent: cappedProjected,
	}
}

func formatDepletionText(minsLeft float64, depletesAt time.Time, isItalian bool) string {
	localAt := depletesAt.Local()
	if minsLeft < 60 {
		m := int(math.Round(minsLeft))
		if m < 1 {
			m = 1
		}
		if isItalian {
			return fmt.Sprintf("Finisce in ~%dm", m)
		}
		return fmt.Sprintf("Runs out in ~%dm", m)
	}
	if minsLeft < 24*60 {
		hours := int(math.Round(minsLeft / 60))
		if hours < 1 {
			hours = 1
		}
		clock := localAt.Format("15:04")
		if isItalian {
			return fmt.Sprintf("Finisce alle %s (~%dh)", clock, hours)
		}
		return fmt.Sprintf("Runs out ~%s (~%dh)", clock, hours)
	}
	day := shortWeekday(localAt.Weekday(), isItalian)
	clock := localAt.Format("15:04")
	if isItalian {
		return fmt.Sprintf("Finisce %s %s", day, clock)
	}
	return fmt.Sprintf("Runs out %s %s", day, clock)
}

func shortWeekday(day time.Weekday, isItalian bool) string {
	if isItalian {
		switch day {
		case time.Sunday:
			return "dom"
		case time.Monday:
			return "lun"
		case time.Tuesday:
			return "mar"
		case time.Wednesday:
			return "mer"
		case time.Thursday:
			return "gio"
		case time.Friday:
			return "ven"
		case time.Saturday:
			return "sab"
		}
	}
	return day.String()[:3]
}
