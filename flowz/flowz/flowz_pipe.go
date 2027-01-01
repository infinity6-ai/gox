package flowz

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/core/metric"
)

// BufferOptions configures dynamic memory buffer constraints and backpressure thresholds for an asynchronous Pipe.
//
// When data is produced faster than downstream consumers can process it, the pipe's internal buffer
// accumulates splits up to MaxBytes. Once this limit is reached, cooperative backpressure is applied:
//   - PipeWriter.SendSplits blocks cooperatively until downstream consumers read data via ReadSplits
//     and drain the buffer below MaxBytes, or until the provided context.Context is cancelled.
//   - PipeWriter.IsFull() and ReadinessAware.IsFull() return true, signaling to schedulers and producer
//     tasks that no further worker routines should be dispatched until capacity frees up.
//   - Memory usage does not grow unbounded, preventing Out-Of-Memory (OOM) crashes on high-velocity streams.
type BufferOptions struct {
	// Name specifies an optional human-readable identifier for telemetry, logging, and monitoring.
	// If omitted or empty, an automatic typed monotonic name (e.g. "pipe[Event]-1") is generated.
	Name string

	// MinBytes sets the initial pre-allocated byte capacity for the buffer.
	// If <= 0, a sensible default allocation is used.
	MinBytes int64

	// MaxBytes defines the maximum byte threshold of in-flight buffered data before backpressure is triggered.
	// When the total byte size of buffered items exceeds MaxBytes:
	//   - Calls to PipeWriter.SendSplits block cooperatively waiting for downstream consumers to drain items.
	//   - If the calling context expires while blocked, SendSplits returns the number of committed splits
	//     and context.Canceled / context.DeadlineExceeded.
	//   - PipeWriter.IsFull() reports true.
	// If <= 0, an unconstrained or default capacity threshold is used.
	MaxBytes int64
}

// SplitInfo provides read-only structural metadata and ordering constraints about a Split.
type SplitInfo interface {
	// ElementTotal returns total element count if known.
	ElementTotal() optionalz.Optional[int]

	// IsOrdered indicates whether elements must be consumed in strict sequential order.
	IsOrdered() bool
}

// Fetch pulls up to max elements from an underlying source into out.
// If out is nil, Fetch discards up to max elements.
// If out is non-nil and max > len(out), Fetch must panic.
type Fetch[T any] func(ctx context.Context, out []T, max int) (int, error)

// Fetcher represents an element source supporting two-phase peek and read/discard operations.
// Callers supply a reusable destination slice out []T.
// If out is nil, Read discards up to max elements.
type Fetcher[T any] interface {
	// Read pulls up to max elements into out and advances the read cursor.
	// If out is nil, Read discards up to max elements.
	// If out is non-nil and max > len(out), Read must panic.
	Read(ctx context.Context, out []T, max int) (int, error)

	// Peek copies up to len(dst) elements into dst without advancing the read cursor.
	Peek(ctx context.Context, dst []T) (int, error)
}

// Split represents an active or bounded cursor of elements.
// It mirrors Go's io.Reader and bufio.Reader patterns: callers supply a reusable destination slice dst []T.
type Split[T any] interface {
	SplitInfo
	Fetcher[T]

	// Begin initializes underlying resources (e.g. file descriptors, network connections, database transactions)
	// and returns an io.Closer that releases them when processing completes.
	// Callers must invoke defer closer.Close(). The returned closer must be idempotent.
	//
	// Suggested implementation using commonz/deferz:
	//
	//	func (s *mySplit[T]) Begin(ctx context.Context) (io.Closer, error) {
	//		def := deferz.New(ctx)
	//		defer def.Close()
	//
	//		file, err := os.Open(s.filePath)
	//		if err != nil {
	//			return nil, fmt.Errorf("open split file %s: %w", s.filePath, err)
	//		}
	//		def.AddCloserS(file)
	//
	//		return def.Detach(), nil
	//	}
	Begin(ctx context.Context) (io.Closer, error)
}

// PipeInfo provides read-only structural metadata and ordering constraints about a Pipe.
type PipeInfo interface {
	// GetName returns the identifier of the pipe.
	GetName() string

	// GetSplitTotal returns total splits if known.
	GetSplitTotal() optionalz.Optional[int]

	// IsSplitsOrdered indicates whether splits must be processed or merged sequentially.
	IsSplitsOrdered() bool

	// IsSplitsStatic indicates whether all splits are static and co-present (true) or dynamically rolling/streaming (false).
	IsSplitsStatic() bool

	// IsElementsOrdered indicates whether elements within each split must maintain sequential order.
	IsElementsOrdered() bool
}

// Pipe represents the read-only consumer interface of a stage.
type Pipe[T any] interface {
	PipeInfo
	ReadinessAware

	// ReadSplits fills up to len(dst) splits into dst and returns the number of splits read n.
	ReadSplits(ctx context.Context, dst []Split[T]) (int, error)

	// GetMetrics returns a point-in-time snapshot of stage telemetry.
	GetMetrics() metric.TelemetrySnapshot
}

// PipeWriter represents the producer interface used to push data into a pipe buffer.
type PipeWriter[T any] interface {
	// GetName returns the identifier of the pipe.
	GetName() string

	// GetPipe returns the paired read-only Pipe consumer.
	GetPipe() Pipe[T]

	// SendSplits writes a slice of splits into the pipe buffer in a single batch operation.
	SendSplits(ctx context.Context, splits []Split[T]) (int, error)

	// Close signals that no more splits will be produced.
	Close() error

	// IsFull indicates whether the internal buffer cannot accept more splits/bytes.
	IsFull(rt Runtime) (bool, error)

	// SetTotalElements sets or updates the expected total elements for this stream at runtime.
	SetTotalElements(total int64)

	// SetTotalWork sets or updates the expected total work units (e.g. bytes, weights) at runtime.
	SetTotalWork(total int64)

	// SetWorkDone updates the completed work units at runtime.
	SetWorkDone(done int64)
}

// ReadinessAware is an optional interface exposed by Pipes and Buffers for non-blocking scheduling.
type ReadinessAware interface {
	// IsReadyNewSplits returns how many splits are immediately available without blocking.
	// When the pipe is closed and drained, it returns (0, io.EOF).
	IsReadyNewSplits(rt Runtime) (int, error)

	// IsReadyToRead returns estimated element batch size available immediately.
	// When the pipe is closed and drained, it returns (0, io.EOF).
	IsReadyToRead(rt Runtime) (int, error)

	// IsFull indicates whether the pipe's internal buffer cannot accept more data.
	IsFull(rt Runtime) (bool, error)
}

// PartialHandledError models partial stage failure while preserving sequential stream integrity.
type PartialHandledError struct {
	HandledCount int
	Err          error
}

func (e *PartialHandledError) Error() string {
	return fmt.Sprintf("flowz: partially handled %d elements before error: %v", e.HandledCount, e.Err)
}

func (e *PartialHandledError) Unwrap() error {
	return e.Err
}

// PipeSnapshotOf returns a metric.PipeSnapshot for the given pipe.
func PipeSnapshotOf[T any](p Pipe[T]) metric.PipeSnapshot {
	if p == nil {
		return metric.PipeSnapshot{}
	}
	m := p.GetMetrics()
	return metric.NewPipeSnapshotWithDirection(p.GetName(), metric.PipeDirUnspecified, m)
}

// PipeWriterSnapshotOf returns a metric.PipeSnapshot for the given pipe writer.
func PipeWriterSnapshotOf[T any](pw PipeWriter[T]) metric.PipeSnapshot {
	if pw == nil {
		return metric.PipeSnapshot{}
	}
	return PipeSnapshotOf(pw.GetPipe())
}

// InPipeSnapshot returns a metric.PipeSnapshot representing an input pipe read by a task.
func InPipeSnapshot[T any](p Pipe[T]) metric.PipeSnapshot {
	if p == nil {
		return metric.PipeSnapshot{}
	}
	m := p.GetMetrics()
	return metric.NewPipeSnapshotWithDirection(p.GetName(), metric.PipeDirIn, m)
}

// OutPipeSnapshot returns a metric.PipeSnapshot representing an output pipe written to by a task.
func OutPipeSnapshot[T any](pw PipeWriter[T]) metric.PipeSnapshot {
	if pw == nil {
		return metric.PipeSnapshot{}
	}
	m := pw.GetPipe().GetMetrics()
	return metric.NewPipeSnapshotWithDirection(pw.GetName(), metric.PipeDirOut, m)
}
