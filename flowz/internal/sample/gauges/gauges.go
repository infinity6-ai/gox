// Package gauges provides a sample multi-stage pipeline demonstrating live console telemetry gauges and log rendering.
package gauges

import (
	"context"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/monitor/monitorconsole"
	"github.com/infinity6-ai/gox/flowz/observer"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Event models a high-velocity telemetry event.
type Event struct {
	ID        int64     `json:"id"`
	Timestamp time.Time `json:"timestamp"`
	Source    string    `json:"source"`
	Value     float64   `json:"value"`
	Payload   string    `json:"payload"`
}

// ByteSize estimates the memory footprint of Event for byte-budgeted pipe buffers.
func (e Event) ByteSize() int {
	return 48 + len(e.Source) + len(e.Payload)
}

// EnrichedEvent models an event tagged with category and anomaly detection scores.
type EnrichedEvent struct {
	Event
	Category string  `json:"category"`
	Score    float64 `json:"score"`
	Flagged  bool    `json:"flagged"`
}

// ByteSize estimates the memory footprint of EnrichedEvent.
func (e EnrichedEvent) ByteSize() int {
	return e.Event.ByteSize() + 32 + len(e.Category)
}

// Summary models an aggregated window batch.
type Summary struct {
	BatchID     int64     `json:"batch_id"`
	EventCount  int       `json:"event_count"`
	TotalScore  float64   `json:"total_score"`
	FlaggedCount int      `json:"flagged_count"`
	Timestamp   time.Time `json:"timestamp"`
}

// ByteSize estimates the memory footprint of Summary.
func (s Summary) ByteSize() int {
	return 64
}

// Options configures the Gauges sample pipeline execution.
type Options struct {
	// TotalEvents specifies the total number of simulated events to process. Defaults to 50,000 if <= 0.
	TotalEvents int64

	// BatchSize specifies items per split. Defaults to 50 if <= 0.
	BatchSize int

	// MaxConcurrency specifies maximum worker routines per stage. Defaults to 2 if <= 0.
	MaxConcurrency int

	// MaxWorkers specifies maximum global worker routines across all stages. Defaults to MaxConcurrency * 4 if <= 0.
	MaxWorkers int

	// BufferSize sets the maximum byte threshold for intermediate pipe buffers. Defaults to 32 KB if <= 0.
	BufferSize int64

	// SimulateLatency adds delays in the sink to simulate I/O backpressure. Defaults to 10ms.
	SimulateLatency time.Duration

	// SimulateRetries, if true, simulates intermittent retry warnings in the sink stage.
	SimulateRetries bool

	// Monitor, if true, enables the live console monitor. Defaults to true.
	Monitor bool

	// MonitorWriter sets the output destination for the console monitor. Defaults to os.Stderr.
	MonitorWriter io.Writer

	// MonitorInPlace, if true, updates the monitor in place using ANSI cursor rewinds.
	MonitorInPlace bool

	// MonitorForceTerminal, if true, treats the writer as an interactive terminal even if IsTerminal(w) is false.
	MonitorForceTerminal bool
}

// Result captures high-level execution statistics.
type Result struct {
	TotalEvents     int64         `json:"total_events"`
	TotalBatches    int64         `json:"total_batches"`
	TotalAnomalies  int64         `json:"total_anomalies"`
	Duration        time.Duration `json:"duration"`
	EventsPerSecond float64       `json:"events_per_second"`
}

// GeneratorTask streams simulated events into an output flowz.
type GeneratorTask struct {
	task.Base
	totalEvents int64
	batchSize   int
	writer      flowz.PipeWriter[Event]
	produced    atomic.Int64
	observer    observer.Observer
	mu          sync.Mutex
}

// NewGeneratorTask creates a generator producing up to totalEvents.
func NewGeneratorTask(totalEvents int64, batchSize int, pw flowz.PipeWriter[Event]) *GeneratorTask {
	if totalEvents <= 0 {
		totalEvents = 50_000
	}
	if batchSize <= 0 {
		batchSize = 50
	}
	return &GeneratorTask{
		totalEvents: totalEvents,
		batchSize:   batchSize,
		writer:      pw,
	}
}

func (t *GeneratorTask) getObserver() observer.Observer {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.observer
}

func (t *GeneratorTask) SetObserver(obs observer.Observer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.observer = obs
}

func (t *GeneratorTask) Name() string {
	return "event_generator"
}

func (t *GeneratorTask) StageSnapshot() metric.StageSnapshot {
	snap := t.writer.Pipe().Metrics()
	if t.totalEvents > 0 {
		total := t.totalEvents
		snap.TotalElements = &total
	}
	produced := t.produced.Load()
	snap.ElementsIn = produced
	snap.ElementsOut = produced
	snap.Pipes = []metric.PipeSnapshot{
		flowz.OutPipeSnapshot(t.writer),
	}
	return metric.NewStageSnapshot(t.Name(), snap)
}

func (t *GeneratorTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.Status() != task.StatusRunning || t.writer.IsFull() {
		return 0
	}
	if t.produced.Load() >= t.totalEvents {
		return 0
	}
	if t.ActiveRoutines() > 0 {
		return 0
	}
	return 1
}

func (t *GeneratorTask) RunBegin(ctx context.Context) error {
	t.writer.SetTotalElements(t.totalEvents)
	return nil
}

func (t *GeneratorTask) RunOne(ctx context.Context) error {
	cur := t.produced.Load()
	if cur >= t.totalEvents {
		return io.EOF
	}

	count := t.batchSize
	if cur+int64(count) > t.totalEvents {
		count = int(t.totalEvents - cur)
	}

	events := make([]Event, count)
	now := time.Now()
	sources := [4]string{"edge-node-1", "edge-node-2", "gateway-core", "ingress-east"}

	for i := 0; i < count; i++ {
		id := cur + int64(i) + 1
		events[i] = Event{
			ID:        id,
			Timestamp: now,
			Source:    sources[int(id)%len(sources)],
			Value:     float64(id%1000) / 10.0,
			Payload:   "telemetry_stream_payload_metric_sensor",
		}
	}

	sp := flowz.NewSliceSplit(events, true)
	if _, err := t.writer.SendSplits(ctx, []flowz.Split[Event]{sp}); err != nil {
		return fmt.Errorf("generator send splits: %w", err)
	}

	newTotal := t.produced.Add(int64(count))

	obs := t.getObserver()

	if obs != nil && (newTotal%(50_000) < int64(count) || newTotal == t.totalEvents) {
		obs.OnLog(ctx, observer.LogEntry{
			Stage:   observer.StageInfo{ID: t.Name()},
			Level:   observer.LogLevelInfo,
			Message: fmt.Sprintf("produced %d / %d events", newTotal, t.totalEvents),
		})
	}

	if newTotal >= t.totalEvents {
		return io.EOF
	}

	return nil
}

func (t *GeneratorTask) RunFinalize(ctx context.Context) error {
	if err := t.writer.Close(); err != nil {
		return fmt.Errorf("generator close writer: %w", err)
	}
	return nil
}

// EnricherTask transforms raw events into enriched events with anomaly scoring.
type EnricherTask struct {
	task.Base
	inPipe         flowz.Pipe[Event]
	writer         flowz.PipeWriter[EnrichedEvent]
	totalEvents    int64
	maxConcurrency int
	processed      atomic.Int64
	anomalies      atomic.Int64
	observer       observer.Observer
	mu             sync.Mutex
}

// NewEnricherTask creates an enricher transforming events from in into pw.
func NewEnricherTask(in flowz.Pipe[Event], pw flowz.PipeWriter[EnrichedEvent], totalEvents int64, maxConcurrency int) *EnricherTask {
	if maxConcurrency <= 0 {
		maxConcurrency = 2
	}
	return &EnricherTask{
		inPipe:         in,
		writer:         pw,
		totalEvents:    totalEvents,
		maxConcurrency: maxConcurrency,
	}
}

func (t *EnricherTask) getObserver() observer.Observer {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.observer
}

func (t *EnricherTask) SetObserver(obs observer.Observer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.observer = obs
}

func (t *EnricherTask) Name() string {
	return "event_enricher"
}

func (t *EnricherTask) StageSnapshot() metric.StageSnapshot {
	snap := t.writer.Pipe().Metrics()
	if t.totalEvents > 0 {
		total := t.totalEvents
		snap.TotalElements = &total
	}
	proc := t.processed.Load()
	snap.ElementsIn = proc
	snap.ElementsOut = proc
	snap.Pipes = []metric.PipeSnapshot{
		flowz.InPipeSnapshot(t.inPipe),
		flowz.OutPipeSnapshot(t.writer),
	}
	return metric.NewStageSnapshot(t.Name(), snap)
}

func (t *EnricherTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.inPipe == nil || t.writer.IsFull() {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Claim EOF
			}
			return 0
		}
		demand := min(ready, t.maxConcurrency) - active
		if demand < 0 {
			return 0
		}
		return demand
	}

	demand := t.maxConcurrency - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *EnricherTask) RunBegin(ctx context.Context) error {
	if t.totalEvents > 0 {
		t.writer.SetTotalElements(t.totalEvents)
	}
	return nil
}

func (t *EnricherTask) RunOne(ctx context.Context) error {
	if t.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[Event]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("enricher read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	buf := make([]Event, 256)
	enriched := make([]EnrichedEvent, 0, 256)
	var localAnomalies int64

	for {
		nr, rErr := split.Read(ctx, buf)
		for i := 0; i < nr; i++ {
			ev := buf[i]
			score := ev.Value * 1.42
			flagged := score > 120.0
			category := "nominal"
			if flagged {
				category = "anomaly_critical"
				localAnomalies++
			} else if score > 80.0 {
				category = "elevated"
			}

			enriched = append(enriched, EnrichedEvent{
				Event:    ev,
				Category: category,
				Score:    score,
				Flagged:  flagged,
			})
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("enricher read split items: %w", rErr)
		}
	}

	if len(enriched) > 0 {
		outSplit := flowz.NewSliceSplit(enriched, true)
		if _, err := t.writer.SendSplits(ctx, []flowz.Split[EnrichedEvent]{outSplit}); err != nil {
			return fmt.Errorf("enricher send split: %w", err)
		}

		t.processed.Add(int64(len(enriched)))
		curAnom := t.anomalies.Add(localAnomalies)

		obs := t.getObserver()

		if obs != nil && localAnomalies > 0 && curAnom%500 < localAnomalies {
			obs.OnLog(ctx, observer.LogEntry{
				Stage:   observer.StageInfo{ID: t.Name()},
				Level:   observer.LogLevelWarn,
				Message: fmt.Sprintf("anomaly spike detected: %d total flagged events", curAnom),
			})
		}
	}

	return err
}

func (t *EnricherTask) RunFinalize(ctx context.Context) error {
	if err := t.writer.Close(); err != nil {
		return fmt.Errorf("enricher close writer: %w", err)
	}
	return nil
}

// AggregatorTask aggregates enriched events into window summaries.
type AggregatorTask struct {
	task.Base
	inPipe         flowz.Pipe[EnrichedEvent]
	writer         flowz.PipeWriter[Summary]
	expectedEvents int64
	batchSize      int
	maxConcurrency int
	batches        atomic.Int64
	totalEvents    atomic.Int64
	observer       observer.Observer
	mu             sync.Mutex
}

// NewAggregatorTask creates an aggregator producing summaries into pw.
func NewAggregatorTask(in flowz.Pipe[EnrichedEvent], pw flowz.PipeWriter[Summary], expectedEvents int64, batchSize, maxConcurrency int) *AggregatorTask {
	if batchSize <= 0 {
		batchSize = 50
	}
	if maxConcurrency <= 0 {
		maxConcurrency = 2
	}
	return &AggregatorTask{
		inPipe:         in,
		writer:         pw,
		expectedEvents: expectedEvents,
		batchSize:      batchSize,
		maxConcurrency: maxConcurrency,
	}
}

func (t *AggregatorTask) getObserver() observer.Observer {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.observer
}

func (t *AggregatorTask) SetObserver(obs observer.Observer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.observer = obs
}

func (t *AggregatorTask) Name() string {
	return "window_aggregator"
}

func (t *AggregatorTask) StageSnapshot() metric.StageSnapshot {
	snap := t.writer.Pipe().Metrics()
	if t.expectedEvents > 0 {
		total := t.expectedEvents
		snap.TotalElements = &total
	}
	eventsIn := t.totalEvents.Load()
	snap.ElementsIn = eventsIn
	snap.ElementsOut = eventsIn
	snap.Pipes = []metric.PipeSnapshot{
		flowz.InPipeSnapshot(t.inPipe),
		flowz.OutPipeSnapshot(t.writer),
	}
	return metric.NewStageSnapshot(t.Name(), snap)
}

func (t *AggregatorTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.inPipe == nil || t.writer.IsFull() {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Claim EOF
			}
			return 0
		}
		demand := min(ready, t.maxConcurrency) - active
		if demand < 0 {
			return 0
		}
		return demand
	}

	demand := t.maxConcurrency - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *AggregatorTask) RunBegin(ctx context.Context) error {
	if t.expectedEvents > 0 && t.batchSize > 0 {
		expectedBatches := (t.expectedEvents + int64(t.batchSize) - 1) / int64(t.batchSize)
		t.writer.SetTotalElements(expectedBatches)
	}
	return nil
}

func (t *AggregatorTask) RunOne(ctx context.Context) error {
	if t.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[EnrichedEvent]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("aggregator read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	buf := make([]EnrichedEvent, 256)
	var count int
	var totalScore float64
	var flagged int

	for {
		nr, rErr := split.Read(ctx, buf)
		for i := 0; i < nr; i++ {
			ev := buf[i]
			count++
			totalScore += ev.Score
			if ev.Flagged {
				flagged++
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("aggregator read split items: %w", rErr)
		}
	}

	if count > 0 {
		batchID := t.batches.Add(1)
		t.totalEvents.Add(int64(count))

		summary := Summary{
			BatchID:      batchID,
			EventCount:   count,
			TotalScore:   totalScore,
			FlaggedCount: flagged,
			Timestamp:    time.Now(),
		}

		outSplit := flowz.NewSliceSplit([]Summary{summary}, true)
		if _, err := t.writer.SendSplits(ctx, []flowz.Split[Summary]{outSplit}); err != nil {
			return fmt.Errorf("aggregator send split: %w", err)
		}

		obs := t.getObserver()

		if obs != nil && batchID%200 == 0 {
			obs.OnLog(ctx, observer.LogEntry{
				Stage:   observer.StageInfo{ID: t.Name()},
				Level:   observer.LogLevelInfo,
				Message: fmt.Sprintf("window rollup: batch #%d aggregated", batchID),
			})
		}
	}

	return err
}

func (t *AggregatorTask) RunFinalize(ctx context.Context) error {
	if err := t.writer.Close(); err != nil {
		return fmt.Errorf("aggregator close writer: %w", err)
	}
	return nil
}

// SinkTask consumes window summaries, simulating cloud store persistence with backpressure and retries.
type SinkTask struct {
	task.Base
	inPipe          flowz.Pipe[Summary]
	expectedEvents  int64
	latency         time.Duration
	simulateRetries bool
	maxConcurrency  int
	batchesConsumed atomic.Int64
	eventsConsumed  atomic.Int64
	anomaliesFound  atomic.Int64
	observer        observer.Observer
	mu              sync.Mutex
}

// NewSinkTask creates a consumer sink attached to inPipe.
func NewSinkTask(in flowz.Pipe[Summary], expectedEvents int64, latency time.Duration, simulateRetries bool, maxConcurrency int) *SinkTask {
	if maxConcurrency <= 0 {
		maxConcurrency = 2
	}
	if latency <= 0 {
		latency = 10 * time.Millisecond
	}
	return &SinkTask{
		inPipe:          in,
		expectedEvents:  expectedEvents,
		latency:         latency,
		simulateRetries: simulateRetries,
		maxConcurrency:  maxConcurrency,
	}
}

func (t *SinkTask) getObserver() observer.Observer {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.observer
}

func (t *SinkTask) SetObserver(obs observer.Observer) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.observer = obs
}

func (t *SinkTask) Name() string {
	return "cloud_sink"
}

func (t *SinkTask) StageSnapshot() metric.StageSnapshot {
	var total *int64
	if t.expectedEvents > 0 {
		val := t.expectedEvents
		total = &val
	}
	snap := metric.TelemetrySnapshot{
		TotalElements: total,
		ElementsIn:    t.batchesConsumed.Load(),
		ElementsOut:   t.eventsConsumed.Load(),
		Timestamp:     time.Now(),
		Pipes: []metric.PipeSnapshot{
			flowz.InPipeSnapshot(t.inPipe),
		},
	}
	return metric.NewStageSnapshot(t.Name(), snap)
}

func (t *SinkTask) RoutineDemand(ctx context.Context) int {
	if ctx.Err() != nil || t.inPipe == nil {
		return 0
	}

	active := t.ActiveRoutines()
	if readyAware, ok := t.inPipe.(flowz.ReadinessAware); ok {
		ready := readyAware.ReadyNewSplits()
		if ready <= 0 {
			if count, known := t.inPipe.SplitCount(); known && count == 0 && active == 0 {
				return 1 // Claim EOF
			}
			return 0
		}
		demand := min(ready, t.maxConcurrency) - active
		if demand < 0 {
			return 0
		}
		return demand
	}

	demand := t.maxConcurrency - active
	if demand < 0 {
		return 0
	}
	return demand
}

func (t *SinkTask) RunOne(ctx context.Context) error {
	if t.inPipe == nil {
		return io.EOF
	}

	var splitBuf [1]flowz.Split[Summary]
	n, err := t.inPipe.ReadSplits(ctx, splitBuf[:])
	if err == io.EOF && n == 0 {
		return io.EOF
	}
	if err != nil && err != io.EOF {
		return fmt.Errorf("sink read splits: %w", err)
	}
	if n == 0 {
		return nil
	}

	split := splitBuf[0]
	defer split.Close()

	buf := make([]Summary, 16)
	for {
		nr, rErr := split.Read(ctx, buf)
		for i := 0; i < nr; i++ {
			s := buf[i]
			t.batchesConsumed.Add(1)
			t.eventsConsumed.Add(int64(s.EventCount))
			t.anomaliesFound.Add(int64(s.FlaggedCount))

			// Simulate intermittent I/O retry event
			if t.simulateRetries && s.BatchID%300 == 150 {
				obs := t.getObserver()
				if obs != nil {
					obs.OnRetry(ctx, observer.RetryEntry{
						Stage:   observer.StageInfo{ID: t.Name()},
						Attempt: 1,
						Max:     3,
						Delay:   100 * time.Millisecond,
						Err:     fmt.Errorf("temporary cloud storage 503 unavailable"),
					})
				}
			}

			// Simulate network latency for cloud write
			if t.latency > 0 {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(t.latency):
				}
			}
		}
		if rErr == io.EOF {
			break
		}
		if rErr != nil {
			return fmt.Errorf("sink read split items: %w", rErr)
		}
	}

	if err == io.EOF {
		obs := t.getObserver()
		if obs != nil {
			obs.OnLog(ctx, observer.LogEntry{
				Stage:   observer.StageInfo{ID: t.Name()},
				Level:   observer.LogLevelInfo,
				Message: fmt.Sprintf("completed persistence: %d batches stored", t.batchesConsumed.Load()),
			})
		}
	}

	return err
}

// Run executes the complete multi-stage pipeline and returns execution results.
func Run(ctx context.Context, opts Options) (Result, error) {
	totalEvents := opts.TotalEvents
	if totalEvents <= 0 {
		totalEvents = 50_000
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 50
	}
	maxConcurrency := opts.MaxConcurrency
	if maxConcurrency <= 0 {
		maxConcurrency = 2
	}
	latency := opts.SimulateLatency
	if latency <= 0 {
		latency = 10 * time.Millisecond
	}

	bufSize := opts.BufferSize
	if bufSize <= 0 {
		bufSize = 32 * 1024
	}
	summaryBufSize := bufSize / 32
	if summaryBufSize < 512 {
		summaryBufSize = 512
	}

	pw1 := flowz.NewPipe[Event](flowz.BufferOptions{
		Name:     "raw_events",
		MinBytes: 4 * 1024,
		MaxBytes: bufSize,
	})
	pw2 := flowz.NewPipe[EnrichedEvent](flowz.BufferOptions{
		Name:     "enriched_events",
		MinBytes: 4 * 1024,
		MaxBytes: bufSize,
	})
	pw3 := flowz.NewPipe[Summary](flowz.BufferOptions{
		Name:     "window_summaries",
		MinBytes: 256,
		MaxBytes: summaryBufSize,
	})

	genTask := NewGeneratorTask(totalEvents, batchSize, pw1)
	enrichTask := NewEnricherTask(pw1.Pipe(), pw2, totalEvents, maxConcurrency)
	aggTask := NewAggregatorTask(pw2.Pipe(), pw3, totalEvents, batchSize, maxConcurrency)
	sinkTask := NewSinkTask(pw3.Pipe(), totalEvents, opts.SimulateLatency, opts.SimulateRetries, maxConcurrency)

	var obs observer.Observer
	if opts.Monitor {
		obs = monitorconsole.New(monitorconsole.Options{
			Writer:        opts.MonitorWriter,
			InPlace:       opts.MonitorInPlace,
			ForceTerminal: opts.MonitorForceTerminal,
		})
		genTask.SetObserver(obs)
		enrichTask.SetObserver(obs)
		aggTask.SetObserver(obs)
		sinkTask.SetObserver(obs)
	}

	maxWorkers := opts.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = maxConcurrency * 4
	}

	sched := scheduler.New(scheduler.Options{
		MaxRoutines: maxWorkers,
		Observer:    obs,
	})
	sched.Register(genTask)
	sched.Register(enrichTask)
	sched.Register(aggTask)
	sched.Register(sinkTask)

	startTime := time.Now()
	if err := sched.Run(ctx); err != nil {
		return Result{}, fmt.Errorf("gauges pipeline execution: %w", err)
	}
	duration := time.Since(startTime)

	eventsTotal := sinkTask.eventsConsumed.Load()
	batchesTotal := sinkTask.batchesConsumed.Load()
	anomaliesTotal := sinkTask.anomaliesFound.Load()

	rate := 0.0
	if duration.Seconds() > 0 {
		rate = float64(eventsTotal) / duration.Seconds()
	}

	return Result{
		TotalEvents:     eventsTotal,
		TotalBatches:    batchesTotal,
		TotalAnomalies:  anomaliesTotal,
		Duration:        duration,
		EventsPerSecond: rate,
	}, nil
}
