// Package wordcount provides an end-to-end sample data pipeline counting word frequencies.
package wordcount

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkflatmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkio"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkeygroupmem"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

var defaultWordRegex = regexp.MustCompile(`[a-zA-Z0-9]+`)

const (
	batchSize      = 100
	maxConcurrency = 4
	topN           = 10
)

// WordCount models a word and its total occurrence frequency.
type WordCount struct {
	Word  string `json:"word" csv:"word"`
	Count int    `json:"count" csv:"count"`
}

// Options configures the WordCount pipeline.
type Options struct{}

// Run executes the declarative WordCount pipeline on in and returns ranked results.
func Run(ctx context.Context, in flowz.Pipe[string], opts Options) ([]WordCount, error) {
	return runPipeline(ctx, nil, in)
}

// RunStream streams lines from reader into the declarative WordCount pipeline and returns ranked results.
func RunStream(ctx context.Context, reader io.Reader, opts Options) ([]WordCount, error) {
	lineTask, linePipe := flowztkio.FromLines(reader, flowztkio.LineOptions{
		BatchSize: batchSize,
	})
	return runPipeline(ctx, lineTask, linePipe)
}

// Print streams lines from reader, runs word count, and prints the top 10 ranked results to w.
func Print(ctx context.Context, reader io.Reader, w io.Writer) error {
	results, err := RunStream(ctx, reader, Options{})
	if err != nil {
		return fmt.Errorf("wordcount print: %w", err)
	}
	limit := min(len(results), topN)
	for _, r := range results[:limit] {
		if _, err := fmt.Fprintf(w, "%-20s %d\n", r.Word, r.Count); err != nil {
			return fmt.Errorf("write wordcount: %w", err)
		}
	}
	return nil
}

// runPipeline defines the declarative Flowz pipeline: FlatMap -> Reduce -> Map -> Collect.
func runPipeline(ctx context.Context, srcTask task.Task, in flowz.Pipe[string]) ([]WordCount, error) {
	// 1. FlatMap: tokenize lines into (word, 1) KV pairs
	kvPipe := flowztkflatmap.FlatMap(in, func(line string) []flowztkkey.KV[string, int] {
		matches := defaultWordRegex.FindAllString(line, -1)
		kvs := make([]flowztkkey.KV[string, int], 0, len(matches))
		for _, m := range matches {
			word := strings.ToLower(m)
			kvs = append(kvs, flowztkkey.KV[string, int]{Key: word, Value: 1})
		}
		return kvs
	})

	// 2. Reduce: sum word counts in parallel
	reduceTask, countPipe := flowztkkeygroupmem.Reduce(kvPipe, flowztkkeygroupmem.Options{
		BatchSize:      batchSize,
		MaxConcurrency: maxConcurrency,
	}, func(a, b int) int {
		return a + b
	})

	// 3. Map: convert KV pairs to WordCount structs
	wcPipe := flowztkmap.Map(countPipe, func(kv flowztkkey.KV[string, int]) WordCount {
		return WordCount{Word: kv.Key, Count: kv.Value}
	})

	// 4. Collect: accumulate final WordCount items
	collector := flowztkcollect.New(wcPipe)

	// 5. Schedule cooperative execution
	sched := scheduler.New(scheduler.Options{
		MaxRoutines: maxConcurrency,
	})
	if srcTask != nil {
		sched.Register(srcTask)
	}
	sched.Register(reduceTask)
	sched.Register(collector)

	if err := sched.Run(ctx); err != nil {
		return nil, fmt.Errorf("wordcount run: %w", err)
	}

	// Rank results: frequency descending, then alphabetically ascending
	results := collector.Items()
	sort.Slice(results, func(i, j int) bool {
		if results[i].Count != results[j].Count {
			return results[i].Count > results[j].Count
		}
		return results[i].Word < results[j].Word
	})

	return results, nil
}
