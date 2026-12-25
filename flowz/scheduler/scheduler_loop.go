package scheduler

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/infinity6-ai/gox/flowz/internal/mustenvelop"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/task"
)

func (s *Scheduler) arbitrationLoop() {
	maxRoutines := s.opts.MaxRoutines
	if maxRoutines <= 0 {
		maxRoutines = 4
	}

	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	tickTicker := time.NewTicker(100 * time.Millisecond)
	defer tickTicker.Stop()

	var workerWg sync.WaitGroup
	defer workerWg.Wait()

	consecutiveStalls := 0

	for {
		select {
		case <-s.ctx.Done():
			return
		default:
		}

		entries := s.taskEntries()
		select {
		case <-tickTicker.C:
			s.emitTick(entries)
		default:
		}
		dispatchedAny := false

		// 0. Initialize newly registered tasks: StatusReady -> StatusStarting -> StatusRunning
		for _, e := range entries {
			st := e.state
			if st != nil && st.status.CompareAndSwap(int32(task.StatusReady), int32(task.StatusStarting)) {
				if err := e.task.RunBegin(s.ctx); err != nil {
					s.recordError(fmt.Errorf("scheduler task RunBegin: %w", err))
					return
				}
				st.status.Store(int32(task.StatusRunning))
			}
		}

		// 1. Process tasks ready for finalization: completed, 0 in-flight, and transition StatusRunning -> StatusFinalizing
		for _, e := range entries {
			st := e.state
			if st != nil && st.completed.Load() && st.inFlight.Load() == 0 && st.status.CompareAndSwap(int32(task.StatusRunning), int32(task.StatusFinalizing)) {
				dispatchedAny = true
				st.inFlight.Add(1)
				s.activeRoutines.Add(1)
				workerWg.Add(1)

				go func(targetTask task.Task, targetState *taskRuntimeState) {
					defer func() {
						if r := recover(); r != nil {
							var err error
							if e, ok := r.(error); ok {
								err = e
							} else {
								err = fmt.Errorf("%v", r)
							}

							stageID := targetTask.Name()
							if sn, ok := targetTask.(interface{ StageSnapshot() metric.StageSnapshot }); ok {
								stageID = sn.StageSnapshot().Name()
							}

							panicErr := fmt.Errorf("%s finalize panic: %w", stageID, err)
							s.recordError(mustenvelop.Envelop(s.ctx, panicErr))
						}

						targetState.status.Store(int32(task.StatusFinalized))
						s.activeRoutines.Add(-1)
						workerWg.Done()
						targetState.inFlight.Add(-1)
						s.wake()
					}()

					if err := targetTask.RunFinalize(s.ctx); err != nil {
						s.recordError(err)
					}
				}(e.task, st)
			}
		}

		// 2. Poll each running task for capacity demand (consumer-first priority)
		for i := len(entries) - 1; i >= 0; i-- {
			e := entries[i]
			st := e.state
			if st == nil || st.Status() != task.StatusRunning || st.completed.Load() {
				continue
			}

			netDemand := e.task.RoutineDemand(s.ctx)
			if netDemand <= 0 {
				continue
			}

			for d := 0; d < netDemand && int(s.activeRoutines.Load()) < maxRoutines && s.ctx.Err() == nil; d++ {
				dispatchedAny = true
				s.activeRoutines.Add(1)
				workerWg.Add(1)
				st.inFlight.Add(1)

				go func(targetTask task.Task, targetState *taskRuntimeState) {
					defer func() {
						if r := recover(); r != nil {
							var err error
							if e, ok := r.(error); ok {
								err = e
							} else {
								err = fmt.Errorf("%v", r)
							}

							stageID := targetTask.Name()
							if sn, ok := targetTask.(interface{ StageSnapshot() metric.StageSnapshot }); ok {
								stageID = sn.StageSnapshot().Name()
							}

							panicErr := fmt.Errorf("%s panic: %w", stageID, err)
							s.recordError(mustenvelop.Envelop(s.ctx, panicErr))
						}

						s.activeRoutines.Add(-1)
						workerWg.Done()
						targetState.inFlight.Add(-1)
						s.wake()
					}()

					err := targetTask.RunOne(s.ctx)
					if err == io.EOF {
						targetState.completed.Store(true)
					} else if err != nil && !errors.Is(err, context.Canceled) {
						s.recordError(err)
					}
				}(e.task, st)
			}
		}

		// 3. Check completion: all tasks finalized and 0 active workers
		allFinished := true
		for _, e := range entries {
			st := e.state
			if st == nil || st.Status() != task.StatusFinalized || st.inFlight.Load() > 0 {
				allFinished = false
				break
			}
		}

		if allFinished && s.activeRoutines.Load() == 0 {
			workerWg.Wait()
			s.emitTick(entries)
			return
		}

		if !dispatchedAny {
			if s.activeRoutines.Load() == 0 && !allFinished {
				consecutiveStalls++
				if consecutiveStalls >= 5 {
					var stalled []string
					for _, e := range entries {
						st := e.state
						if st == nil || st.Status() != task.StatusFinalized {
							name := e.task.Name()
							if sn, ok := e.task.(interface{ StageSnapshot() metric.StageSnapshot }); ok {
								name = sn.StageSnapshot().Name()
							}
							statusStr := "UNKNOWN"
							if st != nil {
								statusStr = st.Status().String()
							}
							stalled = append(stalled, fmt.Sprintf("%s (%s)", name, statusStr))
						}
					}

					s.recordError(fmt.Errorf("scheduler: deadlock detected, tasks stalled: %v", stalled))
					return
				}
			} else {
				consecutiveStalls = 0
			}

			select {
			case <-s.ctx.Done():
			case <-s.wakeCh:
			case <-ticker.C:
			case <-tickTicker.C:
				s.emitTick(entries)
			}
		} else {
			consecutiveStalls = 0
		}
	}
}

func (s *Scheduler) emitTick(entries []taskStateEntry) {
	if s.opts.Observer == nil {
		return
	}
	var stageSnaps []metric.StageSnapshot
	for _, e := range entries {
		activeWorkers := 0
		if e.state != nil {
			activeWorkers = int(e.state.inFlight.Load())
		}

		if sp, ok := e.task.(interface{ StageSnapshot() metric.StageSnapshot }); ok {
			snap := sp.StageSnapshot()
			if snap.ActiveWorkers() == 0 && activeWorkers > 0 {
				snap = metric.NewStageSnapshotWithWorkers(snap.Name(), snap.Snapshot(), activeWorkers)
			}
			stageSnaps = append(stageSnaps, snap)
		} else if np, ok := e.task.(interface {
			GetMetrics() metric.TelemetrySnapshot
		}); ok {
			snap := np.GetMetrics()
			snap.ActiveWorkers = activeWorkers
			stageSnaps = append(stageSnaps, metric.NewStageSnapshotWithWorkers(e.task.Name(), snap, activeWorkers))
		} else if np, ok := e.task.(interface {
			Metrics() metric.TelemetrySnapshot
		}); ok {
			snap := np.Metrics()
			snap.ActiveWorkers = activeWorkers
			stageSnaps = append(stageSnaps, metric.NewStageSnapshotWithWorkers(e.task.Name(), snap, activeWorkers))
		}
	}
	if len(stageSnaps) > 0 {
		maxRoutines := s.opts.MaxRoutines
		if maxRoutines <= 0 {
			maxRoutines = 4
		}
		pipeSnap := metric.NewPipelineSnapshotWithWorkers(
			int(s.activeRoutines.Load()),
			maxRoutines,
			stageSnaps...,
		)
		s.opts.Observer.OnTick(s.ctx, pipeSnap)
	}
}
