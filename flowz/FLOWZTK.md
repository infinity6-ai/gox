# `flowztk` Architecture & Stage Inventory

`flowztk` provides a rich toolkit of stream operators, adapters, I/O bridges, and runnable tasks built on top of `flowz` core abstractions.

---

## 1. Foundational Engines (Low-Level Primitives)

These core engines form the structural foundation of the pipeline algebra:

| Engine Package | Abstraction | Topological Role | Concurrency & Execution Model |
| :--- | :--- | :--- | :--- |
| **`adapter/genflowz`** | `flowz.Pipe[O]` | **0-to-1 Origin:** Creates pull pipes from scratch (closures, iterators, I/O streams) | Synchronous pull on caller stack (0 background goroutines, 0 channel buffers) |
| **`adapter/chanflowz`** | `flowz.Pipe[O]` | **0-to-1 Origin:** Wraps Go receive channels (`<-chan T`) with `ReadinessAware` support | Synchronous pull on caller stack with channel backpressure |
| **`adapter/sliceflowz`** | `flowz.Pipe[O]` | **0-to-1 Origin:** Streams in-memory slices in vectorized splits | Synchronous pull on caller stack with zero background routines |
| **`flowztk/flowztktransform`** | `flowz.Pipe[O]` | **1-to-1 Unary Decorator:** Decorates an upstream pipe with lazy split & element hooks | Synchronous pull with vectorized zero-allocation lookahead buffering |
| **`flowztk/flowztktransformn`** | `flowz.Pipe[O]` | **N-to-1 Multi-Input:** Coordinated multi-stream lockstep (`ReadinessAll`) and fan-in (`ReadinessAny`) | Barrier and arbitrated co-readiness pull engine |
| **`flowz/task` (`task.Base`)** | `task.Task` | **Active Scheduled Task:** Background worker routines orchestrated by `scheduler.Scheduler` | Multi-goroutine worker pool with backpressure via `dynchan.DynChan` |

---

## 2. Pull Transforms & Stage Adapters (Zero-Goroutine Pipes)

These stages are pull-based and execute directly on the consumer's call stack without spawning uncoordinated goroutines or allocating channel buffers:

| Package | Key Functions | Underlying Engine | Description |
| :--- | :--- | :---: | :--- |
| **`flowztkzip`** | `Zip2`, `Zip3`, `Zip` | **`flowztktransformn.New`** | Deadlock-free lockstep stream pairing across 2, 3, or N input pipes |
| **`flowztkzipsplit`** | `New` | Custom `zipSplitPipe` | N-way lockstep stream zipping across split boundaries with longest termination, optional padding/truncation, and lifecycle hooks |
| **`flowztkio`** | `Lines` | **`genflowz.FromFunc`** | Pure pull-based `bufio.Scanner` text line generator without background tasks |
| **`flowztkfszfind`** | `Find` | **`genflowz.New`** | Pure pull-based recursive directory finder streaming local disk (`file://`) and cloud (`gs://`) into `Pipe[*fsz.FileStat]` without background goroutines |
| **`flowztkfszreadchunk`** | `New` | **`flowztktransform.New`** | Pull-based streaming chunk reader from `Pipe[*urlz.Url]` via `fsz.Read` |
| **`flowztkdeserial`** | `New` | **`flowztktransform.New`** | Pull-based byte chunk deserializer converting `Pipe[flowztkfszreadchunk.Chunk]` into `Pipe[T]` with per-URL format auto-discovery |
| **`flowztkfszreadtable`** | `Read` | **`genflowz.New` + `flowztktransform.New`** | Pull-based partitioned table reader streaming typed `Element[T]` with File metadata and Hive partition keys |
| **`flowztkfszwrite`** | `New` | **`flowztktransform.New`** | Pull-based streaming writer emitting elements to per-split files via `fsz.Upload` |
| **`flowztkfszwritetable`** | `New` | **`flowztktransform.New`** | Pull-based streaming writer partitioning elements into Hive partition files per split |
| **`flowztkmap`** | `Map`, `MapOptional` | **`flowztktransform.New`** | 1-to-1 element projection and optional filtering |
| **`flowztkkey`** | `Map`, `KeyBy`, `KeyByOptional` | **`flowztktransform.New`** | Context- and error-aware key mapping and key extraction producing `KV[K, T]` pairs |
| **`flowztkfilter`** | `Filter` | **`flowztktransform.New`** | Lazy predicate-based element filtering |
| **`flowztkflatmap`** | `FlatMap` | **`flowztktransform.New`** | 1-to-N element flattening |
| **`flowztktap`** | `Tap` | **`flowztktransform.New`** | Transparent side-effect inspector on element streams |
| **`flowztkwindow`** | `New`, `Tumbling`, `Sliding` | **`flowztktransform.New`** | Stateful element windowing and accumulator reductions with split-level lifecycle hooks (`BeginSplit`, `AccSplit`, `EndSplit`, `CloseSplit`) |
| **`flowztkmerge`** | `Merge` | Custom `MergePipe` | Round-robin non-blocking multiplexer for homogeneous streams (split pointer routing) |
| **`flowztkmergesplit`** | `Single` | Custom `SinglePipe` | Sequentially coalesces all splits across all input pipes into a single Pipe emitting exactly one Split |
| **`flowztkbroadcast`** | `Broadcast` | Custom `BroadcastBroadcaster` | Split-level fan-out duplicating upstream stream into 2 independent pipes |
| **`flowztkbuffer`** | `Buffer` | Direct `dynchan.DynChan` | In-flight byte-bounded burst smoothing buffer between stages |
| **`flowztkreconfig`** | `Reconfig` | Custom `reconfigPipe` | Reconfigures pipe and split metadata (ordering guarantees, split count, element totals) without element transformation overhead |
| **`flowztksortchunk`** | `New` | Custom `sortchunkPipe` | Slices input splits into `MaxMemory` in-memory sorted chunk splits |
| **`flowztkreducechunk`** | `New` | Custom `reducechunkPipe` | Slices input splits into `MaxMemory` in-memory sorted and locally pre-reduced chunk splits |
| **`flowztkkeyreducechunk`** | `New` | **`flowztkreducechunk.New`** | Bounded-memory sorted and pre-reduced chunking for `KV[K, V]` pairs |
| **`flowztkkway`** | `KWay`, `KWayN` | Custom `kwayPipe` + `kwaySplit` | Merges all splits of a pipe (`KWay`) or multiple pipes (`KWayN`) into 1 globally sorted split via min-heap |
| **`flowztksqlite`** | `Query`, `Table` | **`genflowz.New`** | Pull-based streaming query generator executing SQL queries against an SQLite database into `Pipe[map[string]any]` |

---

## 3. Active Sinks & Scheduled Tasks (`task.Task` + `task.Base`)

These stages manage active background worker routines registered with and scheduled by `scheduler.Scheduler`:

| Package | Key Functions | Underlying Primitives | Description |
| :--- | :--- | :---: | :--- |
| **`flowztkcollect`** | `New` (`Collector`), `Collect`, `First` | `task.Base` | Drains upstream pipe into an in-memory slice or extracts the first element |
| **`flowztktmp`** | `New`, `Stage` | `task.Base` + `Factory` | Drains pipe into temporary memory/disk storage and returns a replayable split-preserving Factory |
| **`flowztktmptable`** | `New` | `task.Base` + `Factory` | Drains pipe into temporary Hive-partitioned table files on disk and returns a replayable Factory with `Elements()` and `Chunks()` |
| **`flowztksort`** | `New` | Composite (`sortchunk` + `tmp` + `kway`) | End-to-end bounded-memory external sort spilling to disk and K-way merging into 1 sorted pipe |
| **`flowztkreduce`** | `New` | Composite (`reducechunk` + `tmp` + `kway`) | End-to-end bounded-memory external reduction spilling to disk and K-way merging with Phase 2 streaming reduction |
| **`flowztkkeyreduce`** | `New` | **`flowztkreduce.New`** | Bounded-memory external key-value reduction spilling to disk for `KV[K, V]` pairs |
| **`flowztkkeygroupmem`** | `Group`, `Reduce` | `task.Base` + `PipeWriter` | In-memory key-partitioned grouping and stateful reductions |
| **`flowztkresplit`** | `Resplit`, `ResplitHash`, `ResplitBalance`, `ResplitRandom`, `New` | `task.Base` + `PipeWriter` | Re-partitions stream elements into $N$ output splits via hash, round-robin, or custom routing |
| **`flowztktopn`** | `TopN`, `New` | `task.Base` + `PipeWriter` | Global top-N selection accumulating and sorting elements |
| **`flowztkchan`** | `ToChan` | `task.Base` | Drains pipe elements into native Go receive channels (`chan<- T`) |
| **`flowztkcluster`** | `NewTask` | `task.Base` + Frame IO | Distributes work splits over network frames to remote cluster workers |
| **`flowztkcloudrun`** | `NewTask` | `task.Base` + HTTP/2 | Dispatches work splits over HTTP to Google Cloud Run instances |
| **`flowztkmsgz`** | `PullLimited`, `Ack` | `task.Base` + `PipeWriter` | Message queue stages: `PullLimited` polls up to $N$ messages from `msgz.Puller`; `Ack` batches and commits message acknowledgments |
| **`flowztksqlite`** | `NewCreate` (`Create`), `Dump` | `task.Base` + `database/sql` | Bulk SQLite database generator streaming multiple table pipes with tuning pragmas, and `Dump` table exporter to JSON lines via `fszjson.Upload` |

---

## 4. Architectural Patterns & Best Practices

1. **Pull-First Default:**
   Always prefer pull-based decorators (`genflowz`, `flowztktransform`, `flowztktransformn`) over active `task.Task` stages when data can be processed on the caller's stack. Pull stages require zero scheduler overhead, allocate no background goroutines, and provide natural synchronous backpressure.
2. **Buffer When Decoupling I/O and CPU:**
   If a pull source performs slow I/O (e.g. disk or network) and downstream processing is CPU-bound, insert `flowztkbuffer.Buffer(...)` to allow pre-fetching up to `MaxBytes` without turning the stage into a complex `task.Task`.
3. **Deadlock Immunity via Co-Readiness (`ReadinessAll`):**
   Multi-input stages that require lockstep correlation (`Zip`) must use `ReadinessAll` so `IsReadyNewSplits()` returns 0 if any active branch is empty, preventing worker threads from blocking and deadlocking single-threaded runs (`MaxRoutines = 1`).
4. **Refactoring History & Design Invariants:**
   - **Unary Transforms Purely on `flowztktransform` (Option B Complete):** `flowztkmap`, `flowztkfilter`, `flowztkflatmap`, and `flowztktap` now purely operate at the `flowz.Pipe[T]` abstraction via `flowztktransform.New`. All legacy standalone `Split` functions and redundant custom structs (`MapSplit`, `MapOptSplit`, `FilterSplit`, `FlatMapSplit`, `TapSplit`) have been completely deleted, eliminating over 800 lines of boilerplate with zero duplicated `MemoryFetcher` logic.
   - **Multi-Input Coordination on `flowztktransformn`:** `flowztkzip` (`Zip2`, `Zip3`, `Zip`) is built on top of `flowztktransformn.New`, enforcing deadlock-free barrier co-readiness.
   - **Global External Sort via `flowztkkway`:** `flowztkkway` (`KWay`, `KWayN`) provides true external stream sorting across arbitrary split topologies and multi-pipe inputs with $O(K \times \text{batchSize})$ memory, completely replacing legacy lockstep K-way merge.
   - **Pure Pull-Based I/O on `genflowz`:** `flowztkio.Lines` provides a synchronous pull generator on `genflowz.FromFunc`, requiring 0 background goroutines and 0 channel buffers.
   - **Split-Level Pointer Routing:** `flowztkmerge` explicitly retains custom split-level pointer routing for maximum throughput without opening splits.
