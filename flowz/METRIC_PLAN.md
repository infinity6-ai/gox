# `flowz` Telemetry & Metrics Architecture & Fix Plan

This document outlines the architectural plan, bug inventory, and implementation roadmap for fixing and standardizing telemetry metrics (`metric.TelemetrySnapshot`) across `flowz` engines, transforms, adapters, and sinks.

---

## 1. Executive Summary & Goals

Telemetry in `flowz` powers live terminal saturation gauges (`monitorconsole`), capacity schedulers, cluster orchestrators, and pipeline diagnostics. A pipeline stage's metrics must faithfully represent:
1. **Accurate Item Flow**: `ElementsIn` and `ElementsOut` must measure actual record elements processed, never coarse split counts.
2. **Transitive Metric Inheritance**: Progress gauges depend on `TotalElements` or `TotalWork`. Linear transforms (e.g. `flowztkmap`, `flowztkfszwrite`) must automatically inherit upstream totals unless transformed.
3. **Upstream Observability**: A stage must link its input pipes in `snap.Pipes` via `flowz.InPipeSnapshot(p.in)` for buffer and saturation visualization.
4. **Declarative Telemetry Customization**: Core engines (`flowztktransform`, `flowztktransformn`, `genflowz`) must support custom telemetry hooks (`Metrics func(metric.TelemetrySnapshot) metric.TelemetrySnapshot`) so downstream stages never need ad-hoc wrapper pipe boilerplate.

---

## 2. Audit Findings & Bug Inventory

| Component | Current Behavior | Problem | Priority |
| :--- | :--- | :--- | :---: |
| **`flowztktransform`** | `ReadSplits` increments `ElementsOut.Add(1)` per split. `fetch()` and `state.Fetch()` do not update metrics. `GetMetrics()` drops upstream `TotalElements` and `Pipes`. | **Critical Bug:** `ElementsOut` counts splits instead of records (e.g. 1 instead of 10,000 items). Downstream stages (`flowztkmap`, `flowztkfilter`, etc.) report 0 `ElementsIn` and inaccurate `ElementsOut`. | **P0** |
| **`flowztktransformn`** | `ElementsOut` and `BytesOut` are tracked in `fetch()`. `ElementsIn` is not tracked. Upstream `TotalElements` and `Pipes` are not inherited. | **Partial Bug:** Missing `ElementsIn` telemetry and upstream inheritance. | **P1** |
| **`genflowz`** | `ElementsOut` and `BytesOut` are tracked. No mechanism exists in `PipeConfig` or `Options` to declare `TotalElements`, `TotalWork`, or customize metrics. | **Missing Feature:** Generator pipes with known element counts cannot declare progress budgets. | **P1** |
| **`pipeBuffer` / `flowztkbuffer`** | `SendSplits` and `ReadSplits` fall back to adding `1` per split if `ElementTotal()` is unknown. Elements flowing through splits are not tracked. | **Coarse Metric:** Counts splits rather than element stream flow unless splits declare static element counts. | **P2** |
| **`flowztkresplit`** | `Task` tracks `ElementsIn` and `ElementsOut` on its internal metrics, but `resplitPipe.GetMetrics()` delegates directly to `p.inner.GetMetrics()` without injecting task metrics. | **Metric Disconnect:** Schedulers observing `resplitPipe` directly do not see `Task`'s partitioned item counts. | **P2** |
| **`flowztkfszwrite` & `flowztkfszwritetable`** | Created custom `writePipe` and `writeTablePipe` wrappers with atomic counters to bypass `flowztktransform`'s metric bugs. | **Workaround Debt:** Unnecessary structural complexity that can be removed once `flowztktransform` behaves correctly. | **P2** |

---

## 3. Core Invariants & Telemetry Contracts

All pipeline stages, transforms, and adapters in `flowz` must adhere to the following invariants:

### Invariant 1: Split Count $\neq$ Element Count
- Split counters belong to split metadata (e.g., `GetSplitTotal()`).
- `snap.ElementsIn` MUST represent individual items read across all splits.
- `snap.ElementsOut` MUST represent individual items emitted across all splits.
- No pipeline stage should increment `ElementsIn` or `ElementsOut` solely because a split was opened, closed, or transferred.

### Invariant 2: Transitive Inheritance
When creating a derived or transform pipe (`flowztktransform`, `flowztktransformn`, `flowztkbuffer`, etc.):
- If the stage's own `TotalElements` is unset, `GetMetrics().TotalElements` must default to `p.in.GetMetrics().TotalElements`.
- If the stage's own `TotalWork` is unset, `GetMetrics().TotalWork` must default to `p.in.GetMetrics().TotalWork`.

### Invariant 3: Directional Pipe Linkage
Transform pipes must register their input pipe in `TelemetrySnapshot.Pipes`:
```go
snap.Pipes = []metric.PipeSnapshot{
    flowz.InPipeSnapshot(p.in),
}
```

### Invariant 4: Universal `Metrics` Hook
Whenever a stage engine permits customization via `Options`, it should provide:
```go
Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot
```
executed at the end of `GetMetrics()` to allow callers to override, scale, or enrich any telemetry property without needing custom wrapper types.

---

## 4. Component Specifications & Proposed Changes

### 4.1 `flowztktransform` (Top Priority)
**Files:** `flowz/flowztk/flowztktransform/flowztktransform_transform.go`, `flowztktransform_options.go`

1. **Remove Split-Increment Bug:**
   Remove `p.metrics.ElementsOut.Add(1)` from `ReadSplits`.
2. **Track Elements in `fetch()`:**
   Store a pointer `pipe *transformPipe[I, O, S, P]` inside `transformSplit[I, O, S, P]`.
   - When `s.opts.EmitElements` produces $N > 0$ items, call:
     ```go
     s.pipe.metrics.ElementsOut.Add(int64(n))
     ```
   - When `s.opts.EndSplit` produces $N > 0$ trailing items, call:
     ```go
     s.pipe.metrics.ElementsOut.Add(int64(n))
     ```
3. **Track Elements in `state.Fetch()`:**
   Wrap `s.sp.Read` provided to `SplitState.Fetch`:
   ```go
   fetchFn := func(ctx context.Context, dst []I, max int) (int, error) {
       n, err := s.sp.Read(ctx, dst, max)
       if n > 0 {
           s.pipe.metrics.ElementsIn.Add(int64(n))
       }
       return n, err
   }
   ```
4. **Enhance `GetMetrics()`:**
   ```go
   func (p *transformPipe[I, O, S, P]) GetMetrics() metric.TelemetrySnapshot {
       snap := p.metrics.Snapshot()
       if snap.TotalElements == nil && p.in != nil {
           snap.TotalElements = p.in.GetMetrics().TotalElements
       }
       if snap.TotalWork == nil && p.in != nil {
           snap.TotalWork = p.in.GetMetrics().TotalWork
       }
       if p.in != nil {
           snap.Pipes = []metric.PipeSnapshot{
               flowz.InPipeSnapshot(p.in),
           }
       }
       if p.opts.Metrics != nil {
           snap = p.opts.Metrics(snap)
       }
       return snap
   }
   ```
5. **Add `Metrics` to `Options`:**
   Add `Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot` to `flowztktransform.Options[I, O, S, P]`.

---

### 4.2 `flowztktransformn`
**Files:** `flowz/flowztk/flowztktransformn/flowztktransformn_transform.go`, `flowztktransformn_options.go`

1. **Track `ElementsIn`:**
   Wrap `s.sp.Read` in `SplitState.Fetch` so that `n > 0` items fetched increment `s.pipe.metrics.ElementsIn.Add(int64(n))`.
2. **Inherit Metrics and Upstream Pipes in `GetMetrics()`:**
   Inherit `TotalElements` and `TotalWork` from `p.in.GetMetrics()`, add `flowz.InPipeSnapshot(p.in)` to `snap.Pipes`.
3. **Add `Metrics` to `Options`:**
   Add `Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot` to `flowztktransformn.Options[I, O, S, P]`.

---

### 4.3 `adapter/genflowz`
**Files:** `flowz/adapter/genflowz/genflowz_gen.go`, `genflowz_options.go`

1. **Add `TotalElements` and `Metrics` to `PipeConfig` / `Options`:**
   Allow generator configurations to declare expected totals:
   ```go
   type PipeConfig[P any] struct {
       ...
       TotalElements optionalz.Optional[int64]
       TotalWork     optionalz.Optional[int64]
   }

   type Options[O, S, P any] struct {
       ...
       Metrics func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot
   }
   ```
2. **Incorporate in `GetMetrics()`:**
   Populate `TotalElements` and `TotalWork` from `p.pipeConfig`, then apply `p.opts.Metrics` if non-nil.

---

### 4.4 `pipeBuffer` & `flowztkbuffer`
**Files:** `flowz/flowz/flowz_buffer.go`, `flowz/flowztk/flowztkbuffer/flowztkbuffer_buffer.go`

1. **Refine Element Tracking:**
   When wrapping splits in buffer stages, ensure that elements read from or written to the buffer update element counters accurately, without conflating split counts with item counts.
2. **Inherit `TotalElements`:**
   `BufferPipe` must inherit `p.in.GetMetrics().TotalElements` and attach `flowz.InPipeSnapshot(b.in)`.

---

### 4.5 `flowztkresplit`
**Files:** `flowz/flowztk/flowztkresplit/flowztkresplit_task.go`

1. **Propagate Task Metrics to `resplitPipe`:**
   Update `resplitPipe.GetMetrics()` to blend in the parent task's `ElementsIn` and `ElementsOut`:
   ```go
   func (p *resplitPipe[T]) GetMetrics() metric.TelemetrySnapshot {
       snap := p.inner.GetMetrics()
       snap.ElementsIn = p.task.metrics.ElementsIn.Load()
       snap.ElementsOut = p.task.metrics.ElementsOut.Load()
       return snap
   }
   ```

---

### 4.6 Cleanup Downstream Sinks (`flowztkfszwrite` & `flowztkfszwritetable`)
**Files:** `flowztkfszwrite/flowztkfszwrite_write.go`, `flowztkfszwritetable/flowztkfszwritetable_write.go`

Once `flowztktransform` implements automatic element counting, inheritance, and the `Metrics` callback:
1. Delete custom wrapper structs `writePipe` and `writeTablePipe`.
2. Configure `flowztktransform.New` directly, passing `Metrics` if custom `BytesOut` or `InFlight` metrics need augmentation.

---

## 5. Implementation Roadmap & Verification Plan

### Phase 1: Core Transform & Generator Engines
1. Fix `flowztktransform`:
   - Fix `ElementsIn` and `ElementsOut` counting in `fetch` / `state.Fetch`.
   - Remove split count increment in `ReadSplits`.
   - Inherit `TotalElements`, `TotalWork`, and attach `InPipeSnapshot`.
   - Add `Metrics` callback to `Options`.
   - Add comprehensive unit tests in `flowztktransform_test`.
2. Fix `flowztktransformn`:
   - Add `ElementsIn` counting, inheritance, and `Metrics` callback.
   - Add unit tests in `flowztktransformn_test`.
3. Upgrade `genflowz`:
   - Add `TotalElements` / `TotalWork` in `PipeConfig` and `Metrics` callback to `Options`.
   - Add unit tests in `genflowz_test`.

### Phase 2: Buffer and Partition Stages
1. Align `pipeBuffer` and `flowztkbuffer` metrics with element contracts.
2. Update `flowztkresplit`'s `resplitPipe.GetMetrics()` to expose task item metrics.
3. Validate with existing `flowztkbuffer` and `flowztkresplit` unit tests.

### Phase 3: Sink Simplification & Standard Transforms
1. Refactor `flowztkfszwrite` to use native `flowztktransform` metrics (delete `writePipe`).
2. Refactor `flowztkfszwritetable` to use native `flowztktransform` metrics (delete `writeTablePipe`).
3. Verify `flowztkmap`, `flowztkfilter`, `flowztkflatmap` report accurate `ElementsIn` and `ElementsOut`.

### Phase 4: End-to-End System Validation
1. Run `go test -timeout 30s -race ./flowz/...`.
2. Verify with sample pipeline (`csvtransform`) that live console gauges render smoothly with 100% accurate element counts and progress percentages throughout.
