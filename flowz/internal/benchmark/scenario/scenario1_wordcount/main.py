#!/usr/bin/env python3
"""Benchmark Scenario 1: PySpark Streaming WordCount & Top-N Aggregation.

This script implements the PySpark equivalent of the flowz scenario1_wordcount pipeline.
It reads a text file, tokenizes lines by whitespace, normalizes to lowercase,
aggregates word counts, and ranks the Top-N words ordered by count DESC, word ASC.
Results are written in identical TSV format (word\tcount) for automated verification.
"""

import argparse
import sys
import time
from pyspark.sql import SparkSession
from pyspark.sql.functions import col, desc, explode, lower, split


def parse_args():
    parser = argparse.ArgumentParser(
        description="Benchmark Scenario 1: PySpark WordCount & Top-N"
    )
    parser.add_argument(
        "input_pos",
        nargs="?",
        default=None,
        help="Path to input text file (positional)",
    )
    parser.add_argument(
        "-i", "--input", dest="input_flag", default=None, help="Path to input text file"
    )
    parser.add_argument(
        "-o",
        "--output",
        dest="output",
        default=None,
        help="Path to output TSV file (default stdout)",
    )
    parser.add_argument(
        "--top",
        dest="top",
        type=int,
        default=100,
        help="Number of top word frequencies to retain (default: 100)",
    )
    parser.add_argument(
        "--cores",
        dest="cores",
        type=int,
        default=4,
        help="Number of local Spark cores (default: 4)",
    )
    parser.add_argument(
        "--runs",
        dest="runs",
        type=int,
        default=1,
        help="Number of measured runs to execute (default: 1)",
    )
    parser.add_argument(
        "--warmup",
        dest="warmup",
        action="store_true",
        help="Execute a warm-up run before timing to prime JVM JIT compilation",
    )
    parser.add_argument(
        "--metrics-file",
        dest="metrics_file",
        default=None,
        help="Path to write JSON execution metrics",
    )
    return parser.parse_args()


def build_spark_session(cores: int) -> SparkSession:
    return (
        SparkSession.builder.master(f"local[{cores}]")
        .appName("BenchmarkScenario1WordCount")
        .config("spark.ui.enabled", "false")
        .config("spark.driver.memory", "4g")
        .config("spark.sql.shuffle.partitions", str(cores * 2))
        .getOrCreate()
    )


def execute_pipeline(spark: SparkSession, input_path: str, top_n: int):
    # 1. Read input text file
    df = spark.read.text(input_path)

    # 2. Tokenize lines into words by whitespace
    words_df = df.select(
        explode(split(col("value"), r"\s+")).alias("raw_word")
    ).filter(col("raw_word") != "")

    # 3. Lowercase normalization
    normalized_df = words_df.select(lower(col("raw_word")).alias("word"))

    # 4. Aggregate counts by word
    counts_df = normalized_df.groupBy("word").count()

    # 5. Top-N ranking: Count DESC, Word ASC
    top_df = counts_df.orderBy(col("count").desc(), col("word").asc()).limit(top_n)

    # 6. Action: Collect results
    return top_df.collect()


def main():
    args = parse_args()
    input_path = args.input_pos or args.input_flag
    if not input_path:
        print("Error: input file path required via argument or --input flag", file=sys.stderr)
        sys.exit(1)

    spark = build_spark_session(args.cores)

    try:
        # Optional warm-up run to trigger JVM classloading and HotSpot JIT compilation
        if args.warmup:
            _ = execute_pipeline(spark, input_path, args.top)

        durations = []
        final_rows = []

        for r in range(args.runs):
            start = time.perf_counter()
            rows = execute_pipeline(spark, input_path, args.top)
            duration = time.perf_counter() - start

            durations.append(duration)
            final_rows = rows
            print(
                f"[pyspark] Run {r+1}/{args.runs}: {duration:.4f}s",
                file=sys.stderr,
            )

        avg_duration = sum(durations) / len(durations)
        print(
            f"[pyspark] Monotonic average duration: {avg_duration:.4f}s (across {args.runs} runs)",
            file=sys.stderr,
        )

        # Write metrics JSON if requested
        if args.metrics_file:
            import json

            with open(args.metrics_file, "w", encoding="utf-8") as mf:
                json.dump(
                    {
                        "engine": "pyspark",
                        "compute_duration_ms": int(avg_duration * 1000),
                        "compute_duration_str": f"{avg_duration:.3f}s",
                        "items_count": len(final_rows),
                    },
                    mf,
                    indent=2,
                )

        # Output results in TSV format: word\tcount
        if args.output and args.output != "-":
            with open(args.output, "w", encoding="utf-8") as f:
                for row in final_rows:
                    f.write(f"{row['word']}\t{row['count']}\n")
        else:
            for row in final_rows:
                sys.stdout.write(f"{row['word']}\t{row['count']}\n")

    finally:
        spark.stop()


if __name__ == "__main__":
    main()
