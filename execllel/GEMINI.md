# execllel Project Instructions

This is the Go project providing a library and CLI to execute processes (`exec`) in parallel (Go module: `execllel`).

---

## Architecture & Module Standards

- **Zero `i6dev` Dependency:** All build, test, and lifecycle tasks must use standard Go tooling, standard system utilities, and `./build.sh`. Any dependency on `i6dev` is strictly avoided.
- **Parallel Process Execution:** Core library and CLI functionality focus on running processes concurrently with robust process management:
  - Context cancellation and timeout propagation (`context.Context`).
  - Worker pool or concurrency limiting for parallel executions.
  - Streaming and buffering of stdout/stderr per process without interleaving corruption.
  - Aggregation of exit codes, execution durations, and process errors.
- **Minimal Dependencies:** Rely on the Go standard library (`os/exec`, `context`, `sync`, etc.) and established CLI/testing tools (`github.com/spf13/cobra`, `github.com/stretchr/testify`).

---

## Build & Development (`build.sh`)

Standard development tasks are executed via `./build.sh` (pure Bash and Go, without `i6dev`):

- **Run CLI:**
  ```bash
  ./build.sh run [args...]
  ```
- **Run Tests:**
  ```bash
  ./build.sh test
  ```
- **Format Code:**
  ```bash
  ./build.sh fmt
  ```
- **Update Dependencies & Generate:**
  ```bash
  ./build.sh update
  ```
- **Build Binary:**
  ```bash
  ./build.sh build
  ```
- **Check Version:**
  ```bash
  ./build.sh version
  ```
- **Increment Version (patch):**
  ```bash
  ./build.sh version-inc
  ```

---

## File Naming Conventions

Go file names within any package directory must strictly follow one of two forms:
- **Single file in package/directory:** `mod1/mod1.go` (and unit test `mod1/mod1_unit_test.go`).
- **Multiple files in package/directory:** Every file must be prefixed with the package/directory name: `mod1/mod1_[name1].go`, `mod1/mod1_[name2].go`, etc. (and unit tests `mod1/mod1_[name1]_unit_test.go`). Never use un-prefixed names like `mod1/[name1].go` when multiple files exist in a package.

---

## Testing Conventions

We use `github.com/stretchr/testify` for our testing assertions. When writing tests, prefer `require` over `assert` to ensure that tests fail immediately on the first assertion failure, preventing subsequent dependent assertions from running.

### Test Naming Pattern

All test functions should follow the pattern `Test[Type][Scenario]`. The `[Type]` segment categorizes the test based on its dependencies and execution environment:

- **Unit**: Pure unit tests with no external dependencies.
- **Remote**: Tests that require external resources or cloud services (e.g., APIs, databases). Avoid running them if not needed.
- **Manual**: Tests that are intended to be run manually only, often for complex scenarios or integration with systems not suitable for automated CI.

We do not mix different test types within the same test file. Test file names should reflect the type of tests they contain, using the pattern `[testfilename]_[type]_test.go`.

### Explicit Scenario Sub-Tests

To achieve clear test isolation, direct IDE navigation to failing test data, and maintain code reusability, we employ an "Explicit Scenario Sub-Test" pattern instead of traditional table-driven tests.

This pattern involves:
1. A main `Test[Type][Scenario]` function.
2. A local `check` helper function (often a closure) containing common test logic and assertions.
3. A `testScenario` struct (defined within the test function) to encapsulate all input and expected output data for a single test case.
4. Explicit `t.Run` calls for each scenario, passing an instantiated `testScenario` struct directly to the `check` helper.

```go
func TestUnitMyFunction(t *testing.T) {
    type testScenario struct {
        input  string
        want   string
        errMsg string
    }

    check := func(t *testing.T, s testScenario) {
        t.Helper()
        got, err := MyFunction(s.input)
        if s.errMsg != "" {
            require.Error(t, err)
            require.Contains(t, err.Error(), s.errMsg)
            return
        }
        require.NoError(t, err)
        require.Equal(t, s.want, got)
    }

    t.Run("Valid input returns expected output", func(t *testing.T) {
        check(t, testScenario{
            input: "hello",
            want:  "HELLO",
        })
    })

    t.Run("Empty input returns error", func(t *testing.T) {
        check(t, testScenario{
            input:  "",
            errMsg: "input cannot be empty",
        })
    })
}
```

---

## Error Handling Conventions

When handling errors, every `err != nil` return must be encapsulated using `fmt.Errorf("...: %w", err)` to provide context as errors propagate up the call stack.

---

## Git Operations

- **No Automatic Git Mutations:** Do not add (`git add`), commit (`git commit`), or push (`git push`) changes to git unless explicitly requested by the user.

---

### Running Tests

To run Unit and Remote tests:
```bash
./build.sh test
```
Or directly:
```bash
go test -timeout 10s -run '^(TestUnit.*|TestRemote.*)$' ./...
```
