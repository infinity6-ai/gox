//go:build windows

package cmdexecllel

import (
	"os"
)

var shutdownSignals = []os.Signal{os.Interrupt}

func exitCodeForSignal(sig os.Signal) int {
	return 130
}
