//go:build !windows

// Reused from QuotaDock (https://github.com/jungdosa/QuotaDock), MIT License — Copyright (c) 2026 jungdosa.

package platform

func CurrentWindowsBuild() (int, error) {
	return 0, errUnsupportedPlatform
}

func SupportsTrayIconPromotion() bool {
	return false
}

func SetTrayIconPromoted(string, bool) (TrayPromotionResult, error) {
	return TrayPromotionUnsupported, nil
}
