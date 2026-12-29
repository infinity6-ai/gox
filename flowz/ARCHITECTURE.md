# `flowz` Architecture Specification

A reactive, self-observing, parallel data pipeline library in Go built around **Splits**, **Pipes**, **lock-free telemetry**, **dynamic byte-bounded buffers**, and **cooperative task scheduling**, natively designed for unified multi-core and distributed cluster execution.

---

## 1. System Philosophy & Core Principles

1. **Strong Typing & Generics:** Leverage Go generics (`[T any]`, `[In, Out any]`) throughout Splits, Pipes, Buffers, Transforms, and Tasks for compile-time type safety.
2. **Three-Tier Granularity:**
   - **Pipe:** Wiring, lifecycle, dynamic buffering, and topological routing.
   - **Split:** Discrete unit of scheduling, worker assignment, and parallel concurrency.
   - **Element:** Tight-loop in-memory CPU processing and low-overhead wire streaming.
3. **Cluster-Equivalence:** Local multi-core execution and distributed remote workers (Google Cloud Run, Kubernetes Pods, Compute Engine) share the exact same abstractions and contracts.
4. **Zero-Allocation Hot Paths:** Use caller-provided slices (`dst []T`) and `sync/atomic` for telemetry; eliminate allocations, locks, and channel contention on hot item loops.
5. **Byte-Bounded Memory Budgets:** Bounded by strict byte limits (`[minBytes, maxBytes]`) rather than arbitrary item counts to prevent Out-Of-Memory (OOM) under varying payload sizes.
6. **Task Encapsulation of Ordering & Resilience:** Central schedulers and pipes remain simple and unidirectional; individual tasks own their execution retries and reconnection logic to guarantee strict stream ordering without out-of-order leakage.
7. **Deadlock-Free by Construction:** Non-blocking readiness queries (`ReadinessAware`, `RoutineDemand`) guarantee that single-threaded execution (`MaxRoutines = 1`) and complex multi-pipe DAGs (Joins, Merges, Splits) never deadlock.

---

## 2. Package & Module Structure

`flowz` packages are organized into clear architectural layers:

```text
flowz/
├── go.mod                # module github.com/infinity6-ai/gox/flowz
├── main.go               # CLI entry point
├── cmdflowz/             # CLI commands (version, run, worker, inspect)
├── version/              # Version reporting
│
├── flowz/                # Core abstractions: Pipe[T], Split[T], PipeWriter[T], ReadinessAware, errors
├── element/              # Sizer, Codec[T], and binary wire framing
├── dynchan/              # DynChan[T]: dynamic, byte-bounded ring buffer
├── metric/               # Lock-free atomic metrics and telemetry snapshots
├── control/              # AdaptiveController (AIMD rate-limiting and dynamic buffer sizing)
│
├── task/                 # Task interface, Base, State, and lifecycle contracts
├── scheduler/            # Global capacity arbiter polling Task.RoutineDemand()
├── registry/             # Global registry of named task factories for cluster workers
├── cluster/              # HTTP/2 chunked streaming transport and Cloud Run / K8s worker handlers
│
├── observer/             # Hierarchical tracing (Span), structured logging, and observer sinks
├── monitor/              # Monitoring exporters (e.g. live console dashboard)
│
├── flowzio/              # io.Reader / io.Writer streaming bridges and auto-discovery
│   ├── flowziospec/      # Streaming contracts: Source[T], StreamDecoder[T], Encoder[T], Decoder[T], Decorators
│   └── flowziochunk/     # Pure raw byte Chunk and pull-based io.ReadCloser adapters
│
├── flowztk/              # Toolkit of Pipe transforms and runnable task.Task stages (operators, I/O bridges, aggregations)
├── adapter/              # Concrete pipe adapters (e.g. slice, channel)
└── internal/             # Internal test helpers, samples, and mustenvelop
```

### Dependency Graph (Strictly Acyclic, Bottom-Up)

```text
retry                   → stdlib only
metric                  → stdlib only
element                 → stdlib only
observer                → metric
internal/mustenvelop    → observer
dynchan                 → element
flowz                   → metric, element, internal/mustenvelop
control                 → metric
task                    → flowz, control, metric, internal/mustenvelop
scheduler               → task, observer, internal/mustenvelop
registry                → flowz, task, element
cluster                 → registry, task, flowz, element, retry, internal/mustenvelop
flowziospec             → stdlib only
flowzio/*               → flowziospec, internal/mustenvelop
flowztk/*               → task, flowz, control, element, dynchan, metric, internal/mustenvelop
adapter/*               → flowz, metric, element, internal/mustenvelop
cmdflowz                → flowz, scheduler, task, cluster, registry, version
```

---

## 3. Data Representation & Wire Serialization (`element`, `flowzio`)

`flowz` strictly decouples in-memory typed streaming, cluster wire transport, and stream file ingress/egress.

### 3.1 Cluster & IPC Serialization (`element`)

Inside a single Go process, elements are never serialized; typed structs pass directly through in-memory [`dynchan.DynChan[T]`](dynchan/dynchan.go) buffers. Serialization is activated only when data traverses a process boundary (e.g. streaming splits to Cloud Run or Kubernetes over HTTP/2) or when estimating dynamic byte bounds:

- **[`element.Sizer`](element/element.go):** Exposes in-memory footprint (`ByteSize() int`) for byte-budgeted dynamic buffer calculations.
- **[`element.Codec[T]`](element/element.go):** Handles bidirectional wire serialization (`Encode`, `Decode`, `Size`) across process boundaries.
- **[`element.DefaultCodec[T]()`](element/element.go):** Resolves codecs automatically based on type parameters:
  - `[]byte` $\rightarrow$ `BytesCodec` (zero-copy pass-through).
  - `string` $\rightarrow$ `StringCodec` (zero-copy pass-through).
  - Otherwise $\rightarrow$ `GobCodec[T]()` (standard Go binary encoding: fast, schema-free, platform-independent). Custom codecs (JSON, Protobuf) plug in seamlessly for polyglot workers.

### 3.2 Stream Ingress, Egress & Auto-Discovery (`flowzio`, `flowziospec`)

For reading and writing continuous streams (files on disk, cloud storage objects, network sockets) at pipeline boundaries, `flowzio` adapts standard `io.Reader` and `io.Writer` streams into typed `Pipe[T]` splits:

```text
               "data/events.json.gz"
                         │
                         ▼
┌────────────────────────────────────────────────────────┐
│ 1. Extension Resolver (peels extensions right-to-left) │
│    Step 1: ".gz"   ──► attaches Gzip decorator         │
│    Step 2: ".json" ──► selects NDJSON format Coder[T]  │
└────────────────────────┬───────────────────────────────┘
                         │
                         ▼
┌────────────────────────────────────────────────────────┐
│ 2. Stream Decorator Layer                              │
│    io.Reader ──► bufferedReader ──► gzip.Reader        │
└────────────────────────┬───────────────────────────────┘
                         │
                         ▼
┌────────────────────────────────────────────────────────┐
│ 3. Format Decoder Layer                                │
│    format decoder ──► yields typed StreamDecoder[T]    │
└────────────────────────────────────────────────────────┘
```

#### Functional Contracts ([`flowziospec`](flowzio/flowziospec/flowziospec.go))
- **`Source[T]` / `StreamDecoder[T]`:** Pure pull-based element generators (`Source[T]`) and streaming decoders (`StreamDecoder[T]`). Consumers pull batches directly into caller-provided slices without background goroutines or channels.
- **`Encoder[T]` / `Decoder[T]`:** Format serialization bridges mapping typed elements between streams and readers/writers.
- **`WriterDecorator` / `ReaderDecorator`:** Middleware wrapping `io.Writer` and `io.Reader` (e.g. transparent compression, encryption).
- **Extension Auto-Discovery:** [`flowzio.ByExt[T]`](flowzio/flowzio_registry.go) and [`flowzio.MustByExt[T]`](flowzio/flowzio_registry.go) recursively resolve decorators and format coders by peeling filename extensions right-to-left, automatically prepending high-throughput buffered I/O.

---

## 4. Core Pipeline Abstractions (`flowz`)

### 4.1 Split & Fetcher

A [`flowz.Split[T]`](flowz/flowz_pipe.go) represents an active or bounded cursor of elements. It is the atomic unit of work assigned to a worker or remote container. It composes `SplitInfo`, [`flowz.Fetcher[T]`](flowz/flowz_pipe.go), and `io.Closer`.

`Fetcher[T]` mirrors Go's standard `io.Reader` and `bufio.Reader` patterns:
- **Zero-Allocation Hot Path:** Callers supply a reusable destination slice `dst []T` to `Read(ctx, dst, max)` and `Peek(ctx, dst)`. This eliminates heap allocations on hot loops and enables high-throughput vectorization across in-memory buffers and network streams.
- **Two-Phase Reading (`Peek` + Discard via `Read(ctx, nil, n)`):** Callers can inspect items using `Peek(ctx, dst)` without advancing the cursor, and commit consumption using `Read(ctx, nil, n)` when downstream processing succeeds. Items remaining between `Peek` and discard continuously count toward stage byte budgets.
- **MemoryFetcher Helper:** Stateful or destructive splits (e.g. `FilterSplit`, `FlatMapSplit`) embed [`flowz.MemoryFetcher[T]`](flowz/flowz_fetcher.go) to obtain `Read`, `Peek`, and automated byte budgeting out-of-the-box via zero-value declaration or `NewMemoryFetcher`.
- **Stream Termination:** Returns `io.EOF` when exhausted (can return `n > 0` with `io.EOF` on final batch, or `n == 0` on subsequent call).
- **Resource Ownership:** Callers must invoke `defer split.Close()` upon claiming a split to guarantee deterministic teardown of underlying files, cursors, or network sockets.
- **Ordering Guarantee:** `IsOrdered()` indicates whether elements must be consumed in strict sequential order.

### 4.2 Pipe, PipeWriter & Readiness

In alignment with Go's `io.Pipe()` and the Interface Segregation Principle, `flowz` separates the **Consumer** from the **Producer**:

- **[`flowz.Pipe[T]`](flowz/flowz.go):** The read-only consumer interface of a stage. Exposes `ReadSplits(ctx, dst)`, split ordering constraints (`IsSplitsOrdered`, `IsElementsOrdered`), total splits query (`GetSplitTotal`), and point-in-time telemetry (`GetMetrics()`). Pure transforms only implement `Pipe[T]` and never expose dummy write methods.
- **[`flowz.PipeWriter[T]`](flowz/flowz.go):** The producer interface used to push data into a pipe buffer via `SendSplits(ctx, splits)` and retrieve the read-only consumer via `GetPipe()`. Also exposes runtime progress markers (`SetTotalElements`, `SetTotalWork`, `SetWorkDone`).
- **[`flowz.ReadinessAware`](flowz/flowz.go):** Core interface embedded into `Pipe[T]` for non-blocking scheduling queries (`IsReadyNewSplits()`, `IsReadyToRead()`, `IsFull()`).

### 4.3 Backpressure & Buffer Drain Semantics

Producers **must block** when internal buffers hit their configured byte capacity (`MaxBytes`):

1. **Backpressure Invariants:**
   - **Prevents Out-of-Memory (OOM):** If a fast producer produces faster than a downstream consumer drains, `SendSplits` blocks cooperatively once `MaxBytes` is reached.
   - **Zero Data Loss:** Eliminates the need to drop elements when queues fill.
   - **Context-Aware Wakeup:** All blocking operations listen to `ctx.Done()`, unblocking immediately on cancellation or timeout.
2. **Deadlock Immunity in Single-Thread Execution (`MaxRoutines = 1`):**
   - The central `Scheduler` queries `IsFull()` before dispatching. When a buffer is full, the producer's `RoutineDemand()` returns `0`.
   - The scheduler skips the producer and dispatches the downstream consumer first to drain the buffer, guaranteeing single-threaded runs never freeze.
3. **Half-Closed Draining Semantics:**
   - When a producer finishes and calls `writer.Close()`, the buffer enters a half-closed draining state.
   - No buffered splits are discarded. Downstream consumers calling `ReadSplits` continue reading until the buffer is completely empty.
   - Only when the buffer is **both closed and empty** does `ReadSplits` return `io.EOF`.

---

## 5. Dynamic Byte-Bounded Buffers (`dynchan`)

[`dynchan.DynChan[T]`](dynchan/dynchan.go) replaces Go's fixed-capacity channels (`make(chan T, N)`) with an auto-resizable ring buffer bounded strictly by **bytes**, not item counts.

### Key Characteristics
- Guarded by `sync.Mutex` and `sync.Cond` (`notEmpty`, `notFull`).
- **Dynamic Resizing:** `SetLimit(maxBytes int64)` adjusts byte budgets at runtime and broadcasts to wake pending producers and consumers.
- **Oversized Item Deadlock Prevention:** If an element's size exceeds `maxBytes`, it is accepted into the buffer if and only if the buffer is currently empty (`len == 0`).
- **GC Pointer Hygiene with Generics:** When `T` contains heap pointers (e.g. `*User`, `[]byte`), dequeuing zeroes out the slot immediately (`var zero T; buf[idx] = zero`). This releases referenced heap objects to the Go GC immediately rather than retaining them until slot reuse.
- **Slice Reset:** Storage slice is reset to `[:0]` when the buffer drains completely.
- Context cancellation triggers wakeup via `context.AfterFunc`.

---

## 6. Task & Scheduler Architecture (`task`, `scheduler`)

### 6.1 The Task Contract & Concurrency Invariants

A [`task.Task`](task/task.go) encapsulates a runnable stage. It owns its worker lifecycle, retry policies, and input/output pipe bindings:

- **[`task.Task`](task/task.go):** The complete lifecycle contract (`Name`, `SetState`, `RoutineDemand`, `RunBegin`, `RunOne`, `RunFinalize`).
- **[`task.State`](task/task.go):** Injected by the Scheduler to give tasks access to runtime metrics and active worker counts (`ActiveRoutines()`, `Status()`).
- **[`task.Base`](task/task.go):** Embedding helper providing standard state delegation and default no-op lifecycle implementations.

#### Lifecycle & Concurrency Invariants:
- **`RunBegin(ctx)`:** Invoked once before any workers are dispatched to initialize resources (e.g. open connections, pre-allocate buffers).
- **`RoutineDemand(ctx)`:** Advertises net additional worker demand given active workers and buffer readiness:
  - `> 0`: Wants additional workers (`targetConcurrency - activeWorkers`).
  - `== 0`: Satisfied or blocked on backpressure/readiness.
  - `< 0`: Excess workers; sheds naturally as active `RunOne` calls return.
- **`RunOne(ctx)`:** Executes one bounded quantum of compute: exactly one `Split` or ready batch. Must return cleanly so the scheduler can re-evaluate global capacity.
- **`RunFinalize(ctx)`:** Invoked once by the Scheduler after all `RunOne` workers have completed and input reached `io.EOF`.
- **Per-Worker Memory Isolation:** All mutable per-split state (working slice buffers, cursors, temporary objects) **must be allocated inside `RunOne(ctx)`**, guaranteeing complete memory isolation between parallel workers without mutex contention.

### 6.2 Central Capacity Scheduler

The [`scheduler.Scheduler`](scheduler/scheduler.go) does not manage pipeline topology or DAG dependencies. It acts as a **central capacity arbiter**:

1. Maintains a configured global goroutine budget (`MaxRoutines`).
2. Iteratively polls registered tasks for `RoutineDemand(ctx) > 0`.
3. If global capacity is available (`activeRoutines < MaxRoutines`), it allocates a slot and invokes `go task.RunOne(ctx)`.
4. When `RunOne` completes, the global worker counter decrements automatically and triggers the next arbitration cycle.
5. Standard execution lifecycle: `Start(ctx)` launches the background loop, and `Wait()` blocks until completion or error. The helper `Run(ctx)` encapsulates `Start(ctx)` + `defer Cancel()` + `Wait()`.

### 6.3 Pipeline Lifecycle: Deferred Execution & Dynamic Controls

1. **Deferred Execution:** Wiring pipes and constructing tasks is **purely declarative**. Zero goroutines spawn and zero elements are pulled or pushed until `sched.Run(ctx)` is explicitly invoked.
2. **Frozen Topology at Runtime:** Once `Run(ctx)` starts, the DAG plumbing is immutable. Stages cannot be rewired and transform closures cannot be swapped mid-flight, preventing data races and orphaned in-flight splits.
3. **Dynamic Operational Controls:** Tuning parameters remain fully mutable while data flows:
   - Global goroutine limits (`sched.SetMaxRoutines(N)`).
   - Dynamic buffer byte limits (`buffer.SetLimit(bytes)`).
   - Cluster task target concurrency and API rate-limiting thresholds.

---

## 7. Multi-Pipe DAG Topologies & Deadlock Prevention

The `Scheduler` remains decoupled from DAG structures. Complex fan-in and fan-out topologies manage their own demand semantics through `RoutineDemand()`:

### 7.1 Fan-In / Merge (Consume from ANY pipe)
- **Readiness:** Advertises demand whenever `PipeA.IsReadyNewSplits() + PipeB.IsReadyNewSplits() > 0`.
- **Execution:** Worker pulls from whichever pipe currently has ready splits.

### 7.2 Zip / Join (Consume from ALL pipes in tandem)
- **Co-Readiness Gate:** Advertises demand if and only if **both** inputs have data:  
  `PipeA.IsReadyNewSplits() > 0 && PipeB.IsReadyNewSplits() > 0`.
- **Deadlock Immunity:** Prevents a worker from consuming from `PipeA` and hanging indefinitely while waiting for `PipeB` to produce data.

### 7.3 Fan-Out / Demux & Broadcast (Produce to MULTIPLE pipes)
- **Conditional Routing (Demux):** Ready if the specific targeted destination pipe has buffer capacity.
- **Broadcast:** Bound by the slowest downstream pipe; advertises demand only when all target pipes have available buffer space (`!Pipe1.IsFull() && !Pipe2.IsFull()`).

---

## 8. Distributed Cluster Execution (`registry`, `cluster`)

`flowz` achieves distributed computing by treating remote containers as streaming extensions of local pipes:

```text
[ Orchestrator ]                                        [ Remote Worker / Container ]
  ClusterTask                                             WorkerHandler
       │                                                       │
       ├─── HTTP/2 POST (Chunked Body) ───────────────────────►├── Ephemeral Pipe[In]
       │    Headers: X-Flowz-Task: "process_images"            │         │
       │    Streamed encoded elements via Codec[In]            │         ▼
       │                                                       │    Registered Task Logic
       │                                                       │         │
       │◄── HTTP/2 Response (Chunked Stream) ──────────────────┼── Ephemeral Pipe[Out]
       │    Streamed encoded results via Codec[Out]            │
       ▼                                                       ▼
  Downstream Local Pipe                                   Container Awaits Next Split
```

### 8.1 Global Task Registry
Both Orchestrator and Worker binaries compile shared task definitions registered under [`registry.RegisterTask`](registry/registry.go) and [`registry.RegisterTaskWithOptions`](registry/registry.go).

### 8.2 Streaming Protocol & Internet Backpressure
- **1 Split = 1 Remote Invocation:** The orchestrator dispatches one HTTP request per split up to the configured task concurrency limit.
- **Bidirectional Streaming:** The orchestrator streams input elements across the HTTP request body while concurrently decoding output results from the HTTP response body.
- **Ephemeral Remote Pipes:** The worker entrypoint ([`cluster.NewWorkerHandler`](cluster/cluster_worker.go) / `flowz run-worker`) reads the request body into an in-memory ephemeral pipe, executes the registered pipeline stage, and streams results back without buffering the entire payload in memory.
- **End-to-End Internet Backpressure:** If the orchestrator's local downstream stage (e.g., database writer) stalls, the orchestrator stops reading the HTTP response stream. TCP/HTTP-2 window exhaustion travels across the network, causing the remote container to throttle its processing and input consumption automatically.

---

## 9. Telemetry & Autonomic Control (`metric`, `control`)

Every pipe stage owns an [`metric.AtomicMetrics`](metric/metric.go) structure updated on the hot path without mutexes or channels.

### 9.1 Metrics Tracked
- **Throughput:** `ElementsIn`, `ElementsOut`, `BytesIn`, `BytesOut`
- **In-Flight:** `InFlight` (currently processing items)
- **Errors:** `Errors`
- **Latency:** `TotalLatencyNs`, `MaxLatencyNs`
- **Buffer State:** `BufferUsedBytes`, `BufferLimitBytes`

### 9.2 Adaptive Control Loop (AIMD)
An independent, pure-logic [`control.AdaptiveController`](control/control.go) evaluates periodic snapshots (every $dt \approx 50\text{--}100\text{ms}$):
1. **Multiplicative Decrease:** If error rate exceeds threshold or latency $> 2\times$ baseline, halves concurrency limit (`limit = max(1, limit / 2)`) and applies cooldown.
2. **Additive Increase:** If error rate is healthy, latency $\le$ baseline, workers are saturated, and throughput rises $> 2\%$, increments limit (`limit = limit + 1`).
3. **Dynamic Buffer Budgeting:**
   - Downstream backpressure: Shrinks buffer limit toward `minBytes` to enforce upstream throttling.
   - Bursty healthy load (`fillRatio > 0.85`): Expands buffer limit by $+25\%$ up to `maxBytes`.
   - Idle pipeline (`fillRatio < 0.25`): Shrinks buffer limit by $-12.5\%$ to release memory.

---

## 10. Execution & Debugging Modes

`flowz` supports three distinct execution models for development and production:

| Mode | Concurrency | Dispatch Model | Primary Use Case |
| :--- | :--- | :--- | :--- |
| **Elastic Concurrent** | $1 \dots N$ Goroutines | Scheduler polls `RoutineDemand()` and runs workers concurrently up to `MaxRoutines`. | Production throughput across multi-core and cluster nodes. |
| **Single-Thread Cooperative** | Exactly 1 Goroutine | Scheduler configured with `MaxRoutines = 1`. Readiness gates prevent tasks from blocking. | Reproducing concurrency bugs, testing state machines, verifying race invariants. |
| **Synchronous Direct** | 0 Extra Goroutines | Lazy pull-based calls executed entirely on the caller's stack. | IDE step-debugging, Delve breakpoints, unified stack traces from source to sink. |

---

## 11. Observability (`observer`, `metric`)

`flowz` provides high-definition runtime visibility without logging library lock-in, screen corruption in TUI progress views, or hot-path element allocation overhead. The Span hierarchy itself represents the DAG topology.

### 11.1 Topological Coordinates (`StageInfo`)

Every node in the pipeline DAG carries explicit coordinates via [`observer.StageInfo`](observer/observer.go) (`ID`, `Index`, `Upstream`, `Downstream`).

### 11.2 Hierarchical Distributed Tracing (`Span`)

Tracing follows a 3-tier tree: **Pipeline $\rightarrow$ Stage $\rightarrow$ Split** via [`observer.Span`](observer/observer.go). Elements are never traced individually to guarantee zero heap allocations on hot loops:

```text
[ SpanTypePipeline ] (ID: "pipeline_run_01", Root Span)
   │
   ├── [ SpanTypeStage ] (ID: "stage_gcs_lister", Index: 0, Upstream: none)
   │      │
   │      ├── [ SpanTypeSplit ] (ID: "split_001", Items: 100, Parent: "stage_gcs_lister")
   │      └── [ SpanTypeSplit ] (ID: "split_002", Items: 100, Parent: "stage_gcs_lister")
   │
   └── [ SpanTypeStage ] (ID: "stage_cloudrun_resize", Index: 1, Upstream: ["stage_gcs_lister"])
          │
          ├── [ SpanTypeSplit ] (ID: "split_001", Items: 100, Parent: "stage_cloudrun_resize")
          └── [ SpanTypeSplit ] (ID: "split_002", Items: 100, Parent: "stage_cloudrun_resize")
```

- **W3C Distributed Context Propagation:** When remote cluster tasks dispatch HTTP/2 requests, they inject W3C `traceparent` headers derived from the active `Span`. In Cloud Trace or Datadog, remote execution appears as a child span under the orchestrator's split span.

### 11.3 Structured Logging & Context Accessors

Logging is completely decoupled from concrete log frameworks (`slog`, `zap`, `logrus`):
- **`observer.OnLog(ctx, entry)`:** Structured log events stamped with topological `StageInfo` and `SpanID`.
- **`observer.GetSpan(ctx)`:** Retrieves the active `Span` from context to attach domain attributes.
- **`observer.GetSnapshot(ctx)`:** Retrieves point-in-time telemetry snapshot from context.

---

## 12. Error Handling, Fault Recovery & Teardown

Error handling in `flowz` is transparent, minimal, and follows standard Go conventions:

> **Tasks can handle errors internally. If they do not, the error bubbles to the Scheduler, and the Scheduler fails the pipeline.**

```text
[ Error Occurs ] (e.g. malformed row, HTTP drop, DB timeout, or panic)
       │
       ▼
[ Task Execution (RunOne) ]
  Can the task handle it internally?
       ├── YES ──► (e.g. retry, reconnect, or resume from PartialHandledError) ──► Continues
       │
       └── NO (or exhausted retries)
             │
             ▼
[ Scheduler Catches Error ]
  1. Invokes internal Cancel() to signal all stages to halt
  2. Wakes blocked buffers (dynchan) and drops network sockets
  3. Awaits active workers via sync.WaitGroup
  4. Returns aggregated errors via errors.Join from Wait()
```

### 12.1 Task-Level Resumption & Ordering (`PartialHandledError`, `retry`)
Tasks are the sole decision boundary for error recovery:
- **Partial Resumption ([`flowz.PartialHandledError`](flowz/flowz.go)):** When processing an ordered stream, out-of-band split re-enqueueing destroys sequential integrity. If a remote worker or stream fails mid-split after processing $N$ elements, it returns `&PartialHandledError{HandledCount: N, Err: cause}`:
  1. The task catches `PartialHandledError` via `errors.As`.
  2. Advances its cursor by `HandledCount`.
  3. Retries the remaining elements within the **same active `RunOne` execution**, preserving strict stream ordering.
- **Context-Aware Retries ([`retry`](retry/retry.go)):** Tasks manage transient failures (HTTP 503, socket drops) using exponential backoff and jitter with [`retry.Do`](retry/retry.go) or [`retry.Poll`](retry/retry.go). Both primitives listen to `ctx.Done()`, unblocking immediately upon pipeline cancellation.

### 12.2 Central Panic Barrier & Enveloping (`internal/mustenvelop`)
Every worker goroutine dispatched by the `Scheduler` wraps `task.RunOne(ctx)` in an automatic panic recovery barrier:
- **Zero Boilerplate in Tasks:** Tasks focus purely on business logic and standard resource cleanup (`defer split.Close()`). Custom tasks do not need to implement `recover()`.
- **Automatic Process Protection:** Any uncaught panic (nil pointer dereference, bounds check, or assertion) is caught by the Scheduler caller loop before crashing the OS process.
- **Stage Attribution & Enveloping:** The Scheduler stamps the error with the stage name and envelopes it using [`mustenvelop.Envelop(ctx, panicErr)`](internal/mustenvelop/mustenvelop.go), producing an [`mustenvelop.EnvelopedError`](internal/mustenvelop/mustenvelop.go). If an error is already enveloped, `mustenvelop.Envelop` is idempotent and preserves the original origin coordinates.

### 12.3 Context Cancellation & Teardown Propagation
Context cancellation (`ctx context.Context`) is treated as a first-class primitive across all layers:

```text
[ Application Context (ctx) ]
       │
       ├──► 1. Scheduler: Halts new RunOne dispatches, awaits active workers via WaitGroup
       │
       ├──► 2. Buffer Layer (DynChan): context.AfterFunc triggers Broadcast(), waking blocked waiters
       │
       ├──► 3. Cursor Layer (Split/Pipe): split.Read() & ReadSplits() exit immediately on ctx.Err()
       │
       └──► 4. Cluster Layer (HTTP/2): Closes client socket, cancelling remote container compute
```

1. **Buffer Layer ([`dynchan.DynChan`](dynchan/dynchan.go)):** Blocked producers (`SendSplits`) and consumers (`ReadSplits`) attach a `context.AfterFunc`. Cancellation broadcasts on the condition variable, releasing waiters immediately.
2. **Cursor & Element Layer:** All batch read operations (`split.Read(ctx, dst)`) check `ctx.Err()` between batches, exiting the processing loop within milliseconds.
3. **Cluster Layer:** HTTP/2 streaming connections are tied directly to `ctx`. If cancelled, the client closes the TCP stream, terminating remote container compute and preventing runaway cloud costs.
4. **Scheduler Layer ([`scheduler.Scheduler`](scheduler/scheduler.go)):**
   - Discontinues new worker dispatches.
   - Allows in-flight `RunOne` operations to drain cleanly.
   - Aggregates multiple concurrent errors via `errors.Join`.
   - Returns aggregated errors or `ctx.Err()` from `Wait()`.
