package flowziocsv

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/commonz/csvz"
	"github.com/infinity6-ai/gox/flowz/flowzio/flowziospec"
)

// Options configures CSV encoding and decoding behavior.
type Options struct {
	// Headers optionally specifies the CSV column headers.
	// When parsing:
	//   - If Headers is provided, the CSV input is assumed to NOT have a header row.
	//   - If Headers is empty, the first row of the CSV is read as the header row.
	// When formatting:
	//   - If Headers is provided, it defines the columns and column order to output.
	//   - If Headers is empty, headers are derived from RecordHeaderProvider, struct tags, or map keys.
	Headers []string

	// Comma is the field delimiter. Defaults to ',' if not present (e.g. '\t' for TSV).
	Comma optionalz.Optional[rune]

	// Comment, if present, is the comment character. Lines beginning with Comment without preceding whitespace are ignored.
	Comment optionalz.Optional[rune]

	// LazyQuotes, if true, allows quotes to appear in unquoted fields and non-doubled quotes in quoted fields.
	LazyQuotes bool

	// TrimLeadingSpace, if true, trims leading whitespace from fields.
	TrimLeadingSpace bool

	// FieldsPerRecord is the number of expected fields per record. If not present, behaves leniently.
	FieldsPerRecord optionalz.Optional[int]

	// UseCRLF, if true, writes \r\n instead of \n as line terminator.
	UseCRLF bool
}

func (o Options) toCsvz() csvz.Options {
	comma := ','
	if v, ok := o.Comma.Get(); ok {
		comma = v
	}
	var comment rune
	if v, ok := o.Comment.Get(); ok {
		comment = v
	}
	fpr := 0
	if v, ok := o.FieldsPerRecord.Get(); ok {
		fpr = v
	}

	return csvz.Options{
		Headers:          o.Headers,
		Comma:            comma,
		Comment:          comment,
		LazyQuotes:       o.LazyQuotes,
		TrimLeadingSpace: o.TrimLeadingSpace,
		FieldsPerRecord:  fpr,
		UseCRLF:          o.UseCRLF,
	}
}

// Encoder returns an Encoder that serializes elements from source into CSV written to w.
func Encoder[T any](opts Options) flowziospec.Encoder[T] {
	csvOpts := opts.toCsvz()

	return func(ctx context.Context, source flowziospec.Source[T], w io.Writer) error {
		buf := make([]T, 256)
		idx := 0
		count := 0
		eof := false

		gen := func() (T, bool, error) {
			select {
			case <-ctx.Done():
				var zero T
				return zero, false, ctx.Err()
			default:
			}

			if idx >= count {
				if eof {
					var zero T
					return zero, false, nil
				}
				n, err := source(ctx, buf)
				if err != nil && !errors.Is(err, io.EOF) {
					var zero T
					return zero, false, fmt.Errorf("source read failed: %w", err)
				}
				if errors.Is(err, io.EOF) {
					eof = true
				}
				if n == 0 {
					var zero T
					return zero, false, nil
				}
				idx = 0
				count = n
			}

			item := buf[idx]
			idx++
			return item, true, nil
		}

		if err := csvz.FormatStream(w, csvOpts, gen); err != nil {
			return fmt.Errorf("csv format stream failed: %w", err)
		}
		return nil
	}
}

// Decoder returns a Decoder that parses CSV from r and delivers elements to sink.
func Decoder[T any](opts Options) flowziospec.Decoder[T] {
	csvOpts := opts.toCsvz()

	return func(ctx context.Context, r io.Reader, sink flowziospec.Sink[T]) error {
		err := csvz.Parse(r, csvOpts, func(v T) (bool, error) {
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			default:
			}

			if err := sink(ctx, v); err != nil {
				var stopErr *flowziospec.ErrStop
				if errors.As(err, &stopErr) {
					return false, nil
				}
				return false, fmt.Errorf("sink failed: %w", err)
			}
			return true, nil
		})
		if err != nil {
			return fmt.Errorf("csv parse failed: %w", err)
		}
		return nil
	}
}

// NewCoder returns a Coder bundling both CSV Encoder and Decoder for type T.
func NewCoder[T any](opts Options) *flowziospec.Coder[T] {
	return &flowziospec.Coder[T]{
		Encoder: Encoder[T](opts),
		Decoder: Decoder[T](opts),
	}
}
