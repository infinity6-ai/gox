package httpexecz

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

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
