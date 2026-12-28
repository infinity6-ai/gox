#!/usr/bin/env bash
set -e

SCENARIO="${1:-scenario1_wordcount}"
ENGINE="${2:-flowz}"
DATASET="${3:-/data/dataset.txt}"
shift 3 2>/dev/null || shift $# 2>/dev/null || true

echo "================================================================"
echo "  Flowz Benchmark Runner"
echo "  Scenario : ${SCENARIO}"
echo "  Engine   : ${ENGINE}"
echo "  Dataset  : ${DATASET}"
echo "================================================================"

if [ ! -f "$DATASET" ]; then
  echo "Warning: Dataset file '$DATASET' not found!" >&2
  echo "Make sure the host data directory is mounted with -v /host/path:/data:ro" >&2
fi

BIN_TARGET="/bench/bin/${SCENARIO}_flowz"
PY_TARGET="/bench/scenario/${SCENARIO}/main.py"
METRICS_DIR="/bench/metrics"
mkdir -p "$METRICS_DIR" 2>/dev/null || true

OUT_FILE="${METRICS_DIR}/${SCENARIO}_${ENGINE}.tsv"
METRICS_FILE="${METRICS_DIR}/${SCENARIO}_${ENGINE}.json"
TIME_LOG="${METRICS_DIR}/${SCENARIO}_${ENGINE}_time.txt"

START_TIME=$(date +%s%N)

case "$ENGINE" in
  flowz)
    if [ ! -f "$BIN_TARGET" ]; then
      echo "Error: Binary not found at $BIN_TARGET" >&2
      exit 1
    fi
    echo "[runner] Starting flowz executable under /usr/bin/time..."
    /usr/bin/time -v -o "$TIME_LOG" "$BIN_TARGET" "$DATASET" --output "$OUT_FILE" --metrics-file "$METRICS_FILE" "$@"
    echo "[runner] Results written to $OUT_FILE ($(wc -l < "$OUT_FILE" | tr -d ' ') items)"
    cat "$TIME_LOG"
    ;;

  pyspark|spark|python)
    if [ ! -f "$PY_TARGET" ]; then
      echo "Error: Python script not found at $PY_TARGET" >&2
      exit 1
    fi
    echo "[runner] Starting PySpark script under /usr/bin/time..."
    /usr/bin/time -v -o "$TIME_LOG" python3 "$PY_TARGET" "$DATASET" --output "$OUT_FILE" --metrics-file "$METRICS_FILE" "$@"
    echo "[runner] Results written to $OUT_FILE ($(wc -l < "$OUT_FILE" | tr -d ' ') items)"
    cat "$TIME_LOG"
    ;;

  bash|sh)
    exec /bin/bash "$@"
    ;;

  *)
    echo "Error: Unknown engine '$ENGINE'. Expected 'flowz' or 'pyspark'." >&2
    exit 1
    ;;
esac

END_TIME=$(date +%s%N)
WALL_MS=$(( (END_TIME - START_TIME) / 1000000 ))
echo "$WALL_MS" > "${METRICS_DIR}/${SCENARIO}_${ENGINE}_wall_ms.txt"

# Display and record cgroup v2 memory peak if available
if [ -f "/sys/fs/cgroup/memory.peak" ]; then
  PEAK_BYTES=$(cat /sys/fs/cgroup/memory.peak 2>/dev/null || true)
  if [ -n "$PEAK_BYTES" ]; then
    PEAK_MB=$((PEAK_BYTES / 1024 / 1024))
    echo "$PEAK_MB" > "${METRICS_DIR}/${SCENARIO}_${ENGINE}_peak_mb.txt"
    echo "================================================================"
    echo "  cgroups v2 Peak Memory : ${PEAK_MB} MB (${PEAK_BYTES} bytes)"
    echo "================================================================"
  fi
fi
