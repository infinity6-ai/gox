# Benchmark Datasets Directory

This directory stores generated synthetic datasets used during benchmark runs.
It is mounted into benchmark Docker containers as `/data:ro`.

Files in this directory are generated via `flowz/internal/benchmark/datagen` or automatically during `./build.sh comp flowz benchmark update`. All dataset files (`*.txt`, `*.csv`, `*.ndjson`, etc.) are ignored by git.
