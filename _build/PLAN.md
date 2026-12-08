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

1. **`clean`**: Removes build artifacts (e.g. `target/`, temporary test outputs).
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
├── codegen                       # Run go generate across all components
├── update                        # Update all components respecting topological DAG
├── test                          # Run all standard tests in parallel (unit, web, script)
├── test-remote                   # Run remote tests across all components (EXPLICIT ONLY)
│
└── comp                          # Subgroup for component-targeted actions
    ├── commonz
    │   ├── clean
    │   ├── tidy
    │   ├── lint
    │   ├── codegen
    │   ├── update                # Updates commonz and its upstream dependencies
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

# 2. Update commonz and its upstream dependencies (versionz)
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

## 5. File & Directory Layout

```
gox/
├── build.sh                      # Existing bash script (maintained in parallel)
├── buildv2.sh                    # Minimal launcher script
└── _build/                       # Ignored by 'go test ./...'
    ├── PLAN.md                   # This architecture document
    ├── main.go                   # Main build application & pipeline definitions
    └── internal/
        ├── comps/                # Monorepo topology definitions & metadata
        │   ├── comps.go
        │   └── comps_unit_test.go
        └── release/              # Atomic release implementation (Phase 2)
            ├── release.go
            └── release_unit_test.go
```

### The Launcher Script (`buildv2.sh`):
```bash
#!/bin/bash -e
cd "$(dirname "$0")"
exec go run ./_build "$@"
```

---

## 6. Implementation Strategy

### Step 1: Declarative Component Topology (`_build/internal/comps`)
Define a clean struct representing each component and its dependencies:
```go
type Comp struct {
    Name string
    Deps []string
}
```

### Step 2: Virtual Procs (`procs`)
- Register pure-Go virtual procs for tasks that benefit from process isolation and cross-platform reliability (e.g. recursive `clean` via `os.RemoveAll`).

### Step 3: Pipeline Generation in `_build/main.go`
- Construct `pipellel.Hub`.
- Loop over `comps` to instantiate:
  - Component command groups (`comp <name>`).
  - Leaf pipes: `clean`, `tidy`, `lint`, `codegen`, `test`.
  - Composite `update` pipe wired to upstream component `update` pipes.
  - Component `test` pipe wired to component `update`.
- Register root-level aggregate pipes (`clean`, `tidy`, `lint`, `codegen`, `update`, `test`).
- Mount into Cobra via `pipellelcmd.New(hub, ...)`.

### Step 4: Verification & Benchmarking
- Validate `./buildv2.sh comp <comp> update` and `./buildv2.sh comp <comp> test`.
- Compare end-to-end execution speed of `./buildv2.sh test` against legacy `./build.sh test`.

### Step 5 (Future Expansion): Monorepo Atomic Release
- Port `ATOMIC_RELEASE.md` into `_build/internal/release` as a dedicated pipe (`./buildv2.sh release`), implementing local-only Git tagging and single-atomic-push logic with automated rollback.
