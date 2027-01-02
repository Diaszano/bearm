//go:build darwin

package darwin

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// HasGUISession reports whether the current macOS process is running inside a
// non-root, non-SSH Aqua graphical login session suitable for Finder automation.
func HasGUISession(getenv func(string) string) bool {
	if os.Geteuid() == 0 {
		return false
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" {
		return false
	}
	out, err := exec.CommandContext(context.Background(), "/bin/launchctl", "managername").Output()
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(out)) == "Aqua"
}
