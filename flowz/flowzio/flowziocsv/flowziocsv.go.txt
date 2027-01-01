package flowziocsv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"iter"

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

// Encoder returns an Encoder that encodes elements from source as CSV to w.
func Encoder[T any](opts Options) flowziospec.Encoder[T] {
	csvOpts := opts.toCsvz()

	return func(ctx context.Context, source flowziospec.Source[T], w io.Writer) error {
		buf := make([]T, 256)
		idx := 0
		count := 0
		hitEOF := false

		gen := func() (T, bool, error) {
			select {
			case <-ctx.Done():
				var zero T
				return zero, false, ctx.Err()
			default:
			}

			if idx >= count {
				if hitEOF {
					var zero T
					return zero, false, nil
				}
				n, err := source(ctx, buf)
				if err != nil {
					if errors.Is(err, io.EOF) {
						hitEOF = true
						if n == 0 {
							var zero T
							return zero, false, nil
						}
					} else {
						var zero T
						return zero, false, err
					}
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

type csvStreamDecoder[T any] struct {
	next func() (T, error, bool)
	stop func()
}

func (d *csvStreamDecoder[T]) Read(ctx context.Context, values []T) (int, error) {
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

		v, err, ok := d.next()
		if !ok {
			if n > 0 {
				return n, io.EOF
			}
			return 0, io.EOF
		}
		if err != nil {
			return n, fmt.Errorf("csv parse failed: %w", err)
		}
		values[n] = v
		n++
	}
	return n, nil
}

func (d *csvStreamDecoder[T]) Close() error {
	if d.stop != nil {
		d.stop()
		d.stop = nil
	}
	return nil
}

// Decoder returns a pull-based Decoder that parses CSV from r.
func Decoder[T any](opts Options) flowziospec.Decoder[T] {
	csvOpts := opts.toCsvz()

	return func(r io.Reader) (flowziospec.StreamDecoder[T], error) {
		seq := func(yield func(T, error) bool) {
			err := csvz.Parse(r, csvOpts, func(v T) (bool, error) {
				return yield(v, nil), nil
			})
			if err != nil {
				var zero T
				yield(zero, err)
			}
		}

		next, stop := iter.Pull2(seq)
		return &csvStreamDecoder[T]{
			next: next,
			stop: stop,
		}, nil
	}
}

// NewCoder returns a Coder bundling both CSV Encoder and Decoder for type T.
func NewCoder[T any](opts Options) *flowziospec.Coder[T] {
	return &flowziospec.Coder[T]{
		Encoder: Encoder[T](opts),
		Decoder: Decoder[T](opts),
	}
}
