//go:build linux

package execllel

import (
	"fmt"
	"os/exec"
	"syscall"
)

func setupSysProcAttr(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
	}
}

func getPGID(pid int) int {
	if pgid, err := syscall.Getpgid(pid); err == nil {
		return pgid
	}
	return pid
}

func terminateProcess(pid int, pgid int, osCmd *exec.Cmd) error {
	target := pgid
	if target <= 0 {
		target = pid
	}
	if target > 0 {
		if err := syscall.Kill(-target, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
			if osCmd != nil && osCmd.Process != nil {
				return osCmd.Process.Signal(syscall.SIGTERM)
			}
			return fmt.Errorf("failed to send SIGTERM to pgid %d: %w", target, err)
		}
		return nil
	}
	if osCmd != nil && osCmd.Process != nil {
		return osCmd.Process.Signal(syscall.SIGTERM)
	}
	return nil
}

func killProcess(pid int, pgid int, osCmd *exec.Cmd) error {
	target := pgid
	if target <= 0 {
		target = pid
	}
	if target > 0 {
		if err := syscall.Kill(-target, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			if osCmd != nil && osCmd.Process != nil {
				return osCmd.Process.Kill()
			}
			return fmt.Errorf("failed to send SIGKILL to pgid %d: %w", target, err)
		}
		return nil
	}
	if osCmd != nil && osCmd.Process != nil {
		return osCmd.Process.Kill()
	}
	return nil
}

func cancelProcessGroup(osCmd *exec.Cmd) error {
	if osCmd != nil && osCmd.Process != nil && osCmd.Process.Pid > 0 {
		if err := syscall.Kill(-osCmd.Process.Pid, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
			return err
		}
	}
	return nil
}

func extractSignal(err error) string {
	if exitErr, ok := err.(*exec.ExitError); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return ws.Signal().String()
		}
	}
	return ""
}
