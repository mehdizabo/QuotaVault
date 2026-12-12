//go:build !windows && !darwin

package antigravity

func defaultCLIClient() *cliClient { return nil }
