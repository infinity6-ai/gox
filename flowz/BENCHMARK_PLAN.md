# `flowz` Benchmark Plan: `flowz` vs. PySpark & Stream Competitors

This document outlines the architecture, implementation roadmap, and execution protocol for benchmarking `flowz` against PySpark (and other stream/pipeline engines) under strict hardware and resource constraints.

---

## 1. Executive Summary & Goals

The primary goal is an **apples-to-apples, reproducible, resource-bounded benchmark** comparing `flowz` with PySpark on identical workloads and identical hardware.

### Key Evaluation Criteria
1. **Wall-Clock Latency & Throughput:** End-to-end execution time and items processed per second.
2. **Peak Memory Footprint (Resident Set Size):** Maximum physical RAM allocated during execution (measured via Linux cgroups and GNU `/usr/bin/time -v`).
3. **Behavior Under Memory Limits (OOM Resistance):** Verifying that `flowz`'s byte-bounded ring buffers (`dynchan.DynChan`) execute reliably within tight RAM ceilings (e.g. 1GB–4GB) where competitors crash with `OutOfMemoryError`.
4. **CPU Efficiency:** User vs. System CPU time and multi-core scaling efficiency.

---

## 2. Architecture & Directory Layout

All benchmark code resides in `flowz/internal/benchmark/` with a single unified container definition at `flowz/Dockerfile.benchmark`:

```text
flowz/
├── Dockerfile.benchmark                 # Single multi-stage image (Go binaries + PySpark + Java)
├── BENCHMARK_PLAN.md                    # This specification and roadmap
└── internal/
    └── benchmark/
        ├── entrypoint.sh                # Container entrypoint wrapping execution in timing & telemetry
        ├── datagen/                     # Synthetic test dataset generator
        │   └── main.go
        ├── data/                        # Host-cached dataset directory (mounted into containers, git-ignored)
        │   └── .gitignore
        ├── helper/                      # Shared Go and Python benchmark helpers
        │   ├── pyhelper/                # Python helpers (Spark builder, warm-up runner, timers)
        │   │   └── spark_bench.py
        │   └── gohelper/                # Go helpers (reporters, timers)
        │       └── gohelper.go
        └── scenario/
            ├── scenario1_wordcount/     # Scenario 1: Streaming WordCount & Top-N aggregation
            │   ├── main.go              # flowz implementation
            │   └── main.py              # PySpark implementation
            └── scenario2_filter_agg/    # Scenario 2: High-throughput filter, transform & windowing
                ├── main.go
                └── main.py
```

---

## 3. Build Tool Integration (`./build.sh comp flowz benchmark`)

The benchmark workflow is orchestrated through the monorepo's `_build` CLI:

### Commands
- **`./build.sh comp flowz benchmark update`**
  1. Verifies/generates synthetic test datasets using `datagen`.
  2. Builds the unified Docker image: `flowz-benchmark:latest`.
- **`./build.sh comp flowz benchmark run [-- <scenario>]`**
  1. Depends on `benchmark update` (automatically builds image and data if absent).
  2. Executes `flowz` inside a resource-constrained container (`--cpus="4.0" --memory="4g"`).
  3. Executes `pyspark` inside an identical resource-constrained container.
  4. Verifies output correctness between both engines.
  5. Displays a side-by-side performance & memory report.

---

## 4. Normalization & Measurement Protocol

To ensure fairness and eliminate unfair JVM/driver initialization penalties:

1. **In-Process vs. Wall-Clock Metrics:**
   - Both `main.go` and `main.py` record internal monotonic execution duration (`time.Now()` / `time.perf_counter()`).
   - PySpark runs one warm-up iteration to trigger JVM classloading and HotSpot JIT compilation before measured iterations begin.
   - The outer container measures total wall-clock time and Peak RSS via GNU `/usr/bin/time -v`.
2. **Equal Core Allocation:**
   - Docker container is pinned via `--cpus="4.0"`.
   - `flowz` scheduler configured with `MaxRoutines: 4`.
   - PySpark configured with `.master("local[4]")`.
3. **Data Pre-generation:**
   - Datasets are generated once on the host and mounted read-only into `/data:ro` to prevent disk generation time from skewing pipeline metrics.

---

## 5. Phased Implementation Roadmap

### Phase 1: Host Scaffolding & Data Generator (Steps to Do First)
- [x] **Step 1.1:** Add `flowz/internal/benchmark/data/.gitignore` to ignore large generated test data files.
- [x] **Step 1.2:** Implement `flowz/internal/benchmark/datagen/main.go` supporting:
  - `--size-mb <int>` (generate synthetic line/text data of exact size, e.g. 100MB, 1GB, 4GB).
  - `--format <text|ndjson|csv>`.
  - Deterministic pseudo-random generation for exact reproducibility.

### Phase 2: Scenario 1 Implementation (WordCount & Top-N)
- [x] **Step 2.1:** Implement `flowz/internal/benchmark/scenario/scenario1_wordcount/main.go`:
  - Uses `flowztkio.Lines` for disk streaming.
  - `flowztkflatmap` for whitespace tokenization.
  - `flowztkkey` for key mapping.
  - `flowztkkeygroupmem.Reduce` for frequency accumulation.
  - `flowztktopn.TopN` for finding top 100 words.
  - Dumps results to a deterministic output format for validation.
- [x] **Step 2.2:** Implement `flowz/internal/benchmark/scenario/scenario1_wordcount/main.py`:
  - PySpark DataFrame/RDD equivalent pipeline.
  - Warm-up iteration + measured iterations.
  - Dumps results to identical output format for validation.

### Phase 3: Container Definition & Runner Entrypoint
- [x] **Step 3.1:** Implement `flowz/internal/benchmark/entrypoint.sh`:
  - Dispatches scenario name (`scenario1_wordcount`) and engine (`flowz` vs `pyspark`).
  - Wraps execution with `/usr/bin/time -v`.
  - Captures cgroup peak memory if available (`/sys/fs/cgroup/memory.peak`).
- [x] **Step 3.2:** Implement `flowz/Dockerfile.benchmark`:
  - Multi-stage build compiling all Go scenario binaries from monorepo root.
  - Installs Python 3.12, OpenJDK 17 headless, PySpark 3.5.x, GNU `time`, and `procps`.
  - Sets `ENTRYPOINT ["/bench/entrypoint.sh"]`.

### Phase 4: `_build` CLI Integration
- [x] **Step 4.1:** In `_build/internal/comps/comps.go`:
  - Add `HasBenchmark(repoDir, comp string) bool` checking for `Dockerfile.benchmark`.
- [x] **Step 4.2:** In `_build/internal/tasks/tasks_benchmark.go`:
  - Add `BenchmarkUpdate(r *execllel.Runner, repoDir, comp string)`.
  - Add `BenchmarkRun(r *execllel.Runner, repoDir, comp string, args []string)`.
- [x] **Step 4.3:** In `_build/internal/builder/builder.go`:
  - Wire `comp <name> benchmark update` and `comp <name> benchmark run`.
  - Wire `DependsOn(updatePipe)` to `runPipe`.

### Phase 5: Verification & Initial Run
- [ ] **Step 5.1:** Execute `./build.sh comp flowz benchmark update` and verify image build and dataset creation.
- [ ] **Step 5.2:** Execute `./build.sh comp flowz benchmark run` and capture baseline metrics.
- [ ] **Step 5.3:** Document baseline results and memory usage in `flowz/BENCHMARK_RESULTS.md`.
