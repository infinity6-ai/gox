package mustenvelop

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/infinity6-ai/gox/flowz/observer"
)

// EnvelopedError stamps an underlying error with its origin StageInfo and SpanID.
type EnvelopedError struct {
	Stage     observer.StageInfo
	SpanID    string
	Timestamp time.Time
	Err       error
}

// Error returns a formatted error string including stage ID and span ID if available.
func (e *EnvelopedError) Error() string {
	if e.Stage.ID != "" {
		if e.SpanID != "" {
			return fmt.Sprintf("[%s/%s] %v", e.Stage.ID, e.SpanID, e.Err)
		}
		return fmt.Sprintf("[%s] %v", e.Stage.ID, e.Err)
	}
	return e.Err.Error()
}

// Unwrap returns the underlying wrapped error.
func (e *EnvelopedError) Unwrap() error {
	return e.Err
}

// Envelop wraps err with active StageInfo and SpanID from ctx if not already enveloped.
func Envelop(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var env *EnvelopedError
	if errors.As(err, &env) {
		return err // Idempotent: already enveloped!
	}

	span := observer.GetSpan(ctx)
	if span != nil {
		return &EnvelopedError{
			Stage:     span.Stage(),
			SpanID:    span.ID(),
			Timestamp: time.Now(),
			Err:       err,
		}
	}
	return &EnvelopedError{
		Timestamp: time.Now(),
		Err:       err,
	}
}

// Errorf formats an error via fmt.Errorf and stamps it with active StageInfo and SpanID from ctx.
func Errorf(ctx context.Context, format string, a ...any) error {
	return Envelop(ctx, fmt.Errorf(format, a...))
}
