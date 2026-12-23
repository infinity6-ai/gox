package flowziondjson

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
)

// Encoder returns an Encoder that encodes elements from source as newline-delimited JSON (NDJSON).
func Encoder[T any]() flowziospec.Encoder[T] {
	return func(ctx context.Context, source flowziospec.Source[T], w io.Writer) error {
		buf := make([]T, 256)
		bw := bufio.NewWriterSize(w, 64*1024)

		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			n, err := source(ctx, buf)
			if n > 0 {
				for i := 0; i < n; i++ {
					data, encErr := json.Marshal(buf[i])
					if encErr != nil {
						return fmt.Errorf("json marshal failed: %w", encErr)
					}
					if _, writeErr := bw.Write(append(data, '\n')); writeErr != nil {
						return fmt.Errorf("write failed: %w", writeErr)
					}
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					break
				}
				return fmt.Errorf("source read failed: %w", err)
			}
		}
		if err := bw.Flush(); err != nil {
			return fmt.Errorf("flush failed: %w", err)
		}
		return nil
	}
}

// Decoder returns a Decoder that parses newline-delimited JSON (NDJSON) from r and sends items to sink.
func Decoder[T any]() flowziospec.Decoder[T] {
	return func(ctx context.Context, r io.Reader, sink flowziospec.Sink[T]) error {
		scanner := bufio.NewScanner(r)
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 10*1024*1024)

		for scanner.Scan() {
			select {
			case <-ctx.Done():
				return ctx.Err()
			default:
			}

			line := bytes.TrimSpace(scanner.Bytes())
			if len(line) == 0 {
				continue
			}

			var val T
			if err := json.Unmarshal(line, &val); err != nil {
				return fmt.Errorf("json unmarshal failed: %w", err)
			}

			if err := sink(ctx, val); err != nil {
				return fmt.Errorf("sink failed: %w", err)
			}
		}
		if err := scanner.Err(); err != nil {
			return fmt.Errorf("scan failed: %w", err)
		}
		return nil
	}
}

// NewCoder returns a Coder bundling both NDJSON Encoder and Decoder for type T.
func NewCoder[T any]() *flowziospec.Coder[T] {
	return &flowziospec.Coder[T]{
		Encoder: Encoder[T](),
		Decoder: Decoder[T](),
	}
}
