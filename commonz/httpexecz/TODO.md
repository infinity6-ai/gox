# httpexecz Implementation Status & TODO

Action items derived from the architectural and code review of `commonz/httpexecz/httpexecz.go` and implemented in the new architecture.

---

## 1. Critical Bugs & Correctness

- [x] **Fix Silent Method Mutation on GET with Body:**
  - In `buildArgs()`, when `req.Method == http.MethodGet` and `hasBody == true`, `-X GET` is explicitly appended so curl does not convert the request to `POST`.
- [x] **Fix Deadlock & Pipe Leaks on Early `resp.Body.Close()`:**
  - Resolved architecturally: processes execute synchronously to completion (`cmd.Run()`) during `RoundTrip()`. `resp.Body` is backed by in-memory buffer or a closed response file on disk, eliminating all pipe deadlocks on early close.
- [x] **Ignore Expected Exit Codes on Early Response Close:**
  - Process lifecycle is decoupled from `resp.Body` read lifecycle. Early close of `resp.Body` never triggers `CURLE_WRITE_ERROR` (code 23) or `SIGPIPE`.
- [x] **Comply with `os/exec.Cmd.StdoutPipe` Contract:**
  - Direct file/buffer output (`cmd.Stdout = outFile` or `cmd.Stdout = &stdoutBuf`) eliminates `StdoutPipe` and any violation of its lifecycle contract.
- [x] **Preserve Context Errors in Error Chain:**
  - `formatExecError()` inspects `ctx.Err()` and wraps it (`%w`), preserving `context.Canceled` and `context.DeadlineExceeded` for `errors.Is`.
- [x] **Raw Wire Framing for Chunked Encoding (`--raw`):**
  - Added `--raw` flag to curl arguments so curl passes chunk framing through without stripping it, enabling `http.ReadResponse` to parse chunked transfer encoding cleanly.

---

## 2. Concurrency & Resource Management

- [x] **Prevent Goroutine & Pipe Leaks:**
  - Synchronous execution with `bytes.NewReader(reqBody)` or `--data-binary @in.payload` completely eliminates background copy goroutines and stdin pipe leaks.
- [x] **Prevent Zombie / Defunct Child Processes:**
  - Subprocess is reaped synchronously via `cmd.Run()` before `RoundTrip` returns. `runtime.SetFinalizer` is attached to `fileResponseBody` to close OS file descriptors if callers omit `Close()`.
- [x] **Cap Stderr Buffer (`boundedBuffer`):**
  - Implemented `boundedBuffer` with 64KB maximum capacity to prevent unbounded memory retention on verbose diagnostic output.

---

## 3. HTTP Protocol & Standards Compliance

- [x] **Send `Content-Length: 0` on Bodyless POST/PUT/PATCH:**
  - Automatically appends `-H "Content-Length: 0"` for bodyless `POST`, `PUT`, and `PATCH` requests to avoid `411 Length Required` errors.
- [x] **Fix Empty Header Handling:**
  - Empty header values format with trailing semicolon (`-H "Header;"`) per curl syntax to transmit empty headers instead of deleting them.
- [x] **Support HTTP/2 Status Line Normalization:**
  - Implemented `normalizeHTTP2StatusLine()` which rewrites `HTTP/2 ` to `HTTP/2.0 `, allowing standard `http.ReadResponse` to parse HTTP/2 status lines when `DisableHTTP11: true`.

---

## 4. Shell Script Generation & Security

- [x] **Harden Shell Argument Quoting (`quoteBashArg`):**
  - Replaced double-quote escaping with POSIX single-quote wrapping (`'arg'` with `'\''` escaping) and safe unquoted alphanumeric preservation.
- [ ] **Protect Sensitive Headers from `/proc/<pid>/cmdline` Inspection:**
  - Future improvement: Support routing sensitive headers (`Authorization`, `Cookie`) via curl `--config -` or secure temporary config files for shared multi-tenant hosts.

---

## 5. Dual Execution Strategy & Artifact Generation

- [x] **Memory Strategy (Default):**
  - Purely in-memory execution for maximum performance and zero disk footprint when no dump is requested.
- [x] **Disk Strategy (Directory Dump):**
  - Configured via `DumpDir: "<dir>"` or `StrategyDisk`. Generates matching debug artifacts:
    - `<baseName>.sh`: runnable bash script reproducing the request with `$DIR` references.
    - `<baseName>.in.payload`: raw request body (if body was present).
    - `<baseName>.out.payload`: raw HTTP wire response (status line, headers, and body).
    - `<baseName>.log`: wire trace log (if `DumpTrace: true` or `Trace` is set).
- [x] **Align `Options.Timeout` with Documentation:**
  - Context deadline check ensures `Timeout` only sets fallback timeout when the request context has no existing deadline.
