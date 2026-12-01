// Package httpexecz provides an http.RoundTripper implementation that executes
// HTTP transactions via an external command-line process (defaulting to curl).
// It supports both in-memory and disk-based execution strategies.
package httpexecz

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/infinity6-ai/gox/commonz/datez"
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

// Transport implements http.RoundTripper by executing an external CLI process.
type Transport struct {
	opts Options
}

// NewTransport returns a new Transport configured with opts.
func NewTransport(opts Options) *Transport {
	opts.fix()
	return &Transport{
		opts: opts,
	}
}

// NewClient returns a new *http.Client configured with an exec-based Transport.
func NewClient(opts Options) *http.Client {
	return &http.Client{
		Transport: NewTransport(opts),
	}
}

// RoundTrip executes a single HTTP transaction via process execution.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL == nil {
		return nil, fmt.Errorf("httpexecz: request URL is nil")
	}
	if req.URL.String() == "" {
		return nil, fmt.Errorf("httpexecz: request URL is empty")
	}

	// 1. Read request body if present
	var reqBody []byte
	if req.Body != nil && req.Body != http.NoBody {
		var err error
		reqBody, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("httpexecz: failed to read request body: %w", err)
		}
	}
	hasBody := len(reqBody) > 0

	// 2. Resolve strategy and dump directory
	strategy := t.opts.Strategy
	dumpDir := t.opts.DumpDir
	if strategy == StrategyAuto {
		if dumpDir != "" {
			strategy = StrategyDisk
		} else {
			strategy = StrategyMemory
		}
	}

	baseName := generateDumpBaseName(req)

	var inPayloadPath string
	var outPayloadPath string
	var scriptPath string
	var tracePath string

	if dumpDir != "" {
		if err := os.MkdirAll(dumpDir, 0755); err != nil {
			return nil, fmt.Errorf("httpexecz: failed to create dump directory: %w", err)
		}
		scriptPath = filepath.Join(dumpDir, baseName+".sh")
		if hasBody {
			inPayloadPath = filepath.Join(dumpDir, baseName+".in.payload")
			if err := os.WriteFile(inPayloadPath, reqBody, 0644); err != nil {
				return nil, fmt.Errorf("httpexecz: failed to write in-payload file: %w", err)
			}
		}
		if strategy == StrategyDisk {
			outPayloadPath = filepath.Join(dumpDir, baseName+".out.payload")
		}
		if t.opts.DumpTrace {
			tracePath = filepath.Join(dumpDir, baseName+".log")
		}
	}

	if t.opts.Trace != "" {
		if err := os.MkdirAll(t.opts.Trace, 0755); err != nil {
			return nil, fmt.Errorf("httpexecz: failed to create trace directory: %w", err)
		}
		tracePath = filepath.Join(t.opts.Trace, baseName+".log")
	}

	// 3. Build command arguments
	args, err := t.buildArgs(req, hasBody, inPayloadPath, tracePath, strategy)
	if err != nil {
		return nil, fmt.Errorf("httpexecz: failed to build command arguments: %w", err)
	}

	command := t.opts.Command
	if t.opts.BeforeExec != nil {
		command, args, err = t.opts.BeforeExec(command, args)
		if err != nil {
			return nil, fmt.Errorf("httpexecz: BeforeExec failed: %w", err)
		}
	}

	// 4. Generate reproduction shell script if scriptPath is set
	if scriptPath != "" {
		scriptContent := generateScriptContent(command, args, hasBody, tracePath != "", baseName)
		if err := os.WriteFile(scriptPath, []byte(scriptContent), 0755); err != nil {
			return nil, fmt.Errorf("httpexecz: failed to write reproduction script: %w", err)
		}
	}

	// 5. Setup context and process timeout
	ctx := req.Context()
	var cancel context.CancelFunc = func() {}
	if _, hasDeadline := ctx.Deadline(); !hasDeadline && t.opts.Timeout > 0 {
		ctx, cancel = context.WithTimeout(ctx, t.opts.Timeout)
	}
	defer cancel()

	cmd := exec.CommandContext(ctx, command, args...)
	if len(t.opts.Env) > 0 {
		cmd.Env = append(os.Environ(), t.opts.Env...)
	}

	var stderrBuf boundedBuffer
	stderrBuf.maxBytes = 64 * 1024 // 64KB maximum stderr capture
	cmd.Stderr = &stderrBuf

	var stdoutBuf bytes.Buffer
	var outFile *os.File

	if strategy == StrategyDisk {
		if outPayloadPath == "" {
			tmpDir := os.TempDir()
			outPayloadPath = filepath.Join(tmpDir, baseName+".out.payload")
		}
		var err error
		outFile, err = os.Create(outPayloadPath)
		if err != nil {
			return nil, fmt.Errorf("httpexecz: failed to create response payload file: %w", err)
		}
		cmd.Stdout = outFile
	} else {
		cmd.Stdout = &stdoutBuf
		if hasBody {
			cmd.Stdin = bytes.NewReader(reqBody)
		}
	}

	// 6. Execute process synchronously to completion
	runErr := cmd.Run()
	if outFile != nil {
		_ = outFile.Close()
	}

	if runErr != nil {
		return nil, formatExecError(command, runErr, stderrBuf.String(), tracePath, ctx.Err())
	}

	// 7. Parse HTTP response from disk or memory buffer
	var respReader io.Reader
	var respFile *os.File

	if strategy == StrategyDisk {
		var err error
		respFile, err = os.Open(outPayloadPath)
		if err != nil {
			return nil, fmt.Errorf("httpexecz: failed to open response payload file: %w", err)
		}
		respReader = respFile
	} else {
		respReader = &stdoutBuf
	}

	bufReader := bufio.NewReader(respReader)
	var resp *http.Response
	for {
		normReader := normalizeHTTP2StatusLine(bufReader)
		var readErr error
		resp, readErr = http.ReadResponse(normReader, req)
		if readErr != nil {
			if respFile != nil {
				_ = respFile.Close()
			}
			var traceInfo string
			if tracePath != "" {
				traceInfo = fmt.Sprintf(" (trace: %s)", tracePath)
			}
			return nil, fmt.Errorf("httpexecz: failed to read HTTP response from %s%s: %w", command, traceInfo, readErr)
		}
		if resp.StatusCode < 200 {
			// Skip 1xx informational responses (e.g. 100 Continue)
			continue
		}
		break
	}

	if respFile != nil {
		frb := &fileResponseBody{
			body: resp.Body,
			file: respFile,
		}
		runtime.SetFinalizer(frb, func(f *fileResponseBody) {
			_ = f.Close()
		})
		resp.Body = frb
	}

	return resp, nil
}

func (t *Transport) buildArgs(
	req *http.Request,
	hasBody bool,
	inPayloadPath string,
	tracePath string,
	strategy Strategy,
) ([]string, error) {
	var args []string

	args = append(args, "-s", "--raw")

	if !t.opts.DisableHTTP11 {
		args = append(args, "--http1.1")
	}

	method := strings.ToUpper(req.Method)
	if method == "" {
		method = http.MethodGet
	}

	if method == http.MethodHead {
		args = append(args, "-I")
	} else {
		args = append(args, "-i")
		if method == http.MethodGet {
			// When request has a body, curl defaults to POST unless -X GET is explicit
			if hasBody {
				args = append(args, "-X", http.MethodGet)
			}
		} else {
			args = append(args, "-X", method)
		}
	}

	// For bodyless POST/PUT/PATCH, set Content-Length: 0 to prevent 411 Length Required errors
	if !hasBody && (method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch) {
		if req.Header.Get("Content-Length") == "" && req.Header.Get("content-length") == "" {
			args = append(args, "-H", "Content-Length: 0")
		}
	}

	if req.Host != "" && (req.URL == nil || req.Host != req.URL.Host) {
		args = append(args, "-H", fmt.Sprintf("Host: %s", req.Host))
	}

	var headerKeys []string
	for k := range req.Header {
		headerKeys = append(headerKeys, k)
	}
	sort.Strings(headerKeys)

	for _, k := range headerKeys {
		if strings.EqualFold(k, "Host") && req.Host != "" {
			continue
		}
		for _, v := range req.Header[k] {
			if v == "" {
				// In curl, a header with a trailing semicolon sends an empty header value
				args = append(args, "-H", fmt.Sprintf("%s;", k))
			} else {
				args = append(args, "-H", fmt.Sprintf("%s: %s", k, v))
			}
		}
	}

	if req.Close && req.Header.Get("Connection") == "" {
		args = append(args, "-H", "Connection: close")
	}

	if hasBody {
		if strategy == StrategyDisk && inPayloadPath != "" {
			args = append(args, "--data-binary", "@"+inPayloadPath)
		} else {
			args = append(args, "--data-binary", "@-")
		}
	}

	if len(t.opts.ExtraArgs) > 0 {
		args = append(args, t.opts.ExtraArgs...)
	}

	if tracePath != "" {
		args = append(args, "--trace", tracePath)
	}

	args = append(args, req.URL.String())

	return args, nil
}

func sanitizePrefix(s string, maxLen int) string {
	var sb strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
			sb.WriteRune(r)
		} else {
			sb.WriteRune('_')
		}
	}
	res := strings.Trim(sb.String(), "_")
	if res == "" {
		return "none"
	}
	if len(res) > maxLen {
		res = res[:maxLen]
	}
	return strings.TrimRight(res, "_-")
}

func generateDumpBaseName(req *http.Request) string {
	ts := datez.TimeFormatTZ(time.Now())

	host := "nohost"
	if req.URL != nil && req.URL.Hostname() != "" {
		host = sanitizePrefix(req.URL.Hostname(), 24)
	}

	path := "root"
	if req.URL != nil && req.URL.Path != "" {
		p := strings.TrimPrefix(req.URL.Path, "/")
		if p != "" {
			path = sanitizePrefix(p, 24)
		}
	}

	b := make([]byte, 2)
	_, _ = rand.Read(b)
	rnd := hex.EncodeToString(b)

	return fmt.Sprintf("dump-%s-%s-%s-%s", ts, host, path, rnd)
}

func isSafeBashArg(arg string) bool {
	if arg == "" {
		return false
	}
	for _, r := range arg {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '-' || r == '_' || r == '.' || r == '/' || r == ':' || r == '=' || r == '@') {
			return false
		}
	}
	return true
}

func quoteBashArg(arg string) string {
	if arg == "" {
		return "''"
	}
	if isSafeBashArg(arg) {
		return arg
	}
	// POSIX single-quote wrapping with safe escaping for internal single quotes
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

func generateScriptContent(
	command string,
	args []string,
	hasBody bool,
	hasTrace bool,
	baseName string,
) string {
	var sb strings.Builder
	sb.WriteString("#!/bin/bash\n")
	sb.WriteString("set -e\n\n")

	needsDir := hasBody || hasTrace
	if needsDir {
		sb.WriteString("DIR=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\"\n\n")
	}

	sb.WriteString(quoteBashArg(command))

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if hasBody && arg == "--data-binary" && i+1 < len(args) {
			sb.WriteString(" \\\n  --data-binary @\"$DIR/" + baseName + ".in.payload\"")
			i++
			continue
		}
		if arg == "--trace" && i+1 < len(args) {
			if hasTrace {
				sb.WriteString(" \\\n  --trace \"$DIR/" + baseName + ".log\"")
			} else {
				sb.WriteString(" \\\n  --trace " + quoteBashArg(args[i+1]))
			}
			i++
			continue
		}
		if (arg == "-X" || arg == "-H" || arg == "--retry") && i+1 < len(args) {
			sb.WriteString(" \\\n  " + arg + " " + quoteBashArg(args[i+1]))
			i++
			continue
		}
		sb.WriteString(" \\\n  " + quoteBashArg(arg))
	}
	sb.WriteString("\n")
	return sb.String()
}

func formatExecError(command string, waitErr error, stderrStr string, tracePath string, ctxErr error) error {
	var traceInfo string
	if tracePath != "" {
		traceInfo = fmt.Sprintf(" (trace: %s)", tracePath)
	}

	stderrStr = strings.TrimSpace(stderrStr)

	if ctxErr != nil {
		if stderrStr != "" {
			return fmt.Errorf("httpexecz: %s (%w): %s (exit: %v)%s", command, ctxErr, stderrStr, waitErr, traceInfo)
		}
		return fmt.Errorf("httpexecz: %s (%w)%s: %v", command, ctxErr, traceInfo, waitErr)
	}

	if stderrStr != "" {
		return fmt.Errorf("httpexecz: %s: %s (exit: %v)%s", command, stderrStr, waitErr, traceInfo)
	}
	if waitErr != nil {
		return fmt.Errorf("httpexecz: %s failed (%v)%s", command, waitErr, traceInfo)
	}
	return fmt.Errorf("httpexecz: %s failed%s", command, traceInfo)
}

func normalizeHTTP2StatusLine(r *bufio.Reader) *bufio.Reader {
	peek, err := r.Peek(7)
	if err == nil && string(peek) == "HTTP/2 " {
		_, _ = r.Discard(7)
		return bufio.NewReader(io.MultiReader(strings.NewReader("HTTP/2.0 "), r))
	}
	return r
}

type boundedBuffer struct {
	maxBytes int
	buf      bytes.Buffer
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := b.maxBytes - b.buf.Len()
	if remaining <= 0 {
		return len(p), nil
	}
	if len(p) > remaining {
		_, _ = b.buf.Write(p[:remaining])
		b.buf.WriteString("\n... [stderr truncated]")
		return len(p), nil
	}
	return b.buf.Write(p)
}

func (b *boundedBuffer) String() string {
	return b.buf.String()
}

type fileResponseBody struct {
	body      io.ReadCloser
	file      *os.File
	closeOnce sync.Once
	closeErr  error
}

func (b *fileResponseBody) Read(p []byte) (int, error) {
	return b.body.Read(p)
}

func (b *fileResponseBody) Close() error {
	b.closeOnce.Do(func() {
		var errs []string
		if err := b.body.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("body close: %v", err))
		}
		if err := b.file.Close(); err != nil {
			errs = append(errs, fmt.Sprintf("file close: %v", err))
		}
		if len(errs) > 0 {
			b.closeErr = fmt.Errorf("httpexecz: failed to close response: %s", strings.Join(errs, "; "))
		}
	})
	return b.closeErr
}
