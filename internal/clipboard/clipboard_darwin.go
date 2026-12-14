// Package clipboard writes text to the system clipboard without a shell, so a
// saved secret is never interpolated into a command line.
package clipboard

import (
	"os/exec"
	"strings"
)

// Write puts text on the clipboard.
func Write(text string) error {
	command := exec.Command("/usr/bin/pbcopy")
	command.Stdin = strings.NewReader(text)
	return command.Run()
}
