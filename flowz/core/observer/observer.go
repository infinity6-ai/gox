package observer

import (
	"context"
	"sync"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/core/metric"
)

// StageInfo identifies the full topological coordinates of a stage in the pipeline DAG.
type StageInfo struct {
	ID         string
	Index      int
	Upstream   []string
	Downstream []string
}

// SpanType categorizes the execution scope of a trace span.
type SpanType string

const (
	SpanTypePipeline SpanType = "pipeline"
	SpanTypeStage    SpanType = "stage"
	SpanTypeSplit    SpanType = "split"
	SpanTypePipe     SpanType = "pipe"
)

// Span represents an active distributed trace unit within the pipeline.
type Span interface {
	ID() string
	ParentID() optionalz.Optional[string]
	Type() SpanType
	Stage() StageInfo

	StartTime() time.Time
	EndTime() time.Time
	Items() int64
	Bytes() int64
	Err() error

	SetAttr(key string, val any)
	Attrs() map[string]any

	AddItems(n int64)
	AddBytes(n int64)
	End(err error)
}

type localSpan struct {
	mu        sync.RWMutex
	id        string
	parentID  string
	spanType  SpanType
	stage     StageInfo
	startTime time.Time
	endTime   time.Time
	items     int64
	bytes     int64
	err       error
	attrs     map[string]any
}

// NewSpan creates a new Span instance initialized with startTime = time.Now().
func NewSpan(id, parentID string, spanType SpanType, stage StageInfo) Span {
	return &localSpan{
		id:        id,
		parentID:  parentID,
		spanType:  spanType,
		stage:     stage,
		startTime: time.Now(),
		attrs:     make(map[string]any),
	}
}

func (s *localSpan) ID() string {
	return s.id
}

func (s *localSpan) ParentID() optionalz.Optional[string] {
	if s.parentID == "" {
		return optionalz.Empty[string]()
	}
	return optionalz.Present(s.parentID)
}

func (s *localSpan) Type() SpanType {
	return s.spanType
}

func (s *localSpan) Stage() StageInfo {
	return s.stage
}

func (s *localSpan) StartTime() time.Time {
	return s.startTime
}

func (s *localSpan) EndTime() time.Time {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.endTime
}

func (s *localSpan) Items() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.items
}

func (s *localSpan) Bytes() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.bytes
}

func (s *localSpan) Err() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.err
}

func (s *localSpan) SetAttr(key string, val any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.attrs == nil {
		s.attrs = make(map[string]any)
	}
	s.attrs[key] = val
}

func (s *localSpan) Attrs() map[string]any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cp := make(map[string]any, len(s.attrs))
	for k, v := range s.attrs {
		cp[k] = v
	}
	return cp
}

func (s *localSpan) AddItems(n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items += n
}

func (s *localSpan) AddBytes(n int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bytes += n
}

func (s *localSpan) End(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.endTime = time.Now()
	s.err = err
}

// LogLevel indicates the severity of a log event.
type LogLevel int

const (
	LogLevelDebug LogLevel = iota
	LogLevelInfo
	LogLevelWarn
	LogLevelError
)

// LogEntry captures structured log messages from pipeline execution.
type LogEntry struct {
	Timestamp time.Time
	Level     LogLevel
	Stage     StageInfo
	Message   string
	Attrs     map[string]any
	Err       error
}

// RetryEntry records retry and backoff details for transient failures.
type RetryEntry struct {
	Timestamp time.Time
	Stage     StageInfo
	Attempt   int
	Max       int
	Delay     time.Duration
	Err       error
}

// Observer receives lifecycle notifications, logs, retries, and telemetry ticks.
type Observer interface {
	OnSpanBegin(ctx context.Context, span Span)
	OnSpanEnd(ctx context.Context, span Span)
	OnRetry(ctx context.Context, entry RetryEntry)
	OnLog(ctx context.Context, entry LogEntry)
	OnTick(ctx context.Context, snap metric.PipelineSnapshot)
}

// NoopObserver provides a default no-op implementation of Observer.
type NoopObserver struct{}

func (NoopObserver) OnSpanBegin(context.Context, Span)               {}
func (NoopObserver) OnSpanEnd(context.Context, Span)                 {}
func (NoopObserver) OnRetry(context.Context, RetryEntry)             {}
func (NoopObserver) OnLog(context.Context, LogEntry)                 {}
func (NoopObserver) OnTick(context.Context, metric.PipelineSnapshot) {}

type (
	ctxSpanKey     struct{}
	ctxSnapshotKey struct{}
)

// GetSpan retrieves the active Span from context, or nil if tracing is inactive.
func GetSpan(ctx context.Context) Span {
	if span, ok := ctx.Value(ctxSpanKey{}).(Span); ok {
		return span
	}
	return nil
}

// WithSpan returns a new context containing the active Span.
func WithSpan(ctx context.Context, span Span) context.Context {
	return context.WithValue(ctx, ctxSpanKey{}, span)
}

// GetSnapshot retrieves the latest point-in-time telemetry snapshot from context.
func GetSnapshot(ctx context.Context) metric.PipelineSnapshot {
	if snap, ok := ctx.Value(ctxSnapshotKey{}).(metric.PipelineSnapshot); ok {
		return snap
	}
	return nil
}

// WithSnapshot returns a new context containing the pipeline snapshot.
func WithSnapshot(ctx context.Context, snap metric.PipelineSnapshot) context.Context {
	return context.WithValue(ctx, ctxSnapshotKey{}, snap)
}
