package wailsapp

import (
	"time"

	"github.com/mehdizabo/QuotaVault/internal/i18n"
	"github.com/mehdizabo/QuotaVault/internal/model"
	"github.com/mehdizabo/QuotaVault/internal/settings"
)

// DemoConfig makes visual review deterministic regardless of saved settings.
func DemoConfig(config settings.Config) settings.Config {
	config.Language = settings.Language(i18n.Korean)
	config.Theme = settings.ThemeDark
	config.UsageMode = settings.UsageUsed
	config.WarningsEnabled = true
	config.WarningPercent = 75
	config.DangerPercent = 90
	config.WarningColor = "amber"
	config.DangerColor = "red"
	config.ProviderColors = map[string]string{
		"claude":             "orange",
		"codex":              "gray",
		"antigravity":        "slate",
		"antigravity-gemini": "violet",
		"opencode":           "cyan",
		"tokenharbor":        "emerald",
		"sideren":            "sky",
		"opendesign":         "indigo",
	}
	config.ShowClaude = true
	config.ShowCodex = true
	config.ShowAGGemini = true
	config.ShowAGClaude = true
	config.ShowOpencode = true
	config.ShowTokenHarbor = true
	config.ShowSideren = true
	config.ShowOpenDesign = true
	config.DisplayMode = settings.ModeNormal
	return config.Validated()
}

// DemoViewState returns the fixed visual-review fixture.
// It deliberately does not construct or call any provider.
func DemoViewState() ViewState {
	return ViewState{
		LastRefresh: time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
		Lanes: []LaneState{
			{
				Provider:   model.ProviderClaude,
				Name:       "Claude",
				Plan:       model.Plan("MAX 20X"),
				Status:     model.StatusConnected,
				CLIVersion: "2.1.215",
				FetchedAt:  time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Rows: []UsageRowState{
					demoRow("세션", 42, 300, "2h 47m", "초기화 7.24 15:20", 55.67),
					demoRow("주간", 68, 10080, "3d 6h", "초기화 7.28 09:00", 46.55),
					demoRow("Fable", 12, 10080, "3d 6h", "초기화 7.28 09:00", 46.55),
				},
			},
			{
				Provider:   model.ProviderCodex,
				Name:       "Codex",
				Plan:       model.Plan("PLUS"),
				Status:     model.StatusConnected,
				CLIVersion: "0.58.0",
				FetchedAt:  time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Credits:    &model.Credits{Balance: 2.39},
				Rows: []UsageRowState{
					demoRow("세션", 31, 300, "1h 08m", "초기화 7.24 13:41", 22.67),
					demoRow("주간", 55, 10080, "4d 19h", "초기화 7.29 08:00", 68.78),
				},
			},
			{
				Provider:  model.ProviderAntigravity,
				Name:      "Antigravity",
				Plan:      model.Plan("AI ULTRA"),
				Status:    model.StatusConnected,
				Source:    "Local LSP",
				FetchedAt: time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Rows: []UsageRowState{
					demoRow("Gemini Models", 8, 300, "4h 02m", "초기화 7.24 16:35", 80.67),
					demoRow("Gemini Models", 24, 10080, "5d 2h", "초기화 7.29 15:00", 72.80),
					demoRow("Claude/GPT Models", 91, 300, "0h 38m", "초기화 7.24 13:11", 12.67),
					demoRow("Claude/GPT Models", 77, 10080, "5d 2h", "초기화 7.29 15:00", 72.80),
				},
			},
			{
				Provider:   model.ProviderOpencode,
				Name:       "OpenCode",
				Status:     model.StatusConnected,
				CLIVersion: "0.9.4",
				FetchedAt:  time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Rows: []UsageRowState{
					demoRow("세션", 27, 300, "1h 52m", "초기화 7.24 14:25", 73.33),
					demoRow("주간", 44, 10080, "4d 20h", "초기화 7.29 09:00", 56.00),
					demoRow("월간", 61, 43200, "7d 11h", "초기화 8.01 00:00", 39.00),
				},
			},
			{
				Provider:   model.ProviderTokenHarbor,
				Name:       "Token Harbor",
				Plan:       model.Plan("PRO"),
				Status:     model.StatusConnected,
				CLIVersion: "1.2.0",
				FetchedAt:  time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Rows: []UsageRowState{
					demoRow("주간", 42, 10080, "4d 12h", "초기화 7.29 00:00", 64.29),
					demoRow("무료", 12, 10080, "4d 12h", "초기화 7.29 00:00", 88.00),
				},
			},
			{
				Provider:  model.ProviderSideren,
				Name:      "Sideren",
				Plan:      model.Plan("GO"),
				Status:    model.StatusConnected,
				FetchedAt: time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Credits:   &model.Credits{Balance: 4.25, Currency: "USD", HasCredits: true},
				Rows: []UsageRowState{
					demoRow("5h", 12, 300, "4h 10m", "reset 7.24 16:43", 30.00),
					demoRow("Weekly", 34, 10080, "4d 12h", "reset 7.29 00:00", 64.29),
					demoRow("Monthly", 56, 43200, "12d", "reset 8.12 00:00", 40.00),
				},
			},
			{
				Provider:  model.ProviderOpenDesign,
				Name:      "OpenDesign",
				Plan:      model.Plan("PRO"),
				Status:    model.StatusConnected,
				Source:    model.SourceWebSignIn,
				FetchedAt: time.Date(2026, time.July, 24, 12, 33, 0, 0, time.Local),
				Credits:   &model.Credits{Balance: 12.50, Currency: "USD", HasCredits: true},
				Rows: []UsageRowState{
					demoRow("5h", 18, 300, "3h 40m", "reset 7.24 16:13", 82.00),
					demoRow("Weekly", 41, 10080, "4d 12h", "reset 7.29 00:00", 59.00),
				},
			},
		},
	}
}

func demoRow(label string, percent float64, windowMinutes int, remaining, reset string, remainingPercent float64) UsageRowState {
	return UsageRowState{
		Label:                   label,
		Percent:                 percent,
		WindowMinutes:           windowMinutes,
		DisplayOverride:         true,
		DisplayRemaining:        remaining,
		DisplayReset:            reset,
		DisplayRemainingPercent: remainingPercent,
	}
}
