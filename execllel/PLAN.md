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
  - Defines its own `plannedllel.Command`, `plannedllel.Status`, and `plannedllel.Result`.
  - Dispatches tasks to `execllel.Execllel` only when their dependencies have completed, eliminating semaphore deadlock risks.

---

## 3. Command Definition & Explicit Composition

Located in `execllel/plannedllel/plannedllel.go`:

```go
package plannedllel

import (
    "time"

    "github.com/infinity6-ai/gox/execllel/execllel"
)

// Command pairs an execllel.Command with its DAG execution dependencies.
type Command struct {
    Command      execllel.Command `json:"command"`
    Dependencies []string         `json:"dependencies,omitempty"`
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
    Command    Command    `json:"command"`
    Status     Status     `json:"status"`
    ExitCode   *int       `json:"exit_code,omitempty"`
    ErrMessage string     `json:"err_message,omitempty"`
    StartTime  *time.Time `json:"start_time,omitempty"`
    EndTime    *time.Time `json:"end_time,omitempty"`
}
```

### Advantages of Explicit Non-Embedded Composition:
1. **Explicit, Unambiguous Syntax:**
   ```go
   plannedllel.Command{
       Command: execllel.Command{
           ID:  "build",
           Cmd: []string{"go", "build", "./..."},
       },
       Dependencies: []string{"codegen"},
   }
   ```
2. **Clear Boundaries:** No field promotion ambiguity or collisions between `plannedllel` and `execllel`.
3. **Clean Serialization:** Direct 1-to-1 representation in JSON/YAML.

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

### How `plannedllel` Uses `execllel`:
1. `plannedllel` initializes an underlying `pool := execllel.New(ctx, opts)`.
2. Ready commands (those with all dependencies satisfied) are dispatched to the pool via `pool.Push(cmd.Command)`.
3. `plannedllel` waits for the returned `*execllel.Job` handle:
   - On successful exit: maps `execllel.CommandResult` to `plannedllel.Result` with `StatusCompleted`.
   - On error: maps to `StatusFailed`.
4. **Skipped Commands:**
   - If a dependency fails and `IgnoreError` is `false`:
     - Downstream dependent commands are **never submitted to `execllel`**.
     - `plannedllel` creates their `Result` directly with `Status = StatusSkipped` and `ErrMessage = "skipped due to failed dependency: <depID>"`.
5. **No Semaphore Deadlock:**
   - Because commands are only submitted to `execllel.Push()` once their dependencies have completed, concurrency slots in `execllel` are never held by idle or waiting tasks.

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
│   ├── plannedllel.go                 # Plannedllel runner, Options, Execute
│   ├── plannedllel_dag.go             # Dependency resolution, DAG validation, cycle detection
│   ├── plannedllel_unit_test.go       # Unit tests for execution & lifecycle
│   └── plannedllel_dag_unit_test.go   # Unit tests for DAG resolution & cycle detection
└── internal/cmd/run/                 # CLI 'run' command
```

### Conventions Followed in `execllel/plannedllel/`:
- **File Prefixing:** In directories with multiple Go files, every file is prefixed with the directory name: `plannedllel.go`, `plannedllel_dag.go`, `plannedllel_unit_test.go`, `plannedllel_dag_unit_test.go`.
- **Testing:** `github.com/stretchr/testify` with `require`, explicit scenario sub-test pattern (`TestUnit...`), and dedicated test scenario structs.
- **Error Handling:** Every error is wrapped via `fmt.Errorf("...: %w", err)`.

---

## 8. Implementation Roadmap

1. **Phase 1: DAG Resolution & Validation (`execllel/plannedllel/plannedllel_dag.go`)**
   - Implement `Command`, `Status`, `Result`.
   - Implement dependency expansion rule: `index == 0` (none), `index > 0` (prev), `["-"]` (none), explicit IDs.
   - Implement cycle detection and validation errors (`ErrCircularDependency`, `ErrDependencyNotFound`, `ErrDuplicateCommandID`).
   - Unit tests covering all graph scenarios in `execllel/plannedllel/plannedllel_dag_unit_test.go`.

2. **Phase 2: Execution Engine (`execllel/plannedllel/plannedllel.go`)**
   - Implement `Plannedllel` coordinator using `execllel.Execllel`.
   - Dispatch ready tasks, track completion channels, cascade skips on dependency failure.
   - Unit tests in `execllel/plannedllel/plannedllel_unit_test.go` covering linear chains, independent parallel roots (`["-"]`), diamond DAGs, and failure cascades.

3. **Phase 3: CLI Integration & Verification**
   - Integrate with CLI or provide declarative JSON execution.
   - Run monorepo test suites (`./comp.sh execllel test` and `./build.sh test`).
