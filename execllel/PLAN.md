# Plannedllel: Design & Implementation Plan

## 1. Implementation Target & Module Location

All work for this feature will be implemented in:
**`execllel/plannedllel/`**

- **Go Package:** `package plannedllel`
- **Module Import Path:** `github.com/infinity6-ai/gox/execllel/plannedllel`
- **Underlying Dependency:** `github.com/infinity6-ai/gox/execllel/execllel` (100% UNTOUCHED)

---

## 2. Architectural Principles

**Plannedllel** is a declarative DAG (Directed Acyclic Graph) process orchestration engine layered on top of **`execllel`**.

### Zero-Touch Architecture for `execllel`
- **`execllel` remains 100% UNTOUCHED:**
  - Zero modifications to `execllel.Command`, `execllel.Execllel`, or `execllel.JobStatus`.
  - Serves strictly as the rock-solid, low-level execution engine (handling OS processes, process groups, timeouts, SIGTERM/SIGKILL, streaming I/O, and concurrency semaphore).
- **`execllel/plannedllel/` handles all DAG logic & state:**
  - Manages dependency resolution, default chaining rules, cycle detection, and DAG scheduling.
  - Defines its own `plannedllel.Command`, `plannedllel.Plan`, `plannedllel.Status`, and `plannedllel.Result`.
  - Dispatches tasks to `execllel.Execllel` only when their dependencies have completed, eliminating semaphore deadlock risks.

---

## 3. Plan, Command, & Result Models

Located in `execllel/plannedllel/plannedllel.go`:

```go
package plannedllel

import (
    "context"
    "time"

    "github.com/infinity6-ai/gox/execllel/execllel"
)

// Command pairs an execllel.Command with its DAG execution dependencies.
type Command struct {
    Command      execllel.Command `json:"command"`
    Dependencies []string         `json:"dependencies,omitempty"`
}

// Plan defines a batch of planned commands with DAG dependencies, concurrency, and environment settings.
type Plan struct {
    Name           string                                `json:"name,omitempty"`
    MaxConcurrency int                                   `json:"max_concurrency,omitempty"`
    BaseDir        string                                `json:"base_dir,omitempty"`
    Env            []string                              `json:"env,omitempty"`
    BeforeProcess  func(cmd *Command)                    `json:"-"`
    AfterProcess   func(res *Result)                     `json:"-"`
    Commands       []Command                             `json:"commands"`

    // Results is populated upon return of Run().
    Results        []Result                              `json:"results,omitempty"`
}

// Status describes the execution state of a planned command.
type Status string

const (
    StatusPending   Status = "pending"
    StatusRunning   Status = "running"
    StatusCompleted Status = "completed"
    StatusFailed    Status = "failed"
    StatusStopped   Status = "stopped"
    StatusKilled    Status = "killed"
    StatusSkipped   Status = "skipped" // Handled purely in plannedllel
)

// Result captures the outcome of a planned command execution.
type Result struct {
    Command    *Command   `json:"command"`
    Status     Status     `json:"status"`
    ExitCode   *int       `json:"exit_code,omitempty"`
    ErrMessage string     `json:"err_message,omitempty"`
    Err        error      `json:"-"`
    StartTime  *time.Time `json:"start_time,omitempty"`
    EndTime    *time.Time `json:"end_time,omitempty"`
}

// Run executes the plan to completion, blocking until all tasks finish or are cancelled.
// It populates plan.Results and returns the first encountered unignored execution or DAG error.
func Run(ctx context.Context, plan *Plan) error
```

### Purpose of Lifecycle Hooks:
- **`BeforeProcess func(cmd *Command)`**:
  - Invoked right before `cmd.Command` is pushed to `execllel.Execllel`.
  - Allows callers to:
    - Dynamically attach custom `Stdout` / `Stderr` writers (e.g. prefixing logs with `[cmd-id]`).
    - Modify `cmd.Command.Dir` or append dynamic environment variables (`cmd.Command.Env`).
    - Inspect dependencies or inject credentials at runtime.
- **`AfterProcess func(res *Result)`**:
  - Invoked immediately after a command finishes execution (or is skipped/failed).
  - Since `res.Command` is a pointer to the original `*Command`, callers have direct access to all command configuration, outputs, exit code, and timings.
  - Allows callers to:
    - Close writers/files opened in `BeforeProcess`.
    - Log completion status and duration in real time without waiting for the full plan to complete.
    - Send notifications or stream progress events.

---

## 4. Dependency Resolution Rules

1. **Default Sequential Chaining (Omitted / Nil Dependencies)**:
   - If `Dependencies` is `nil` (or omitted from JSON):
     - For the first command in the slice (`index == 0`): It has **no dependencies** and runs immediately.
     - For any subsequent command (`index > 0`): It automatically depends on the preceding command's ID (`commands[index - 1].Command.ID`).
2. **Explicit Root / Independent Marker (`["-"]`)**:
   - If `Dependencies` is `[]string{"-"}`:
     - The command declares that it has **no dependencies** on any other command.
     - Scheduled as an independent entry node of the DAG and starts immediately at the beginning (subject to `MaxConcurrency`).
3. **Explicit Named Dependencies**:
   - If `Dependencies` contains explicit command IDs (e.g., `[]string{"compile", "codegen"}`):
     - The command depends strictly on those specified tasks.
     - Executes only after all listed dependencies reach `StatusCompleted`.
4. **Empty Slice (`[]string{}`)**:
   - Treated the same as `["-"]` (no dependencies) for compatibility with JSON parsers.

---

## 5. Execution Semantics & Zero Changes to `execllel`

### How `plannedllel.Run` Executes:
1. **DAG Preprocessing & Validation:**
   - Normalizes IDs (`"0"`, `"1"`, ... if `cmd.Command.ID == ""`).
   - Resolves all implicit dependencies (rule 1, 2, 3, 4).
   - Validates uniqueness, missing references, self-dependencies, and cycles.
2. **Environment & BaseDir Cascading:**
   - If `plan.BaseDir != ""` and `cmd.Command.Dir == ""`, sets `cmd.Command.Dir = plan.BaseDir`.
   - If `len(plan.Env) > 0`, prepends `plan.Env` to `cmd.Command.Env`.
3. **Execution Pool:**
   - Creates `pool := execllel.New(ctx, execllel.Options{MaxConcurrency: plan.MaxConcurrency})`.
   - Ensures pool cleanup via `defer pool.Close()`.
4. **DAG Scheduling Loop:**
   - Ready tasks (whose dependencies are all `StatusCompleted`) invoke `plan.BeforeProcess(&cmd)` (if defined) and are then dispatched via `pool.Push(cmd.Command)`.
   - Once a task finishes (or is skipped/failed), `plan.AfterProcess(&res)` is invoked (if defined).
   - Downstream dependents are notified immediately via Go channels.
5. **Cascading Failure & Skips:**
   - If a dependency fails (`StatusFailed`) and `cmd.Command.IgnoreError` is `false`:
     - Downstream dependent tasks are **never pushed to `execllel`**.
     - Their results are recorded as `StatusSkipped` with an explanatory error.
6. **Completion & Cleanup:**
   - Blocks until all commands in the plan reach a terminal state (`StatusCompleted`, `StatusFailed`, `StatusSkipped`, `StatusStopped`).
   - Populates `plan.Results` in the original slice order.
   - Returns the first encountered unignored error (if any).

---

## 6. DAG Preprocessing & Validation

Before launching any processes, `plannedllel` validates the graph:
1. **ID Normalization**:
   - Generates deterministic IDs (`"0"`, `"1"`, ...) for commands where `cmd.Command.ID == ""`.
2. **ID Uniqueness**:
   - Verifies all command IDs are distinct (`ErrDuplicateCommandID`).
3. **Reference Integrity**:
   - Verifies that all IDs listed in `Dependencies` exist in the command slice (`ErrDependencyNotFound`).
4. **Self-Dependency Check**:
   - Rejects self-referential commands (`ErrSelfDependency`).
5. **Cycle Detection**:
   - Runs topological sort (Kahn's algorithm).
   - Detects cycles and returns `ErrCircularDependency` with the exact cycle path (e.g. `A -> B -> C -> A`).

---

## 7. Package Layout in Monorepo

```
execllel/
├── cmdexecllel/                      # CLI root commands
├── execllel/                         # Core low-level process execution pool (UNTOUCHED)
│   ├── execllel.go                   # Process pool & concurrency management
│   ├── execllel_job.go               # Job handle & lifecycle
│   └── execllel_unit_test.go
├── plannedllel/                      # IMPLEMENTATION TARGET
│   ├── plannedllel.go                 # Plan, Command, Result, Run(), BeforeProcess
│   ├── plannedllel_dag.go             # Dependency resolution, DAG validation, cycle detection
│   ├── plannedllel_unit_test.go       # Unit tests for Run(), BeforeProcess, lifecycle
│   └── plannedllel_dag_unit_test.go   # Unit tests for DAG resolution & cycle detection
└── internal/cmd/run/                 # CLI 'run' command powered by plannedllel.Run()
```

---

## 8. Implementation Roadmap

1. **Phase 1: DAG Resolution & Validation (`execllel/plannedllel/plannedllel_dag.go`)**
   - Implement `Command`, `Status`, `Result`, and validation errors.
   - Implement dependency expansion rule: `index == 0` (none), `index > 0` (prev), `["-"]` (none), explicit IDs.
   - Implement cycle detection and validation errors (`ErrCircularDependency`, `ErrDependencyNotFound`, `ErrDuplicateCommandID`).
   - Unit tests covering all graph scenarios in `execllel/plannedllel/plannedllel_dag_unit_test.go`.

2. **Phase 2: Execution Engine (`execllel/plannedllel/plannedllel.go`)**
   - Implement `Plan` struct and `Run(ctx context.Context, plan *Plan) error`.
   - Implement `BeforeProcess func(cmd *Command)` invocation before dispatching to `execllel`.
   - Dispatch ready tasks, track completion channels, cascade skips on dependency failure.
   - Unit tests in `execllel/plannedllel/plannedllel_unit_test.go` covering linear chains, independent parallel roots (`["-"]`), diamond DAGs, `BeforeProcess` customization, and failure cascades.

3. **Phase 3: CLI Integration & Verification**
   - Update `internal/cmd/run` to use `plannedllel.Run()`.
   - Run monorepo test suites (`./comp.sh execllel test` and `./build.sh test`).
