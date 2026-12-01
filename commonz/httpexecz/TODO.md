# httpexecz Implementation TODO

Action items derived from the architectural and code review of `commonz/httpexecz/httpexecz.go`.

---

## 1. Critical Bugs & Correctness

- [ ] **Fix Silent Method Mutation on GET with Body:**
  - Passing `--data-binary` (or `-d`) causes `curl` to automatically default the method to `POST`.
  - When `req.Method == http.MethodGet` and `hasBody == true`, explicitly append `-X GET` to command arguments.
- [ ] **Fix Deadlock on Early `resp.Body.Close()`:**
  - `responseBody.Close()` currently calls `b.cmd.Wait()` before `b.cancel()`.
  - For long-running streams (SSE, chunked data), `cmd.Wait()` blocks indefinitely.
  - Call `b.cancel()` *before* waiting on `b.cmd.Wait()`.
- [ ] **Ignore Expected Exit Codes on Early Response Close:**
  - Closing `resp.Body` before reaching EOF triggers `CURLE_WRITE_ERROR` (exit code `23`) or `SIGPIPE` in `curl`.
  - In `responseBody.Close()`, check if close was intentional and suppress exit code 23 / `broken pipe` errors.
- [ ] **Comply with `os/exec.Cmd.StdoutPipe` Contract:**
  - Do not manually call `stdout.Close()` before `cmd.Wait()`; `cmd.Wait()` automatically closes the pipe after process exit.
- [ ] **Preserve Context Errors in Error Chain:**
  - Check `ctx.Err()` when a process fails or exits non-zero.
  - Wrap `ctx.Err()` so callers can inspect `errors.Is(err, context.Canceled)` or `errors.Is(err, context.DeadlineExceeded)`.
- [ ] **Fix `cancel()` Ordering on `http.ReadResponse` Error:**
  - In `RoundTrip()`, if `http.ReadResponse` fails, call `cancel()` before calling `cmd.Wait()`.

---

## 2. Concurrency & Resource Management

- [ ] **Prevent Goroutine & Pipe Leaks on `cmd.Start()` Failure:**
  - Currently, the stdin pipe copying goroutine is launched *before* `cmd.Start()`.
  - Move the goroutine start to *after* `cmd.Start()` succeeds.
  - If `cmd.Start()` fails, synchronously close `stdoutPipe`, `stdinPipe`, and `payloadWriter`.
- [ ] **Prevent Zombie / Defunct Child Processes:**
  - If callers omit `resp.Body.Close()`, child processes remain defunct in the OS process table until context cancellation or parent process exit.
  - Add `runtime.SetFinalizer(resp.Body, ...)` on `responseBody` to invoke `Close()` if garbage collected.
- [ ] **Cap Stderr Buffer (`safeBuffer`):**
  - Limit memory retention in `safeBuffer` (e.g., max 64KB with head/tail retention) to prevent memory exhaustion when commands emit verbose diagnostic stderr.

---

## 3. HTTP Protocol & Standards Compliance

- [ ] **Send `Content-Length: 0` on Bodyless POST/PUT/PATCH:**
  - When `hasBody == false` and the method is `POST`, `PUT`, or `PATCH`, add `-H "Content-Length: 0"` to avoid `411 Length Required` errors from strict HTTP/1.1 endpoints.
- [ ] **Fix Empty Header Handling:**
  - In `curl`, `-H "HeaderName:"` deletes/suppresses the header.
  - When an HTTP header key has an empty value (`""`), format as `-H "HeaderName;"` to force transmission of an empty header.
- [ ] **Support HTTP/2 Status Line Normalization:**
  - When `DisableHTTP11: true`, `curl` negotiates HTTP/2 and returns `HTTP/2 <status>` which `http.ReadResponse` rejects.
  - Implement a status-line rewriter/normalizer reader to translate `HTTP/2` to `HTTP/1.1` before passing the stream to `http.ReadResponse`.

---

## 4. Shell Script Generation & Security

- [ ] **Harden Shell Argument Quoting (`quoteBashArg`):**
  - Replace double-quote escaping with POSIX-standard single-quote wrapping (`'arg'` with `'\''` escaping) to eliminate risks from `!`, `$`, and shell history expansion.
- [ ] **Protect Sensitive Headers from `/proc/<pid>/cmdline` Inspection:**
  - Evaluate passing sensitive headers (`Authorization`, `Cookie`) via curl `--config -` or temporary configuration files to prevent exposure in multi-tenant environments.

---

## 5. API & Configuration Refinement

- [ ] **Align `Options.Timeout` with Documentation:**
  - Docstring states: *"Timeout specifies an optional process execution timeout if the request context has no deadline."*
  - Update `RoundTrip` to inspect `_, hasDeadline := ctx.Deadline()` before applying `t.opts.Timeout`.
