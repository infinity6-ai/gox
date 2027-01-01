package metric

import (
	"runtime"
	"sync/atomic"
	"time"
)

// AtomicMetrics provides lock-free hot-path counters and telemetry for a pipeline stage.
type AtomicMetrics struct {
	totalElements    atomic.Pointer[int64]
	totalWork        atomic.Pointer[int64]
	workDone         atomic.Int64
	ElementsIn       atomic.Int64
	ElementsOut      atomic.Int64
	BytesIn          atomic.Int64
	BytesOut         atomic.Int64
	InFlight         atomic.Int64
	Errors           atomic.Int64
	TotalLatencyNs   atomic.Int64
	MaxLatencyNs     atomic.Int64
	BufferUsedBytes  atomic.Int64
	BufferLimitBytes atomic.Int64
}

// SetTotalElements sets the known total elements budget for the metric tracker.
func (m *AtomicMetrics) SetTotalElements(total int64) {
	val := total
	m.totalElements.Store(&val)
}

// TotalElements returns a pointer copy of total elements, or nil if unbounded/unknown.
func (m *AtomicMetrics) TotalElements() *int64 {
	p := m.totalElements.Load()
	if p == nil {
		return nil
	}
	val := *p
	return &val
}

// SetTotalWork sets the known total work units (e.g. bytes, weights) at runtime.
func (m *AtomicMetrics) SetTotalWork(total int64) {
	val := total
	m.totalWork.Store(&val)
}

// TotalWork returns a pointer copy of total work units, or nil if unset.
func (m *AtomicMetrics) TotalWork() *int64 {
	p := m.totalWork.Load()
	if p == nil {
		return nil
	}
	val := *p
	return &val
}

// SetWorkDone updates the completed work units at runtime.
func (m *AtomicMetrics) SetWorkDone(done int64) {
	m.workDone.Store(done)
}

// WorkDone returns the current completed work units.
func (m *AtomicMetrics) WorkDone() int64 {
	return m.workDone.Load()
}

// Snapshot returns an immutable point-in-time snapshot of the atomic telemetry.
func (m *AtomicMetrics) Snapshot() TelemetrySnapshot {
	var totalElements *int64
	if p := m.totalElements.Load(); p != nil {
		val := *p
		totalElements = &val
	}
	var totalWork *int64
	if p := m.totalWork.Load(); p != nil {
		val := *p
		totalWork = &val
	}
	return TelemetrySnapshot{
		TotalElements:    totalElements,
		TotalWork:        totalWork,
		WorkDone:         m.workDone.Load(),
		ElementsIn:       m.ElementsIn.Load(),
		ElementsOut:      m.ElementsOut.Load(),
		BytesIn:          m.BytesIn.Load(),
		BytesOut:         m.BytesOut.Load(),
		InFlight:         m.InFlight.Load(),
		Errors:           m.Errors.Load(),
		TotalLatencyNs:   m.TotalLatencyNs.Load(),
		MaxLatencyNs:     m.MaxLatencyNs.Load(),
		BufferUsedBytes:  m.BufferUsedBytes.Load(),
		BufferLimitBytes: m.BufferLimitBytes.Load(),
		Timestamp:        time.Now(),
	}
}

// RecordLatency atomically increments TotalLatencyNs and updates MaxLatencyNs if d is larger.
func (m *AtomicMetrics) RecordLatency(d time.Duration) {
	ns := d.Nanoseconds()
	m.TotalLatencyNs.Add(ns)

	for {
		currentMax := m.MaxLatencyNs.Load()
		if ns <= currentMax {
			break
		}
		if m.MaxLatencyNs.CompareAndSwap(currentMax, ns) {
			break
		}
	}
}

// PipeDirection indicates whether a pipe is used for input (read) or output (write) by a task.
type PipeDirection int

const (
	PipeDirUnspecified PipeDirection = 0
	PipeDirIn          PipeDirection = 1
	PipeDirOut         PipeDirection = 2
)

func (d PipeDirection) String() string {
	switch d {
	case PipeDirIn:
		return "in"
	case PipeDirOut:
		return "out"
	default:
		return "unspecified"
	}
}

// PipeSnapshot represents point-in-time telemetry for a pipe connected to a task.
type PipeSnapshot struct {
	Name             string
	Direction        PipeDirection
	Snapshot         TelemetrySnapshot
	BufferUsedBytes  int64
	BufferLimitBytes int64
}

// BufferSaturation returns the ratio of used bytes to limit bytes, between 0.0 and 1.0 (or higher if overflowed).
func (p PipeSnapshot) BufferSaturation() float64 {
	limit := p.BufferLimitBytes
	if limit <= 0 && p.Snapshot.BufferLimitBytes > 0 {
		limit = p.Snapshot.BufferLimitBytes
	}
	used := p.BufferUsedBytes
	if used <= 0 && p.Snapshot.BufferUsedBytes > 0 {
		used = p.Snapshot.BufferUsedBytes
	}
	if limit <= 0 {
		return 0
	}
	sat := float64(used) / float64(limit)
	if sat < 0 {
		return 0
	}
	return sat
}

// WorkProgress computes the cumulative work progress of the pipe, prioritizing TotalWork if set,
// and falling back to TotalElements.
func (p PipeSnapshot) WorkProgress() (float64, bool) {
	return calculateProgress(p.Snapshot.TotalWork, p.Snapshot.WorkDone, p.Snapshot.TotalElements, p.Snapshot.ElementsIn, p.Snapshot.ElementsOut)
}

// NewPipeSnapshot creates a PipeSnapshot.
func NewPipeSnapshot(name string, usedBytes, limitBytes int64) PipeSnapshot {
	return PipeSnapshot{
		Name:             name,
		BufferUsedBytes:  usedBytes,
		BufferLimitBytes: limitBytes,
	}
}

// NewPipeSnapshotWithDirection creates a PipeSnapshot with directional metadata and telemetry snapshot.
func NewPipeSnapshotWithDirection(name string, dir PipeDirection, snap TelemetrySnapshot) PipeSnapshot {
	return PipeSnapshot{
		Name:             name,
		Direction:        dir,
		Snapshot:         snap,
		BufferUsedBytes:  snap.BufferUsedBytes,
		BufferLimitBytes: snap.BufferLimitBytes,
	}
}

// TelemetrySnapshot represents an immutable point-in-time snapshot of stage metrics.
type TelemetrySnapshot struct {
	TotalElements    *int64
	TotalWork        *int64
	WorkDone         int64
	Pipes            []PipeSnapshot
	ElementsIn       int64
	ElementsOut      int64
	BytesIn          int64
	BytesOut         int64
	InFlight         int64
	Errors           int64
	TotalLatencyNs   int64
	MaxLatencyNs     int64
	BufferUsedBytes  int64
	BufferLimitBytes int64
	ActiveWorkers    int
	Timestamp        time.Time
}

func calculateProgress(totalWork *int64, workDone int64, totalElements *int64, elemIn, elemOut int64) (float64, bool) {
	if totalWork != nil {
		total := *totalWork
		if total <= 0 {
			if total == 0 {
				return 1.0, true
			}
			return 0, false
		}
		done := workDone
		if done < 0 {
			done = 0
		}
		prog := float64(done) / float64(total)
		if prog > 1.0 {
			prog = 1.0
		}
		return prog, true
	}

	if totalElements != nil {
		total := *totalElements
		if total <= 0 {
			if total == 0 {
				return 1.0, true
			}
			return 0, false
		}
		done := elemOut
		if done <= 0 && elemIn > 0 {
			done = elemIn
		}
		if done < 0 {
			done = 0
		}
		prog := float64(done) / float64(total)
		if prog > 1.0 {
			prog = 1.0
		}
		return prog, true
	}

	return 0, false
}

// Int64Ptr returns a pointer to the given int64 value.
func Int64Ptr(v int64) *int64 {
	return &v
}

// StageSnapshot represents point-in-time telemetry for a named stage in the pipeline.
type StageSnapshot interface {
	Name() string
	BufferSaturation() float64
	WorkProgress() (float64, bool)
	Pipes() []PipeSnapshot
	Snapshot() TelemetrySnapshot
	ActiveWorkers() int
}

type stageSnapshot struct {
	name          string
	snapshot      TelemetrySnapshot
	activeWorkers int
}

func (s *stageSnapshot) Name() string {
	return s.name
}

func (s *stageSnapshot) BufferSaturation() float64 {
	if len(s.snapshot.Pipes) > 0 {
		maxSat := 0.0
		for _, p := range s.snapshot.Pipes {
			if sat := p.BufferSaturation(); sat > maxSat {
				maxSat = sat
			}
		}
		return maxSat
	}
	if s.snapshot.BufferLimitBytes <= 0 {
		return 0
	}
	sat := float64(s.snapshot.BufferUsedBytes) / float64(s.snapshot.BufferLimitBytes)
	if sat < 0 {
		return 0
	}
	return sat
}

func (s *stageSnapshot) Pipes() []PipeSnapshot {
	return s.snapshot.Pipes
}

func (s *stageSnapshot) WorkProgress() (float64, bool) {
	return calculateProgress(s.snapshot.TotalWork, s.snapshot.WorkDone, s.snapshot.TotalElements, s.snapshot.ElementsIn, s.snapshot.ElementsOut)
}

func (s *stageSnapshot) Snapshot() TelemetrySnapshot {
	return s.snapshot
}

func (s *stageSnapshot) ActiveWorkers() int {
	if s.activeWorkers > 0 {
		return s.activeWorkers
	}
	return s.snapshot.ActiveWorkers
}

// NewStageSnapshot creates a new StageSnapshot.
func NewStageSnapshot(name string, snap TelemetrySnapshot) StageSnapshot {
	return &stageSnapshot{
		name:          name,
		snapshot:      snap,
		activeWorkers: snap.ActiveWorkers,
	}
}

// NewStageSnapshotWithWorkers creates a new StageSnapshot with explicit active worker routine count.
func NewStageSnapshotWithWorkers(name string, snap TelemetrySnapshot, activeWorkers int) StageSnapshot {
	snap.ActiveWorkers = activeWorkers
	return &stageSnapshot{
		name:          name,
		snapshot:      snap,
		activeWorkers: activeWorkers,
	}
}

// PipelineSnapshot represents an aggregate telemetry view of all stages in a pipeline.
type PipelineSnapshot interface {
	Stages() []StageSnapshot
	Stage(name string) (StageSnapshot, bool)
	ActiveWorkers() int
	MaxWorkers() int
	NumGoroutines() int
	BufferUsedBytes() int64
	BufferLimitBytes() int64
}

type pipelineSnapshot struct {
	stages        []StageSnapshot
	activeWorkers int
	maxWorkers    int
	numGoroutines int
}

func (p *pipelineSnapshot) Stages() []StageSnapshot {
	return p.stages
}

func (p *pipelineSnapshot) Stage(name string) (StageSnapshot, bool) {
	for _, s := range p.stages {
		if s.Name() == name {
			return s, true
		}
	}
	return nil, false
}

func (p *pipelineSnapshot) ActiveWorkers() int {
	if p.activeWorkers > 0 {
		return p.activeWorkers
	}
	total := 0
	for _, s := range p.stages {
		total += s.ActiveWorkers()
	}
	return total
}

func (p *pipelineSnapshot) MaxWorkers() int {
	return p.maxWorkers
}

func (p *pipelineSnapshot) NumGoroutines() int {
	if p.numGoroutines > 0 {
		return p.numGoroutines
	}
	return runtime.NumGoroutine()
}

func (p *pipelineSnapshot) BufferUsedBytes() int64 {
	var total int64
	for _, s := range p.stages {
		total += s.Snapshot().BufferUsedBytes
	}
	return total
}

func (p *pipelineSnapshot) BufferLimitBytes() int64 {
	var total int64
	for _, s := range p.stages {
		total += s.Snapshot().BufferLimitBytes
	}
	return total
}

// NewPipelineSnapshot creates a new PipelineSnapshot from a list of stage snapshots.
func NewPipelineSnapshot(stages ...StageSnapshot) PipelineSnapshot {
	return NewPipelineSnapshotWithWorkers(0, 0, stages...)
}

// NewPipelineSnapshotWithWorkers creates a PipelineSnapshot with scheduler worker pool capacity.
func NewPipelineSnapshotWithWorkers(activeWorkers, maxWorkers int, stages ...StageSnapshot) PipelineSnapshot {
	copied := make([]StageSnapshot, len(stages))
	copy(copied, stages)
	return &pipelineSnapshot{
		stages:        copied,
		activeWorkers: activeWorkers,
		maxWorkers:    maxWorkers,
		numGoroutines: runtime.NumGoroutine(),
	}
}
