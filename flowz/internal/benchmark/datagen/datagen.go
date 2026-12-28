package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math/rand"
	"strconv"
	"strings"
	"time"
)

// Format specifies the output format for the synthetic dataset.
type Format string

const (
	// FormatText generates whitespace-separated words per line.
	FormatText Format = "text"
	// FormatCSV generates structured comma-separated value lines with a header.
	FormatCSV Format = "csv"
	// FormatNDJSON generates newline-delimited JSON objects.
	FormatNDJSON Format = "ndjson"
)

// Options configures the synthetic dataset generator.
type Options struct {
	TargetSizeBytes int64
	Format          Format
	Seed            int64
}

// LogRecord represents a structured event for CSV and NDJSON formats.
type LogRecord struct {
	Timestamp  string `json:"timestamp"`
	Level      string `json:"level"`
	Service    string `json:"service"`
	Message    string `json:"message"`
	StatusCode int    `json:"status_code"`
	DurationMS int    `json:"duration_ms"`
}

// defaultWords provides a realistic vocabulary with varying word lengths and frequencies.
var defaultWords = []string{
	"the", "be", "to", "of", "and", "a", "in", "that", "have", "i",
	"it", "for", "not", "on", "with", "he", "as", "you", "do", "at",
	"this", "but", "his", "by", "from", "they", "we", "say", "her", "she",
	"or", "an", "will", "my", "one", "all", "would", "there", "their", "what",
	"so", "up", "out", "if", "about", "who", "get", "which", "go", "me",
	"when", "make", "can", "like", "time", "no", "just", "him", "know", "take",
	"people", "into", "year", "your", "good", "some", "could", "them", "see", "other",
	"than", "then", "now", "look", "only", "come", "its", "over", "think", "also",
	"back", "after", "use", "two", "how", "our", "work", "first", "well", "way",
	"even", "new", "want", "because", "any", "these", "give", "day", "most", "us",
	"system", "pipeline", "stream", "buffer", "task", "split", "scheduler", "cluster",
	"node", "worker", "connection", "socket", "packet", "metric", "telemetry", "error",
	"request", "response", "latency", "throughput", "memory", "allocation", "runtime",
}

var services = []string{"auth", "billing", "gateway", "worker", "database", "storage", "analytics", "scheduler"}
var levels = []string{"DEBUG", "INFO", "INFO", "INFO", "WARN", "ERROR"}
var statusCodes = []int{200, 200, 200, 201, 204, 400, 401, 403, 404, 500, 502, 503}

// Generate streams deterministic synthetic data to writer w until TargetSizeBytes is reached.
func Generate(ctx context.Context, w io.Writer, opts Options) (int64, error) {
	if opts.TargetSizeBytes <= 0 {
		return 0, fmt.Errorf("target size must be greater than 0, got %d", opts.TargetSizeBytes)
	}

	seed := opts.Seed
	if seed == 0 {
		seed = 42
	}
	rng := rand.New(rand.NewSource(seed))

	bw := bufio.NewWriterSize(w, 256*1024)
	var written int64

	switch opts.Format {
	case FormatCSV:
		header := "timestamp,level,service,message,status_code,duration_ms\n"
		n, err := bw.WriteString(header)
		if err != nil {
			return 0, fmt.Errorf("write csv header: %w", err)
		}
		written += int64(n)

		baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		secOffset := int64(0)

		for written < opts.TargetSizeBytes {
			if secOffset%1000 == 0 {
				select {
				case <-ctx.Done():
					return written, fmt.Errorf("context cancelled during csv generation: %w", ctx.Err())
				default:
				}
			}

			secOffset++
			recTime := baseTime.Add(time.Duration(secOffset) * time.Millisecond).Format(time.RFC3339)
			lvl := levels[rng.Intn(len(levels))]
			svc := services[rng.Intn(len(services))]
			msg := randomMessage(rng, 5, 12)
			code := statusCodes[rng.Intn(len(statusCodes))]
			dur := rng.Intn(1500) + 1

			line := recTime + "," + lvl + "," + svc + ",\"" + msg + "\"," + strconv.Itoa(code) + "," + strconv.Itoa(dur) + "\n"
			n, err := bw.WriteString(line)
			if err != nil {
				return written, fmt.Errorf("write csv record: %w", err)
			}
			written += int64(n)
		}

	case FormatNDJSON:
		baseTime := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		secOffset := int64(0)

		for written < opts.TargetSizeBytes {
			if secOffset%1000 == 0 {
				select {
				case <-ctx.Done():
					return written, fmt.Errorf("context cancelled during ndjson generation: %w", ctx.Err())
				default:
				}
			}

			secOffset++
			rec := LogRecord{
				Timestamp:  baseTime.Add(time.Duration(secOffset) * time.Millisecond).Format(time.RFC3339),
				Level:      levels[rng.Intn(len(levels))],
				Service:    services[rng.Intn(len(services))],
				Message:    randomMessage(rng, 5, 12),
				StatusCode: statusCodes[rng.Intn(len(statusCodes))],
				DurationMS: rng.Intn(1500) + 1,
			}

			raw, err := json.Marshal(rec)
			if err != nil {
				return written, fmt.Errorf("marshal ndjson record: %w", err)
			}

			n1, err := bw.Write(raw)
			if err != nil {
				return written, fmt.Errorf("write ndjson record: %w", err)
			}
			if err := bw.WriteByte('\n'); err != nil {
				return written, fmt.Errorf("write ndjson newline: %w", err)
			}
			written += int64(n1 + 1)
		}

	case FormatText, "":
		iter := 0
		for written < opts.TargetSizeBytes {
			iter++
			if iter%1000 == 0 {
				select {
				case <-ctx.Done():
					return written, fmt.Errorf("context cancelled during text generation: %w", ctx.Err())
				default:
				}
			}

			msg := randomMessage(rng, 10, 30)
			n1, err := bw.WriteString(msg)
			if err != nil {
				return written, fmt.Errorf("write text message: %w", err)
			}
			if err := bw.WriteByte('\n'); err != nil {
				return written, fmt.Errorf("write text newline: %w", err)
			}
			written += int64(n1 + 1)
		}

	default:
		return 0, fmt.Errorf("unsupported format %q: expected text, csv, or ndjson", opts.Format)
	}

	if err := bw.Flush(); err != nil {
		return written, fmt.Errorf("flush buffered writer: %w", err)
	}

	return written, nil
}

func randomMessage(rng *rand.Rand, minWords, maxWords int) string {
	wordCount := minWords
	if maxWords > minWords {
		wordCount += rng.Intn(maxWords - minWords + 1)
	}

	var sb strings.Builder
	for i := 0; i < wordCount; i++ {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(defaultWords[rng.Intn(len(defaultWords))])
	}
	return sb.String()
}
