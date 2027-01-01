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

type ndjsonStreamDecoder[T any] struct {
	scanner *bufio.Scanner
}

func (d *ndjsonStreamDecoder[T]) Read(ctx context.Context, values []T) (int, error) {
	if len(values) == 0 {
		return 0, nil
	}
	n := 0
	for n < len(values) {
		select {
		case <-ctx.Done():
			return n, ctx.Err()
		default:
		}

		if !d.scanner.Scan() {
			if err := d.scanner.Err(); err != nil {
				return n, fmt.Errorf("scan failed: %w", err)
			}
			if n > 0 {
				return n, io.EOF
			}
			return 0, io.EOF
		}

		line := bytes.TrimSpace(d.scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		if err := json.Unmarshal(line, &values[n]); err != nil {
			return n, fmt.Errorf("json unmarshal failed: %w", err)
		}
		n++
	}
	return n, nil
}

func (d *ndjsonStreamDecoder[T]) Close() error {
	return nil
}

// Decoder returns a pull-based Decoder that parses newline-delimited JSON (NDJSON) from r.
func Decoder[T any]() flowziospec.Decoder[T] {
	return func(r io.Reader) (flowziospec.StreamDecoder[T], error) {
		scanner := bufio.NewScanner(r)
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 10*1024*1024)
		return &ndjsonStreamDecoder[T]{scanner: scanner}, nil
	}
}

// NewCoder returns a Coder bundling both NDJSON Encoder and Decoder for type T.
func NewCoder[T any]() *flowziospec.Coder[T] {
	return &flowziospec.Coder[T]{
		Encoder: Encoder[T](),
		Decoder: Decoder[T](),
	}
}
