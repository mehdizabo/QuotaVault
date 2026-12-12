//go:build !windows && !darwin

package antigravity

import "testing"

func TestCLIDisabledOutsideWindowsAndDarwin(t *testing.T) {
	if defaultCLIClient() != nil || NewLocalClient().cli != nil {
		t.Fatal("CLI enabled outside Windows")
	}
}
