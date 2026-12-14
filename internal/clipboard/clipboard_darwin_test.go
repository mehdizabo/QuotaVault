//go:build darwin

package clipboard

import (
	"os/exec"
	"testing"
	"time"
)

// TestWriteRoundTrip writes a marker, reads it back through pbpaste and
// restores whatever was on the clipboard before.
func TestWriteRoundTrip(t *testing.T) {
	previous, _ := exec.Command("/usr/bin/pbpaste").Output()
	marker := "quotavault clipboard test " + time.Now().Format(time.RFC3339Nano)
	if err := Write(marker); err != nil {
		t.Fatalf("write: %v", err)
	}
	t.Cleanup(func() { _ = Write(string(previous)) })
	got, err := exec.Command("/usr/bin/pbpaste").Output()
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if string(got) != marker {
		t.Fatalf("clipboard = %q, want %q", string(got), marker)
	}
}
