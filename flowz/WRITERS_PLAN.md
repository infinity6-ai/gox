# `flowz` Writers Architecture & Roadmap

This document outlines the architectural plan and inventory for the Writer stack in `flowz`, mirroring the design of the Reader stack (`flowztkfszfind`, `flowztkfszreadchunk`, `flowztkdeserial`, `flowztkfszreadtable`).

---

## 1. Architectural Symmetry: Reader vs. Writer Stack

```
Read Stack (Pull)                                Write Stack (Pull & Active Tasks)
───────────────────────────────────────────────────────────────────────────────────────
flowztkfszfind     (*Url -> FileStat)            flowztkfszwrite     (T -> FileStat)
flowztkfszreadchunk(*Url -> Chunk)               flowztkserial       (T -> Chunk)
flowztkdeserial    (Chunk -> T)                  flowztkfszwritetable(Element[T] -> File)
flowztkfszreadtable(*Url -> Element[T])
```

---

## 2. Inventory & Status

| Package | Abstraction | Topological Role | Engine | Input $\to$ Output | Status |
| :--- | :--- | :--- | :---: | :--- | :---: |
| **`flowztkfszwrite`** | `flowz.Pipe[*fsz.FileStat]` | **Streaming File Sink:** Writes any stream `T` to `fsz` storage per split | `flowztktransform.New` | `Pipe[T]` $\to$ `Pipe[*fsz.FileStat]` | **Done** |
| **`flowztkfszwritetable`** | `flowz.Pipe[*File]` | **Partitioned Table Writer:** Writes table partitions with Hive key routing | `flowztktransform.New` | `Pipe[T]` $\to$ `Pipe[*File]` | **Planned** |
| **`flowztkserial`** | `flowz.Pipe[Chunk]` | **Format Serializer:** Pure format & compression encoder | `flowztktransform.New` | `Pipe[T]` $\to$ `Pipe[Chunk]` | **Planned** |
| **Terminal Helpers** | `[]*fsz.FileStat`, `[]*File` | **One-Line Execution:** Scheduled execution via `scheduler.Scheduler` | `flowztkcollect` | Context + SchedOpts | **Planned** |

---

## 3. Component Specifications

### 3.1 `flowztkfszwrite` (Completed)
- **Location:** `flowz/flowztk/flowztkfsz/flowztkfszwrite/`
- **Canonical Entry Point:** `New[T any](in flowz.Pipe[T], opts Options[T]) flowz.Pipe[*fsz.FileStat]`
- **Capabilities:**
  - Handles raw byte chunks (`flowziochunk.Chunk`, `flowztkfszreadchunk.Chunk`, `[]byte`) and typed records (`T`).
  - Pre-reads up to `TapCount` items and passes them to `opts.Split(ctx, splitIndex, tap)`.
  - Supports cleanly skipping splits when `Split` returns `nil` (e.g. empty splits).
  - Automatically resolves format coders and compression decorators via `flowzio.ByExt[T]` or caller-provided `file.Serializer`.
  - Streams data through `io.Pipe()` into `fsz.Upload` on caller stack with zero goroutine leaks and cooperative cancellation.

---

### 3.2 `flowztkfszwritetable` (Next Priority)
Direct counterpart to `flowztkfszreadtable`.

- **Location:** `flowz/flowztk/flowztkfsz/flowztkfszwritetable/`
- **Canonical Entry Point:** `Write[T any](in flowz.Pipe[T], u *urlz.Url, opts Options[T]) flowz.Pipe[*File]`
- **Options:**
  - `Extension string`: Output extension and compression (e.g. `.ndjson.gz`, `.csv`, `.parquet`).
  - `Partition func(ctx context.Context, item T) (*hivepartz.HiveParts, error)`: Extracts Hive partition keys per item.
  - `Namer func(splitIndex int, fileIndex int) string`: Customizes part file name (default `part-%05d.<ext>`).
  - `Headers http.Header`: Storage headers for upload.
  - `OnError func(u *urlz.Url, err error) error`: Error suppression/handling.
- **Output:**
  ```go
  type File struct {
      Stat   *fsz.FileStat
      Parts  *hivepartz.HiveParts
      Suffix *pathz.Path
  }
  ```

---

### 3.3 `flowztkserial`
Direct counterpart to `flowztkdeserial`.

- **Location:** `flowz/flowztk/flowztkserial/`
- **Canonical Entry Point:** `New[T any](in flowz.Pipe[T], opts Options[T]) flowz.Pipe[flowziochunk.Chunk]`
- **Role:** Pull-based format and compression serializer converting typed records `T` into streamable raw byte chunks (`Chunk`) for in-memory, network, or inter-stage transport without storage dependencies.
- **Options:**
  - `Format string`: File extension or format name (e.g. `ndjson.gz`, `csv`, `json`).
  - `ChunkSize int`: Maximum size per byte chunk (defaults to 64KB).
  - `Serializer *flowzio.Serializer[T]`: Optional explicit serializer override.

---

### 3.4 Terminal Execution Sinks
Convenience one-line execution helpers utilizing `scheduler.Scheduler` and `flowztkcollect`:

```go
// Direct storage sink
func WriteAll[T any](ctx context.Context, in flowz.Pipe[T], opts Options[T], schedOpts scheduler.Options) ([]*fsz.FileStat, error)

// Table storage sink
func WriteTableAll[T any](ctx context.Context, in flowz.Pipe[T], u *urlz.Url, opts Options[T], schedOpts scheduler.Options) ([]*File, error)
```
