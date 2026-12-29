# Flowz Go Project

This is an open-source Go project providing pipes, tasks, and multiprocessing orchestration in Golang with strong types.

## Testing Conventions

We use `github.com/stretchr/testify` for our testing assertions. When writing tests, prefer `require` over `assert` to ensure that tests fail immediately on the first assertion failure, preventing subsequent dependent assertions from running.

### Test Naming Pattern

All test functions should follow the pattern `Test[Type][Scenario]`. The `[Type]` segment categorizes the test based on its dependencies and execution environment:

-   **Unit**: Pure unit tests with no external dependencies.
-   **Web**: Tests that require a browser execution environment (e.g., Chrome/Chromium).
-   **Remote**: Tests that require external resources or cloud services (e.g., APIs, databases). Avoid running them if you do not need them.
-   **Manual**: Tests that are intended to be run manually only, often for complex scenarios or integration with systems not suitable for automated CI.

We do not mix different test types within the same test file. Test file names should reflect the type of tests they contain, using the pattern `[testfilename]_[type]_test.go`.

### Explicit Scenario Sub-Tests

To achieve clear test isolation, direct IDE navigation to failing test data, and maintain code reusability, we employ an "Explicit Scenario Sub-Test" pattern instead of traditional table-driven tests.

This pattern involves:
1.  A main `Test[Type][Scenario]` function.
2.  A local `check` helper function (often a closure) containing the common test logic and assertions.
3.  A `testScenario` struct (defined within the test function) to encapsulate all input and expected output data for a single test case.
4.  Explicit `t.Run` calls for each scenario, passing an instantiated `testScenario` struct directly to the `check` helper.

### Options & API Conventions

Always pass options as a direct struct argument: `opts Options` (never varargs like `...Option` or `...Options`). The `Options` type must be a concrete struct containing all necessary configuration fields.

### No Redundant Aliases or Overloads

Never introduce redundant function aliases, convenience overloads, or type-converting wrapper functions (e.g. providing both `New` and a verb alias, or adding type-specialized wrappers like `*FromStat` or format-converting wrappers like `Bytes`). Every stage or transform package must expose exactly one canonical entry point (e.g. `New`). Stream composition and type adaptation must be accomplished by composing standard pipeline stages (such as `flowztkmap.Map`) rather than expanding the API surface area.

### Task & File Naming Conventions

Every task, stage, or transform must be implemented in its own isolated file following the `[package]_[task].go` naming pattern (e.g. `flowztkkeygroupmem_reduce.go`, `flowztktopn_topn.go`, `flowztkio_lines.go`).
Each task file must have a corresponding test file matching `[package]_[task]_[type]_test.go` (e.g. `flowztkkeygroupmem_reduce_unit_test.go`).
Never bundle multiple task implementations or unrelated transforms into a single monolithic package file.

### Error Handling Conventions

When handling errors, every `err := ... if (err != nil) return err` must be encapsulated using `fmt.Errorf`. This ensures that errors provide more context as they propagate up the call stack, making debugging easier.

### Running Tests

Always enforce a timeout (e.g. `-timeout 30s`) when executing tests. Because concurrent streaming pipelines, channel buffers, and scheduling loops can run into deadlocks if synchronization invariants fail, the `-timeout` flag prevents test suites from hanging indefinitely. Upon timeout expiration, the Go runtime automatically prints a full goroutine stack dump of all active threads, pinpointing the exact line and synchronization primitive causing the stall.

To run Unit, Web, and Remote tests with deadlock protection and race detection, use:

```bash
go test -timeout 30s -race -run '^(TestUnit.*|TestWeb.*|TestRemote.*)$' ./...
```
