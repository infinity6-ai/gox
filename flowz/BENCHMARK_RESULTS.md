# `flowz` Benchmark Results: `flowz` vs. PySpark

This report documents the empirical benchmark results comparing `flowz` with **PySpark (v3.5.1 on OpenJDK 17)** executing under identical containerized cgroup hardware constraints.

---

## 1. Test Environment & Hardware Constraints

Both engines were executed in independent container runs using the unified image built from `flowz/Dockerfile.benchmark`.

| Parameter | Value |
| :--- | :--- |
| **Operating System** | Linux 6.x (x86_64) |
| **Container Engine** | Docker 29.2.1 |
| **CPU Ceiling** | `--cpus=4.0` (pinned to 4 cores) |
| **Memory Ceiling** | `--memory=4g --memory-swap=4g` (strict 4 GB RAM, swap disabled) |
| **Go Version** | go1.26.1 (statically compiled, `CGO_ENABLED=0`) |
| **PySpark Version** | 3.5.1 (Python 3.12, OpenJDK 17 headless) |
| **Dataset** | 100 MB deterministic text (104,857,632 bytes, generated via `datagen --seed 42`) |

---

## 2. Scenario 1: Streaming WordCount & Top-N Aggregation

### Workload Description
- Stream lines from disk (100 MB text).
- Tokenize by whitespace into words and lowercase normalize.
- Aggregate counts by word in parallel across 4 worker routines/cores.
- Rank and retain the Top 100 most frequent words, ordered by `Count DESC, Word ASC`.
- Output top results in standard TSV format (`{word}\t{count}`).

---

## 3. Results Summary

### Comparative Performance Table (100 MB Dataset)

| Metric | `flowz` (Go) | PySpark (Python + JVM) | Difference (`flowz` vs PySpark) |
| :--- | :--- | :--- | :--- |
| **In-Pipeline Compute Time** | **0.942s** (941.9ms) | **3.571s** (3,570.7ms) | **3.8x faster** |
| **Total Container Wall-Clock** | **0.95s** | **6.48s** | **6.8x faster** |
| **cgroups v2 Peak Memory** | **18 MB** (19,570,688 B) | **1,061 MB** (1,112,674,304 B) | **59x less memory** |
| **Peak Resident Set Size (RSS)** | **11.2 MB** (11,232 KB) | **27.4 MB** (Python driver) + JVM Heap | Zero JVM memory footprint |
| **CPU Utilization** | **315%** | **2%** (driver) / worker threads | High multi-core efficiency |
| **Output Correctness** | Exact Match | Exact Match | **100% Identical Top-100 results** |

---

## 4. Key Takeaways

1. **Memory Efficiency (59x Less Memory):**
   - `flowz` consumed only **18 MB** peak memory across the entire 100 MB pipeline execution.
   - PySpark consumed **1,061 MB (1.06 GB)** for the exact same dataset due to JVM heap sizing, Py4J IPC buffers, and Java object boxing.
   - `flowz`'s byte-bounded ring buffers (`dynchan.DynChan`) and caller-reusable slices completely eliminated memory bloat and garbage collector pauses.

2. **Compute Latency (3.8x to 6.8x Faster):**
   - Inside the pipeline, `flowz` completed the tokenization, parallel reduction, and top-N ranking in **941ms**, compared to **3,571ms** for PySpark.
   - Including container startup and driver initialization, `flowz` completed in **0.95s** wall-clock time vs. **6.48s** for PySpark.

3. **Output Verification:**
   - Both engines produced identical top words and identical occurrence counts on the deterministic dataset:
     - Rank 1: `i` (170,584 occurrences)
     - Rank 2: `she` (170,400 occurrences)
     - Rank 3: `in` (170,365 occurrences)
     - Rank 4: `which` (170,231 occurrences)
     - Rank 5: `all` (170,202 occurrences)
     - ...
     - Rank 100: `you` (169,010 occurrences)

---

## 5. How to Reproduce

To reproduce these results on any Linux machine with Docker:

```bash
# 1. Update/build benchmark image and prepare datasets
./build.sh comp flowz benchmark update

# 2. Execute benchmark comparison under cgroup constraints
./build.sh comp flowz benchmark run

# 3. Run with a specific scenario name (optional)
./build.sh comp flowz benchmark run scenario1_wordcount
```
