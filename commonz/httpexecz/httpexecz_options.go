package httpexecz

import (
	"time"
)

// Strategy defines whether requests and responses are processed in memory or spooled to disk.
type Strategy int

const (
	// StrategyAuto selects StrategyDisk if DumpDir (or OutScript) is set, otherwise StrategyMemory.
	StrategyAuto Strategy = iota

	// StrategyMemory processes all request and response payloads entirely in memory.
	StrategyMemory

	// StrategyDisk spools request payloads and responses to disk in the dump directory.
	StrategyDisk
)

// Options configures an exec-based HTTP Transport.
type Options struct {
	// Command specifies the executable binary to run (defaults to "curl").
	Command string

	// ExtraArgs specifies additional command-line arguments passed to the command.
	ExtraArgs []string

	// DisableHTTP11 specifies whether to disable forcing HTTP/1.1.
	// When false (default), --http1.1 is passed to curl to guarantee compatibility
	// with net/http.ReadResponse.
	DisableHTTP11 bool

	// Timeout specifies an optional process execution timeout if the request context has no deadline.
	Timeout time.Duration

	// Env specifies additional environment variables for the command execution.
	Env []string

	// Strategy specifies the execution strategy (StrategyAuto, StrategyMemory, or StrategyDisk).
	// Defaults to StrategyAuto.
	Strategy Strategy

	// DumpDir specifies a directory where all transaction artifacts:
	//   - <baseName>.sh: runnable reproduction script
	//   - <baseName>.in.payload: request body (if request had a body)
	//   - <baseName>.out.payload: raw HTTP response headers and body
	//   - <baseName>.log: wire trace log (if DumpTrace is true or Trace is set)
	// will be written. When non-empty, Strategy defaults to StrategyDisk.
	DumpDir string

	// DumpTrace specifies whether to automatically dump curl wire trace logs (.log) into DumpDir.
	DumpTrace bool

	// Trace specifies an optional directory path where wire trace logs will be written.
	// When non-empty, curl is invoked with --trace <dir>/dump-[ts]-[host]-[path]-[rnd].log.
	// The directory is created automatically if it does not exist.
	Trace string

	// OutScript is an alias for DumpDir kept for backwards compatibility.
	OutScript string

	// BeforeExec optionally inspects or mutates the executable binary and arguments
	// before process execution. If it returns an error, the round-trip aborts immediately.
	BeforeExec func(cmd string, args []string) (string, []string, error)
}

func (o *Options) fix() {
	if o.Command == "" {
		o.Command = "curl"
	}
	if o.DumpDir == "" && o.OutScript != "" {
		o.DumpDir = o.OutScript
	}
}
