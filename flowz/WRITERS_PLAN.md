# `flowz` Writers Architecture & Roadmap

This document outlines the architectural plan and inventory for the Writer stack in `flowz`, mirroring the design of the Reader stack (`flowztkfszfind`, `flowztkfszreadchunk`, `flowztkdeserial`, `flowztkfszreadtable`).

---

## 1. Architectural Symmetry: Reader vs. Writer Stack

```
Read Stack (Pull)                                      Write Stack (Pull & Transform)
────────────────────────────────────────────────────────────────────────────────────────────────
flowztkfszfind       (*Url -> *FileStat)               flowztkfszwrite      (T / Chunk -> *FileStat)
flowztkfszreadchunk  (*Url -> Chunk)                   flowztkserial        (T -> Chunk)
flowztkdeserial      (Chunk -> T)                      flowztkfszwritetable (T -> *TableFile)
flowztkfszreadtable  (*Url -> Element[T])
```

- **Format & Codec Layer**: `flowztkdeserial` (`Chunk -> T`) $\leftrightarrow$ `flowztkserial` (`T -> Chunk`)
- **Storage Streaming Layer**: `flowztkfszreadchunk` (`*Url -> Chunk`) $\leftrightarrow$ `flowztkfszwrite` (`T / Chunk -> *FileStat`)
- **Partitioned Table Layer**: `flowztkfszreadtable` (`*Url -> Element[T]`) $\leftrightarrow$ `flowztkfszwritetable` (`T -> *TableFile`)
- **Discovery / Metadata**: `flowztkfszfind` generates `*FileStat` on discovery; `flowztkfszwrite` emits `*FileStat` on upload completion.

---

## 2. Inventory & Status

| Package | Abstraction | Topological Role | Engine | Input $\to$ Output | Status |
| :--- | :--- | :--- | :---: | :--- | :---: |
| **`flowztkfszwrite`** | `flowz.Pipe[*fsz.FileStat]` | **Streaming File Sink:** Writes stream `T` or `Chunk` to `fsz` storage per split | `flowztktransform.New` | `Pipe[T]` $\to$ `Pipe[*fsz.FileStat]` | **Done** |
| **`flowztkfszwritetable`** | `flowz.Pipe[*TableFile]` | **Partitioned Table Writer:** Routes partitions with Hive keys and writes files | `flowztktransform.New` | `Pipe[T]` $\to$ `Pipe[*TableFile]` | **Done** |
| **`flowztkserial`** | `flowz.Pipe[Chunk]` | **Format Serializer:** Pure format & compression encoder | `flowztktransform.New` | `Pipe[T]` $\to$ `Pipe[Chunk]` | **Planned** |

*Note: In accordance with `flowz/GEMINI.md` conventions ("No Redundant Aliases or Overloads"), terminal execution is handled canonically via `flowztkcollect.Collect` rather than package-specific `WriteAll` convenience wrappers.*

---

## 3. Component Specifications

### 3.1 `flowztkfszwrite` (Completed)
- **Location:** `flowz/flowztk/flowztkfsz/flowztkfszwrite/`
- **Canonical Entry Point:** `New[T any](in flowz.Pipe[T], opts Options[T]) flowz.Pipe[*fsz.FileStat]`
- **Model:** 1-to-1 mapping between input splits and destination files. Each split produces exactly one `*fsz.FileStat` (or zero if skipped).
- **Configuration Structs:**
  ```go
  type File[T any] struct {
      Url        *urlz.Url
      Header     http.Header
      Serializer *flowzio.Serializer[T]
  }

  type Options[T any] struct {
      Name     string
      TapCount int
      Split    func(ctx context.Context, splitIndex int, tap []T) (*File[T], error)
      OnError  func(u *urlz.Url, err error) error
  }
  ```
- **Capabilities:**
  - Handles raw byte chunks (`flowziochunk.Chunk`, `flowztkfszreadchunk.Chunk`, `[]byte`, `interface{ ChunkData() []byte }`) and typed records (`T`).
  - Pre-reads up to `TapCount` items and passes them to `opts.Split(ctx, splitIndex, tap)` for dynamic destination routing and header inspection.
  - Cleanly skips splits when `Split` returns `nil` or `File.Url == nil`.
  - Automatically resolves format coders and compression decorators via `flowzio.ByExt[T]` or caller-provided `file.Serializer`.
  - Streams data through `io.Pipe()` into `fsz.Upload` on caller stack with zero goroutine leaks and cooperative cancellation.
  - Fail-fast duplicate URL collision protection across sequential and concurrent splits (`seenUrls sync.Map`).
  - Integrated live telemetry metrics (`ElementsIn`, `ElementsOut`, `BytesOut`, `InFlight`, `TotalElements` inherited from upstream pipe or reconfigured via `flowztkreconfig`).

---

### 3.2 `flowztkfszwritetable` (Completed)
Direct counterpart to `flowztkfszreadtable`.

- **Location:** `flowz/flowztk/flowztkfsz/flowztkfszwritetable/`
- **Canonical Entry Point:** `New[T any](in flowz.Pipe[T], u *urlz.Url, opts Options[T]) flowz.Pipe[*TableFile]`
- **Architectural Composition:**
  Composes `flowztkresplit` and `flowztkfszwrite`:
  1. **Routing**: If records are not already partitioned by split, extracts Hive partition keys via `opts.Partition(ctx, item)` and routes them into bucketed splits using `flowztkresplit`.
  2. **Writing**: Consumes partition splits via `flowztkfszwrite.New`, dynamically constructing destination paths using the base URL, resolved Hive keys, and a customizable naming template.
- **Options:**
  - `Name string`: Custom stage identifier.
  - `Extension string`: Output extension and compression (e.g. `.ndjson.gz`, `.csv`, `.parquet`).
  - `Partition func(ctx context.Context, item T) (*hivepartz.HiveParts, error)`: Extracts Hive partition keys per item.
  - `Namer func(splitIndex int, parts *hivepartz.HiveParts) string`: Customizes part file name (defaults to `part-%05d.<ext>`).
  - `Header http.Header`: Storage headers for upload.
  - `MaxConcurrency flowz.Concurrency`: Worker routine limit for partitioning.
  - `OnError func(u *urlz.Url, err error) error`: Error suppression/handling.
- **Output:**
  ```go
  type TableFile struct {
      Stat   *fsz.FileStat
      Parts  *hivepartz.HiveParts
      Suffix *pathz.Path
  }
  ```
  *(Named `TableFile` to avoid naming collision with `flowztkfszwrite.File[T]` configuration descriptor).*

---

### 3.3 `flowztkserial`
Direct counterpart to `flowztkdeserial`.

- **Location:** `flowz/flowztk/flowztkserial/`
- **Canonical Entry Point:** `New[T any](in flowz.Pipe[T], opts Options[T]) flowz.Pipe[flowziochunk.Chunk]`
- **Role:** Pull-based format and compression serializer converting typed records `T` into streamable raw byte chunks (`Chunk`) for in-memory, network, or inter-stage transport without storage dependencies.
- **Options:**
  - `Name string`: Custom stage identifier.
  - `Format string`: File extension or format name (e.g. `ndjson.gz`, `csv`, `json`).
  - `ChunkSize int`: Maximum size per byte chunk (defaults to 64KB).
  - `Serializer *flowzio.Serializer[T]`: Optional explicit serializer override.
  - `OnError func(err error) error`: Error suppression/handling.

---

### 3.4 Pipeline Execution
Per `flowz/GEMINI.md` API conventions, pipelines are collected and executed canonically using `flowztkcollect.Collect`:

```go
stats, err := flowztkcollect.Collect(ctx, writePipe, scheduler.Options{
    MaxRoutines: maxRoutines,
    Observer:    obs,
})
```
