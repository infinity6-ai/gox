//go:build !windows

package cmdexecllel

import (
	"os"
	"syscall"
)

var shutdownSignals = []os.Signal{os.Interrupt, syscall.SIGTERM}

func exitCodeForSignal(sig os.Signal) int {
	if sig == syscall.SIGTERM {
		return 143
	}
	return 130
}
