//go:build windows

package clipboard

import (
	"os/exec"
	"strings"
)

// Write puts text on the clipboard through clip.exe.
func Write(text string) error {
	command := exec.Command("cmd", "/c", "clip")
	command.Stdin = strings.NewReader(text)
	return command.Run()
}
