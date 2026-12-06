//go:build windows

package execllel

import (
	"os"
	"os/exec"
)

func setupSysProcAttr(cmd *exec.Cmd) {
	// Process groups with Setpgid are not supported on Windows without job objects.
}

func getPGID(pid int) int {
	return pid
}

func signalProcess(pid int, pgid int, osCmd *exec.Cmd, sig os.Signal) error {
	if osCmd != nil && osCmd.Process != nil {
		return osCmd.Process.Signal(sig)
	}
	return nil
}

func terminateProcess(pid int, pgid int, osCmd *exec.Cmd) error {
	if osCmd != nil && osCmd.Process != nil {
		return osCmd.Process.Kill()
	}
	return nil
}

func killProcess(pid int, pgid int, osCmd *exec.Cmd) error {
	if osCmd != nil && osCmd.Process != nil {
		return osCmd.Process.Kill()
	}
	return nil
}

func cancelProcessGroup(osCmd *exec.Cmd) error {
	if osCmd != nil && osCmd.Process != nil {
		return osCmd.Process.Kill()
	}
	return nil
}

func extractSignal(err error) string {
	return ""
}
