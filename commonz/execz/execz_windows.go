//go:build windows

package execz

import (
	"os/exec"
)

func setupProcessGroup(cmd *exec.Cmd) {
	// Process groups with Setpgid are not supported on Windows.
}

func terminateProcessGroup(pid int, cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func killProcessGroup(pid int, cmd *exec.Cmd) {
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}
