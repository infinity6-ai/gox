package flowzfetch

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// ParsePartialHandledCount extracts the actual count of handled elements from err if it is a PartialHandledError,
// or returns n and err directly.
func ParsePartialHandledCount(err error, n int) (int, error) {
	if err == nil {
		return n, nil
	}
	var perr *flowz.PartialHandledError
	if errors.As(err, &perr) {
		return perr.HandledCount, perr.Err
	}
	return n, err
}

// Discard advances the fetch cursor by up to max elements.
func Discard[T any](ctx context.Context, f flowz.Fetch[T], max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	if f == nil {
		return 0, fmt.Errorf("flowzfetch discard: fetch function cannot be nil")
	}
	n, err := f(ctx, nil, max)
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("flowzfetch discard: %w", err)
	}
	return n, err
}

// DiscardFully attempts to discard exactly max elements in a single call without looping.
// If fewer than max elements could be discarded, it returns &flowz.PartialHandledError.
func DiscardFully[T any](ctx context.Context, f flowz.Fetch[T], max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	if f == nil {
		return 0, fmt.Errorf("flowzfetch discard fully: fetch function cannot be nil")
	}
	n, err := f(ctx, nil, max)
	if err != nil {
		if n >= max {
			return n, nil
		}
		return n, &flowz.PartialHandledError{HandledCount: n, Err: err}
	}
	if n < max {
		return n, &flowz.PartialHandledError{HandledCount: n, Err: io.ErrUnexpectedEOF}
	}
	return n, nil
}

// DiscardUntilFully repeatedly discards in a loop until exactly max elements have been discarded.
// If an error or EOF occurs before discarding max elements, it returns &flowz.PartialHandledError.
func DiscardUntilFully[T any](ctx context.Context, f flowz.Fetch[T], max int) (int, error) {
	if max <= 0 {
		return 0, nil
	}
	if f == nil {
		return 0, fmt.Errorf("flowzfetch discard until fully: fetch function cannot be nil")
	}
	total := 0
	for total < max {
		n, err := f(ctx, nil, max-total)
		total += n
		if err != nil {
			if total < max {
				return total, &flowz.PartialHandledError{HandledCount: total, Err: err}
			}
			return total, nil
		}
		if n == 0 {
			return total, &flowz.PartialHandledError{HandledCount: total, Err: io.ErrUnexpectedEOF}
		}
	}
	return total, nil
}

// ReadMax reads up to len(out) elements in a single call.
func ReadMax[T any](ctx context.Context, f flowz.Fetch[T], out []T) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	if f == nil {
		return 0, fmt.Errorf("flowzfetch read max: fetch function cannot be nil")
	}
	n, err := f(ctx, out, len(out))
	if err != nil && err != io.EOF {
		return n, fmt.Errorf("flowzfetch read max: %w", err)
	}
	return n, err
}

// ReadFully attempts to read exactly len(out) elements into out in a single call without looping.
// If fewer than len(out) elements could be read, it returns &flowz.PartialHandledError.
func ReadFully[T any](ctx context.Context, f flowz.Fetch[T], out []T) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	if f == nil {
		return 0, fmt.Errorf("flowzfetch read fully: fetch function cannot be nil")
	}
	n, err := f(ctx, out, len(out))
	if err != nil {
		if n >= len(out) {
			return n, nil
		}
		return n, &flowz.PartialHandledError{HandledCount: n, Err: err}
	}
	if n < len(out) {
		return n, &flowz.PartialHandledError{HandledCount: n, Err: io.ErrUnexpectedEOF}
	}
	return n, nil
}

// ReadUntilFully repeatedly reads into out in a loop until out is completely filled.
// If an error or EOF occurs before filling out, it returns &flowz.PartialHandledError.
func ReadUntilFully[T any](ctx context.Context, f flowz.Fetch[T], out []T) (int, error) {
	if len(out) == 0 {
		return 0, nil
	}
	if f == nil {
		return 0, fmt.Errorf("flowzfetch read until fully: fetch function cannot be nil")
	}
	total := 0
	for total < len(out) {
		n, err := f(ctx, out[total:], len(out)-total)
		total += n
		if err != nil {
			if total < len(out) {
				return total, &flowz.PartialHandledError{HandledCount: total, Err: err}
			}
			return total, nil
		}
		if n == 0 {
			return total, &flowz.PartialHandledError{HandledCount: total, Err: io.ErrUnexpectedEOF}
		}
	}
	return total, nil
}
