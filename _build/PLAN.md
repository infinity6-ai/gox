# Build V2 Architecture Plan: `_build` with `execllel`

This document outlines the architectural plan for implementing `buildv2.sh` and the `_build` pattern in the `gox` monorepo using `execllel`.

---

## 1. Motivation & Background

Currently, repository automation in `gox` is handled via `build.sh` and `comp.sh`. These scripts iterate sequentially through all 12 monorepo components (`versionz`, `commonz`, `godev`, `cryptz`, `schemaz`, `httpz`, `routez`, `fsz`, `msgz`, `storez`, `bqz`, `brwjsz`) using shell loops:

```bash
cmd_comps_list | while read _k; do
  ./comp.sh "$_k" "$@"
done
```

### Limitations of Current Workflow:
1. **Sequential Execution:** Tasks that could run concurrently (e.g. `test`, `fmt`, `clean`, `codegen`) execute serially across 12 modules, causing long turnaround times.
2. **Coarse-Grained Tooling:** Running tests or updates often requires running everything or writing one-off bash commands.
3. **Platform Differences:** Heavy reliance on Unix-specific shell idioms (`sed -i`, `find`, `mktemp`, bash traps).
4. **No Unified CLI UX:** Lack of structured flags, self-documenting `--help` menus, and task dependency resolution.

### Goals of `_build` (V2):
- **Go-Native & Portable:** Pure Go build runner using standard toolchains and `github.com/infinity6-ai/execllel`.
- **Topological DAG:** Automatic task dependencies that respect the true inter-module dependency tree.
- **Concurrent by Default:** Parallel execution of independent tasks with clean, thread-safe, prefixed log streaming (`id:test:commonz`, `id:test:httpz`).
- **Granular CLI:** Full Cobra CLI supporting both repo-wide commands (`./buildv2.sh test`) and targeted component subcommands (`./buildv2.sh comp commonz test`).
- **Readability First (Must-Idiom):** Maximize code clarity and eliminate repetitive boilerplate by using `must` methods throughout:
  - Void pipelines (`hub.PipeV`) which automatically recover panics and convert them to pipeline errors.
  - Command execution via `r.Cmd(...).MustWait()` and `r.MustRun(...)`.
  - Utility helpers from `github.com/infinity6-ai/execllel/must` (`must.Must`, `must.Must1`).
  - Top-level panic catching and clean exits via `defer execllel.CatchAndExit()`.

---

## 2. Monorepo Component Topology

Analysis of `go.mod` across all 12 modules reveals the true Directed Acyclic Graph (DAG):

```
                        versionz
                           │
                        commonz
      ┌─────────┬──────────┼──────────┬─────────┐
      ▼         ▼          ▼          ▼         ▼
    godev     cryptz    schemaz     httpz      fsz
                │          │          │         ├───┬───────┐
                ▼          │          ▼         ▼   ▼       ▼
              storez       │        routez     msgz bqz  brwjsz (also -> httpz)
                           │          ▲
                           └──────────┘
```

### Component Definition Table:

| Component | Direct Internal Dependencies |
| :--- | :--- |
| `versionz` | _(none)_ |
| `commonz`  | `versionz` |
| `godev`    | `commonz`, `versionz` |
| `cryptz`   | `commonz`, `versionz` |
| `schemaz`  | `commonz`, `versionz` |
| `httpz`    | `commonz`, `versionz` |
| `routez`   | `commonz`, `httpz`, `schemaz`, `versionz` |
| `fsz`      | `commonz`, `versionz` |
| `msgz`      | `commonz`, `fsz`, `versionz` |
| `storez`   | `commonz`, `cryptz`, `versionz` |
| `bqz`      | `commonz`, `fsz`, `versionz` |
| `brwjsz`   | `commonz`, `httpz`, `versionz` |

---

## 3. Task Lifecycle & Dependency Model

### A. Intrinsic Component Task Flow

For any individual component:
```
clean
  │
  ├──────────────────┐
  ▼                  ▼
tidy               lint
  │                  │
  └────────┬─────────┘
           ▼
        codegen
           │
       [update] (meta-target: tidy -> codegen)
           │
           ├────────────────────────┬────────────────────────┬────────────────────────┐
           ▼                        ▼                        ▼                        ▼
      [test-unit]              [test-web]              [test-script]            [test-remote] (ISOLATED)
           │                        │                        │
           └────────────────────────┼────────────────────────┘
                                    ▼
                                  [test] (standard test aggregate)
```

1. **`clean`**: Recursively removes any directory named `target` (matching legacy `find -name target | xargs rm -rf`), preserving `bin` and all other directories.
2. **`tidy`**: Runs `go mod tidy` for the module.
3. **`lint`**: Runs `go vet ./...` (and optionally linter tools).
4. **`codegen`**: Runs `go generate ./...`.
5. **`update`**: Composite pipeline orchestrating `tidy` and `codegen`.
6. **Testing Targets**:
   - **`test-unit`**: Pure unit tests with zero external dependencies (`go test -run '^TestUnit.*$' ./...`).
   - **`test-web`**: Tests requiring a headless browser / web environment (`go test -run '^TestWeb.*$' ./...`).
   - **`test-script`**: Component integration CLI shell tests (`./cmd_unit_test.sh all` in `cryptz` and `brwjsz`).
   - **`test`**: Standard composite test target that aggregates `test-unit`, `test-web`, and `test-script` (if present).
   - **`test-remote`** (**STRICTLY ISOLATED**): Runs remote cloud / API tests (`go test -run '^TestRemote.*$' ./...`).
     - **Critical Rule:** `test-remote` is **never** a dependency of `test`, `update`, `all`, or any other pipeline.
     - It can **only** be executed when explicitly called directly by the user (`./buildv2.sh test-remote` or `./buildv2.sh comp <name> test-remote`).

### B. Inter-Component Dependency Wiring

When performing tasks on a downstream component:
- **`comp <X> update`** depends on the `update` targets of its prerequisite components.
  - *Example:* `comp commonz update` triggers `comp versionz update` first.
  - *Example:* `comp storez update` triggers `comp cryptz update` and `comp commonz update` (which triggers `versionz`). Independent branches run concurrently.
- **`comp <X> test`** depends on `comp <X> update`.
  - It guarantees all upstream modules are generated and tidied before testing `<X>`.
  - **Crucial Rule:** It does **not** execute tests for upstream modules (e.g. `comp commonz test` updates `versionz`, updates `commonz`, and tests *only* `commonz`).
- **`comp <X> test-remote`** depends on `comp <X> update`.
  - It guarantees upstream modules are updated before running remote tests on `<X>`, but is excluded from `comp <X> test`.

### C. Repo-Wide (Root) Aggregate Targets

- **`./buildv2.sh update`**: Depends on all component `update` targets.
  - Topologically updates modules from `versionz` down through the tree.
  - Independent sibling modules update in parallel as soon as their prerequisites finish.
- **`./buildv2.sh test`**: Depends on root `update`.
  - Runs all standard tests (`test-unit`, `test-web`, and `test-script`) across all 12 components in parallel.
  - **Guaranteed:** Does **NOT** execute any remote tests.
- **`./buildv2.sh test-remote`**: Depends on root `update`.
  - Runs remote tests across all components. Can only be invoked explicitly.
- **`./buildv2.sh clean`**: Runs `clean` across all 12 components in parallel.

---

## 4. CLI Surface & Command Structure

Powered by `pipellelcmd` and Cobra:

```
./buildv2.sh
├── clean                         # Clean artifacts across all components
├── tidy                          # Run go mod tidy across all components
├── lint                          # Run go vet across all components
├── codegen                       # Run go generate across all components in parallel
├── update                        # Update all components respecting topological DAG
├── local-release                 # Pre-flight check (clean+not-exists), then test & tag in DAG order (GOWORK=off, no push)
├── version                       # Print current monorepo version from versionz
├── version-inc                   # Increment patch version in versionz and print new version
├── test                          # Run all standard tests in parallel (unit, web, script)
├── test-remote                   # Run remote tests across all components (EXPLICIT ONLY)
├── work-init                     # Cleanly initialize go.work across all components
│
├── release                       # Release management operations
│   ├── exists [version]          # Check if release tag exists locally or on remote
│   ├── not-exists [version]      # Check if release tag does NOT exist locally or on remote
│   ├── drop <version>            # Delete release tags locally and on remote for all components
│   └── push [version]            # Push all 13 release tags in one command to origin (no force)
│
├── code                          # Codebase checks and operations
│   └── is-clean [paths...]       # Check if git working tree (or path) has uncommitted changes
│
└── comp                          # Subgroup for component-targeted actions
    ├── commonz
    │   ├── clean
    │   ├── tidy
    │   ├── lint
    │   ├── codegen
    │   ├── update                # Updates commonz and its upstream dependencies
    │   ├── local-release         # Update internal gox deps, tidy, and tag locally
    │   ├── test-unit             # Run unit tests only
    │   ├── test-web              # Run web tests only
    │   ├── test-script           # Run cmd_unit_test.sh (if present)
    │   ├── test-remote           # Run remote tests (EXPLICIT ONLY)
    │   └── test                  # Runs standard tests (unit, web, script)
    ├── cryptz
    │   ├── clean
    │   ├── ...
    │   └── test
    └── [other-components...]
```

### Command Execution Examples:

```bash
# 1. Update everything across the entire repository
./buildv2.sh update

# 2. Check release tag existence (defaults to current versionz version)
./buildv2.sh release exists
./buildv2.sh release not-exists
./buildv2.sh release not-exists v0.0.95

# 3. Drop all release tags locally and remotely for a specific version
./buildv2.sh release drop v0.0.95

# 4. Push all 13 release tags in one command to origin (no force)
./buildv2.sh release push
./buildv2.sh release push v0.0.95

# 5. Check git working tree cleanliness (whole repo or targeted path)
./buildv2.sh code is-clean
./buildv2.sh code is-clean commonz

# 6. Perform full monorepo local release (clean+not-exists gate, per-comp test with GOWORK=off, local tag)
./buildv2.sh local-release
./buildv2.sh comp commonz local-release

# 7. Increment patch version in versionz
./buildv2.sh version-inc

# 8. Update commonz and its upstream dependencies (versionz)
./buildv2.sh comp commonz update

# 3. Update commonz + dependencies, then execute standard tests for commonz only
./buildv2.sh comp commonz test

# 4. Run full standard test suite across all 12 modules in parallel (NO remote tests)
./buildv2.sh test

# 5. Run remote tests explicitly (single component or repo-wide)
./buildv2.sh comp bqz test-remote
./buildv2.sh test-remote

# 6. Granular test execution
./buildv2.sh comp cryptz test-script
./buildv2.sh comp brwjsz test-web

# 7. Fast failure or skip dependencies
./buildv2.sh test --fast-fail
./buildv2.sh comp storez test --skip-deps
```

---

## 5. Modular Package & Directory Layout

To maintain long-term maintainability, avoid monolithic code, and enable isolated unit testing, the build system is organized into modular packages under `_build/internal/`:

```
gox/
├── build.sh                      # Existing bash script (maintained in parallel)
├── buildv2.sh                    # Minimal launcher script
└── _build/                       # Ignored by root 'go test ./...'
    ├── PLAN.md                   # This architecture document
    ├── main.go                   # Lean application entry point (~40 lines)
    └── internal/
        ├── comps/                # Monorepo topology definitions, metadata & cycle check
        │   ├── comps.go
        │   └── comps_unit_test.go
        │
        ├── vprocs/               # Go-native virtual procs (clean, work-init)
        │   ├── vprocs.go
        │   └── vprocs_unit_test.go
        │
        ├── tasks/                # Pure action execution functions (tidy, vet, test, codegen)
        │   ├── tasks.go
        │   └── tasks_unit_test.go
        │
        ├── builder/              # Hub & DAG wiring (comp groups, leaf pipes, aggregates)
        │   ├── builder.go
        │   └── builder_unit_test.go
        │
        └── release/              # Atomic release implementation (Phase 2, ATOMIC_RELEASE.md)
            ├── release.go
            └── release_unit_test.go
```

### Module Responsibilities:

1. **`comps` (Data & Dependency Graph)**
   - Declarative registry of the 12 components and their upstream dependencies.
   - Helpers: `All()`, `Find(name)`, `HasTestScript(name)`.
   - Unit tests verify graph integrity (cycle detection and that all upstream dependencies exist on disk).

2. **`vprocs` (Virtual Go Programs via `procs`)**
   - Pure-Go tasks with process isolation and signal handling.
   - `CleanProc` (`clean.llel`): Cross-platform recursive removal of any directory named `target`, avoiding external shell scripts and preserving `bin`.
   - Note: Command-based tasks like `work-init` run directly via runner pipes (`r.Cmd("id:work-init", "go", "work", "init", ...)`), avoiding unnecessary process-in-process wrapping.

3. **`tasks` (Action Executors)**
   - Standardized execution wrappers inside pipes using `*execllel.Runner`.
   - `RunTidy(r, comp)`
   - `RunLint(r, comp)`
   - `RunCodegen(r, comp)`
   - `RunTest(r, comp, testType)` (handles `-run`, environment variables, and `cmd_unit_test.sh`).

4. **`builder` (Pipeline Registry & DAG Assembler)**
   - Iterates over `comps.All()`.
   - Creates the `comp <name>` Cobra subgroups.
   - Registers leaf pipes (`clean`, `tidy`, `lint`, `codegen`, `test-unit`, `test-web`, `test-script`, `test-remote`).
   - Wires component `update` to prerequisite component `update` targets.
   - Wires component `test` to component `update`.
   - Builds root aggregate targets (`clean`, `tidy`, `lint`, `codegen`, `update`, `test`, `test-remote`).

5. **`release` (Atomic Release Workflow)**
   - Encapsulates `ATOMIC_RELEASE.md` logic: pre-flight checks, local Git URL redirection, topological tagging, local module cache download, error rollback, and atomic origin push.

### The Lean Entry Point (`_build/main.go`):

```go
package main

import (
	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/internal/must"
	"github.com/infinity6-ai/execllel/pipellel"
	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
	"github.com/infinity6-ai/execllel/procs"

	"github.com/infinity6-ai/gox/_build/internal/builder"
	"github.com/infinity6-ai/gox/_build/internal/vprocs"
)

func main() {
	// 1. Anti-recursion guard and virtual proc dispatcher (must be first line)
	if procs.Init() {
		return
	}
	defer execllel.CatchAndExit()

	// 2. Register virtual procs
	vprocs.Register()

	// 3. Assemble task pipeline DAG
	hub := pipellel.NewHub()
	builder.Register(hub)

	// 4. Generate Cobra CLI
	cmd := pipellelcmd.New(hub, pipellelcmd.Options{
		Use:   "buildv2",
		Short: "Gox monorepo build tool and task orchestrator",
	})

	must.Must(cmd.Execute())
}
```

### The Launcher Script (`buildv2.sh`):

```bash
#!/bin/bash -e
cd "$(dirname "$0")"
exec go run ./_build "$@"
```

---

## 6. Implementation Strategy & Verification

### Step 1: Component Registry & Topology (`_build/internal/comps`)
- Implement `comps.go` with declarative data table.
- Add `comps_unit_test.go` to test DAG validity, missing directory checks, and circular dependency prevention.
- Verify with `go test ./_build/internal/comps/...`.

### Step 2: Virtual Procs (`_build/internal/vprocs`)
- Implement `CleanProc` (`clean.llel`) for cross-platform artifact removal.
- Add unit tests in `vprocs_unit_test.go`.

### Step 3: Action Tasks (`_build/internal/tasks`)
- Implement execution wrappers for `go test` (unit, web, remote), `go mod tidy`, `go vet`, `go fmt`, `cmd_unit_test.sh`, and `work init`.
- Add unit tests in `tasks_unit_test.go`.

### Step 4: Pipeline Assembly (`_build/internal/builder`)
- Wire component groups (`comp <name>`), leaf action pipes, DAG topological dependencies, and aggregate targets (`clean`, `tidy`, `lint`, `fmt`, `codegen`, `update`, `work-init`, `test`, `test-remote`).
- Strictly isolate `test-remote` so it is excluded from standard test suites.
- Add unit tests in `builder_unit_test.go` verifying the complete Hub registry, DAG dependency graph, and Cobra command mounting.

### Step 5: Root Entry & Launcher (`_build/main.go` & `buildv2.sh`)
- Wire up `_build/main.go` with `procs.Init()`, `vprocs.Register()`, `builder.Register()`, and Cobra CLI execution via `pipellelcmd`.
- Create executable `buildv2.sh` launcher script.
- Verify CLI command discovery via `./buildv2.sh --help`, `./buildv2.sh comp --help`, and `./buildv2.sh comp <name> --help`.

### Step 6: End-to-End Validation
- Validated targeted DAG updates and testing via `./buildv2.sh comp commonz update` and `./buildv2.sh comp commonz test`.
- Validated shell test execution via `./buildv2.sh comp cryptz test-script`.
- Validated full repo update (`./buildv2.sh update`) executing in topological order with concurrent branches in ~2.5s.
- Validated full parallel test execution (`./buildv2.sh test`) running all standard suites (unit, web, script) with 100% pass rate.
- Verified strict isolation of `test-remote` (never executed during `test`, executed only when explicitly invoked via `./buildv2.sh comp versionz test-remote` or `./buildv2.sh test-remote`).

### Step 7 (Phase 2): Monorepo Atomic Release (`_build/internal/release`)
- Port `ATOMIC_RELEASE.md` into `_build/internal/release` as a dedicated pipe (`./buildv2.sh release`), implementing local-only Git tagging and single-atomic-push logic with automated rollback.
