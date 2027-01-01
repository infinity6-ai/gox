package flowziotext

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
)

// Encoder returns an Encoder that serializes elements as newline-terminated strings.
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
					var s string
					if str, ok := any(buf[i]).(string); ok {
						s = str
					} else if stringer, ok := any(buf[i]).(fmt.Stringer); ok {
						s = stringer.String()
					} else {
						s = fmt.Sprint(buf[i])
					}
					if _, writeErr := bw.WriteString(s + "\n"); writeErr != nil {
						return fmt.Errorf("write string failed: %w", writeErr)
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

type textStreamDecoder[T any] struct {
	scanner *bufio.Scanner
}

func (d *textStreamDecoder[T]) Read(ctx context.Context, values []T) (int, error) {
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
				return n, fmt.Errorf("scan text failed: %w", err)
			}
			if n > 0 {
				return n, io.EOF
			}
			return 0, io.EOF
		}

		line := d.scanner.Text()
		if target, ok := any(&values[n]).(*string); ok {
			*target = line
		} else {
			return n, fmt.Errorf("flowziotext decoder only supports string element type, got %T", values[n])
		}
		n++
	}
	return n, nil
}

func (d *textStreamDecoder[T]) Close() error {
	return nil
}

// Decoder returns a pull-based Decoder that reads newline-delimited text lines from r.
func Decoder[T any]() flowziospec.Decoder[T] {
	return func(r io.Reader) (flowziospec.StreamDecoder[T], error) {
		scanner := bufio.NewScanner(r)
		buf := make([]byte, 64*1024)
		scanner.Buffer(buf, 10*1024*1024)
		return &textStreamDecoder[T]{scanner: scanner}, nil
	}
}

// NewCoder returns a Coder bundling both plain-text line Encoder and Decoder for type T.
func NewCoder[T any]() *flowziospec.Coder[T] {
	return &flowziospec.Coder[T]{
		Encoder: Encoder[T](),
		Decoder: Decoder[T](),
	}
}
