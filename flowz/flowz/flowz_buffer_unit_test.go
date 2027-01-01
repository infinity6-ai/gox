package flowz_test

import . "github.com/infinity6-ai/gox/flowz/flowz"

import (
	"context"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitPipeBufferAndReadiness(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		rt := RuntimeFrom(ctx)

		writer := NewPipe[int](BufferOptions{
			MinBytes: 1024,
			MaxBytes: 1024 * 1024,
		})
		reader := writer.GetPipe()

		// Verify readiness aware
		readyAware, ok := reader.(ReadinessAware)
		require.True(t, ok)
		readySplits, err := readyAware.IsReadyNewSplits(rt)
		require.NoError(t, err)
		require.Equal(t, 0, readySplits)
		readyRead, err := readyAware.IsReadyToRead(rt)
		require.NoError(t, err)
		require.Equal(t, 0, readyRead)
		isFull, err := readyAware.IsFull(rt)
		require.NoError(t, err)
		require.False(t, isFull)

		// Send two splits
		split1 := NewSliceSplit([]int{1, 2, 3}, true)
		split2 := NewSliceSplit([]int{4, 5, 6}, true)

		sent, err := writer.SendSplits(ctx, []Split[int]{split1, split2})
		require.NoError(t, err)
		require.Equal(t, 2, sent)

		readySplits, err = readyAware.IsReadyNewSplits(rt)
		require.NoError(t, err)
		require.Equal(t, 2, readySplits)
		readyRead, err = readyAware.IsReadyToRead(rt)
		require.NoError(t, err)
		require.Equal(t, 2, readyRead)

		// Close writer
		require.NoError(t, writer.Close())

		// Splits are still in buffer, so readiness returns count without EOF
		readySplits, err = readyAware.IsReadyNewSplits(rt)
		require.NoError(t, err)
		require.Equal(t, 2, readySplits)

		// Consumer reads splits
		splitDst := make([]Split[int], 2)
		n, err := reader.ReadSplits(ctx, splitDst)
		require.NoError(t, err)
		require.Equal(t, 2, n)

		// Once drained, readiness returns (0, io.EOF)
		readySplits, err = readyAware.IsReadyNewSplits(rt)
		require.Equal(t, 0, readySplits)
		require.ErrorIs(t, err, io.EOF)
		readyRead, err = readyAware.IsReadyToRead(rt)
		require.Equal(t, 0, readyRead)
		require.ErrorIs(t, err, io.EOF)

		// Drained, next read returns io.EOF
		n, err = reader.ReadSplits(ctx, splitDst)
		require.Equal(t, 0, n)
		require.ErrorIs(t, err, io.EOF)

		// Inspect telemetry metrics
		metrics := reader.GetMetrics()
		require.Equal(t, int64(6), metrics.ElementsIn)
		require.Equal(t, int64(6), metrics.ElementsOut)
	}

	t.Run("send_splits_read_splits_and_telemetry", func(t *testing.T) {
		check(t, testScenario{
			name: "PipeBuffer vectorized lifecycle",
		})
	})
}

func TestUnitPipeNames(t *testing.T) {
	type testScenario struct {
		name         string
		optsName     string
		expectCustom bool
		expectPrefix string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		pw := NewPipe[string](BufferOptions{
			Name: s.optsName,
		})
		pipe := pw.GetPipe()

		require.Equal(t, pw.GetName(), pipe.GetName())

		if s.expectCustom {
			require.Equal(t, s.optsName, pipe.GetName())
		} else {
			require.Contains(t, pipe.GetName(), s.expectPrefix)
		}
	}

	t.Run("uses_explicit_name_when_configured", func(t *testing.T) {
		check(t, testScenario{
			name:         "Explicit name",
			optsName:     "custom_events",
			expectCustom: true,
		})
	})

	t.Run("auto_generates_typed_pipe_name_when_empty", func(t *testing.T) {
		check(t, testScenario{
			name:         "Auto-generated name",
			optsName:     "",
			expectCustom: false,
			expectPrefix: "pipe[string]-",
		})
	})
}

func TestUnitPipeWriterSetTotalElements(t *testing.T) {
	type testScenario struct {
		name  string
		total int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		pw := NewPipe[int](BufferOptions{})
		pipe := pw.GetPipe()

		require.Nil(t, pipe.GetMetrics().TotalElements)

		pw.SetTotalElements(s.total)
		snap := pipe.GetMetrics()
		require.NotNil(t, snap.TotalElements)
		require.Equal(t, s.total, *snap.TotalElements)
	}

	t.Run("announces_total_elements_at_runtime", func(t *testing.T) {
		check(t, testScenario{
			name:  "Announce 5000 items",
			total: 5000,
		})
	})
}

func TestUnitPipeWriterSetWork(t *testing.T) {
	type testScenario struct {
		name      string
		totalWork int64
		workDone  int64
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		pw := NewPipe[int](BufferOptions{})
		pipe := pw.GetPipe()

		require.Nil(t, pipe.GetMetrics().TotalWork)
		require.Equal(t, int64(0), pipe.GetMetrics().WorkDone)

		pw.SetTotalWork(s.totalWork)
		pw.SetWorkDone(s.workDone)

		snap := pipe.GetMetrics()
		require.NotNil(t, snap.TotalWork)
		require.Equal(t, s.totalWork, *snap.TotalWork)
		require.Equal(t, s.workDone, snap.WorkDone)
	}

	t.Run("announces_custom_work_units_and_progress_at_runtime", func(t *testing.T) {
		check(t, testScenario{
			name:      "Announce 50 MB total and 25 MB done",
			totalWork: 50 * 1024 * 1024,
			workDone:  25 * 1024 * 1024,
		})
	})
}

func TestUnitPipeBufferReadinessLifecycle(t *testing.T) {
	type testScenario struct {
		name          string
		initialSplits int
		closeEarly    bool
		drainAfter    bool
		wantReadyPre  int
		wantErrPre    error
		wantReadyPost int
		wantErrPost   error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		rt := RuntimeFrom(ctx)
		pw := NewPipe[int](BufferOptions{})
		p := pw.GetPipe()

		readyAware, ok := p.(ReadinessAware)
		require.True(t, ok)

		if s.initialSplits > 0 {
			splits := make([]Split[int], s.initialSplits)
			for i := 0; i < s.initialSplits; i++ {
				splits[i] = NewSliceSplit([]int{i}, true)
			}
			_, err := pw.SendSplits(ctx, splits)
			require.NoError(t, err)
		}

		if s.closeEarly {
			require.NoError(t, pw.Close())
		}

		ready, err := readyAware.IsReadyNewSplits(rt)
		if s.wantErrPre != nil {
			require.ErrorIs(t, err, s.wantErrPre)
		} else {
			require.NoError(t, err)
		}
		require.Equal(t, s.wantReadyPre, ready)

		readyRead, err := readyAware.IsReadyToRead(rt)
		if s.wantErrPre != nil {
			require.ErrorIs(t, err, s.wantErrPre)
		} else {
			require.NoError(t, err)
		}
		require.Equal(t, s.wantReadyPre, readyRead)

		if s.drainAfter {
			if !s.closeEarly {
				require.NoError(t, pw.Close())
			}
			dst := make([]Split[int], s.initialSplits)
			if s.initialSplits > 0 {
				n, rErr := p.ReadSplits(ctx, dst)
				require.NoError(t, rErr)
				require.Equal(t, s.initialSplits, n)
			}

			readyAfter, rErr := readyAware.IsReadyNewSplits(rt)
			if s.wantErrPost != nil {
				require.ErrorIs(t, rErr, s.wantErrPost)
			} else {
				require.NoError(t, rErr)
			}
			require.Equal(t, s.wantReadyPost, readyAfter)

			readyReadAfter, rErr := readyAware.IsReadyToRead(rt)
			if s.wantErrPost != nil {
				require.ErrorIs(t, rErr, s.wantErrPost)
			} else {
				require.NoError(t, rErr)
			}
			require.Equal(t, s.wantReadyPost, readyReadAfter)
		}
	}

	t.Run("empty_open_pipe_returns_zero_and_nil", func(t *testing.T) {
		check(t, testScenario{
			name:         "empty open pipe",
			wantReadyPre: 0,
			wantErrPre:   nil,
		})
	})

	t.Run("empty_closed_pipe_immediately_returns_eof", func(t *testing.T) {
		check(t, testScenario{
			name:         "empty closed pipe",
			closeEarly:   true,
			wantReadyPre: 0,
			wantErrPre:   io.EOF,
		})
	})

	t.Run("populated_open_pipe_returns_count", func(t *testing.T) {
		check(t, testScenario{
			name:          "populated open pipe",
			initialSplits: 3,
			wantReadyPre:  3,
			wantErrPre:    nil,
		})
	})

	t.Run("populated_closed_pipe_returns_count_until_drained_then_eof", func(t *testing.T) {
		check(t, testScenario{
			name:          "populated closed pipe drained",
			initialSplits: 2,
			closeEarly:    true,
			drainAfter:    true,
			wantReadyPre:  2,
			wantErrPre:    nil,
			wantReadyPost: 0,
			wantErrPost:   io.EOF,
		})
	})
}

func TestUnitPipeBufferRuntimeCancellationAndZeroValuePanic(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt := RuntimeFrom(ctx)

	pw := NewPipe[int](BufferOptions{})
	pipe := pw.GetPipe()

	// Canceled context returns error
	readySplits, err := pipe.IsReadyNewSplits(rt)
	require.Error(t, err)
	require.Contains(t, err.Error(), "context canceled")
	require.Equal(t, 0, readySplits)

	readyRead, err := pipe.IsReadyToRead(rt)
	require.Error(t, err)
	require.Contains(t, err.Error(), "context canceled")
	require.Equal(t, 0, readyRead)

	isFull, err := pipe.IsFull(rt)
	require.Error(t, err)
	require.Contains(t, err.Error(), "context canceled")
	require.False(t, isFull)

	// Zero-value runtime panics
	var zeroRt Runtime
	require.PanicsWithValue(t, "flowz: runtime context cannot be nil", func() {
		_, _ = pipe.IsReadyNewSplits(zeroRt)
	})
	require.PanicsWithValue(t, "flowz: runtime context cannot be nil", func() {
		_, _ = pipe.IsReadyToRead(zeroRt)
	})
	require.PanicsWithValue(t, "flowz: runtime context cannot be nil", func() {
		_, _ = pipe.IsFull(zeroRt)
	})
}
