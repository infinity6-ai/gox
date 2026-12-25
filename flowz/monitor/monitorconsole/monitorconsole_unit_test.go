package monitorconsole_test

import . "github.com/infinity6-ai/gox/flowz/monitor/monitorconsole"

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/observer"
	"github.com/stretchr/testify/require"
)

func TestUnitMonitorConsoleRender(t *testing.T) {
	type testScenario struct {
		name         string
		logs         []observer.LogEntry
		stages       []metric.StageSnapshot
		expectSubstr []string
		refuseSubstr []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var buf bytes.Buffer
		mon := New(Options{
			Writer:       &buf,
			MaxLogLength: 50,
			GaugeWidth:   10,
		})

		for _, l := range s.logs {
			mon.OnLog(ctx, l)
		}

		snap := metric.NewPipelineSnapshot(s.stages...)
		output := mon.Render(snap)

		for _, exp := range s.expectSubstr {
			require.Contains(t, output, exp)
		}
		for _, ref := range s.refuseSubstr {
			require.NotContains(t, output, ref)
		}
	}

	t.Run("renders head gauge and last log message without timestamp", func(t *testing.T) {
		check(t, testScenario{
			name: "renders head gauge and last log message without timestamp",
			logs: []observer.LogEntry{
				{
					Stage:   observer.StageInfo{ID: "source_stage"},
					Level:   observer.LogLevelInfo,
					Message: "read batch of 100 files from bucket",
				},
				{
					Stage:   observer.StageInfo{ID: "transform_stage"},
					Level:   observer.LogLevelWarn,
					Message: "detected high memory usage on worker",
				},
			},
			stages: []metric.StageSnapshot{
				metric.NewStageSnapshot("source_stage", metric.TelemetrySnapshot{
					ElementsIn:       500,
					ElementsOut:      500,
					BytesIn:          1024,
					BytesOut:         1024,
					BufferUsedBytes:  200,
					BufferLimitBytes: 1000,
					Timestamp:        time.Now(),
				}),
				metric.NewStageSnapshot("transform_stage", metric.TelemetrySnapshot{
					ElementsIn:       500,
					ElementsOut:      450,
					BufferUsedBytes:  950,
					BufferLimitBytes: 1000,
					Timestamp:        time.Now(),
				}),
			},
			expectSubstr: []string{
				"● source_stage",
				"[██░░░░░░░░]  20%",
				"↳ [INFO] read batch of 100 files from bucket",
				"● transform_stage",
				"[██████████]  95% ⚠️",
				"↳ [WARN] detected high memory usage on worker",
				"── flowz ── in: 1.0k | out: 950",
			},
			refuseSubstr: []string{
				"┌", "┐", "│", "├", "┤", // No table borders
				"2026-", "14:", // No timestamps
			},
		})
	})

	t.Run("truncates long log messages with ellipsis to prevent line wrapping", func(t *testing.T) {
		check(t, testScenario{
			name: "truncates long log messages with ellipsis to prevent line wrapping",
			logs: []observer.LogEntry{
				{
					Stage:   observer.StageInfo{ID: "db_sink"},
					Level:   observer.LogLevelError,
					Message: "failed to connect to database host with an extraordinarily long connection error message that would definitely exceed eighty characters",
				},
			},
			stages: []metric.StageSnapshot{
				metric.NewStageSnapshot("db_sink", metric.TelemetrySnapshot{
					BufferUsedBytes:  10,
					BufferLimitBytes: 100,
					Timestamp:        time.Now(),
				}),
			},
			expectSubstr: []string{
				"● db_sink",
				"...", // Ellipsis present
			},
		})
	})

	t.Run("displays idle for stages without logs", func(t *testing.T) {
		check(t, testScenario{
			name: "displays idle for stages without logs",
			logs: nil,
			stages: []metric.StageSnapshot{
				metric.NewStageSnapshot("idle_stage", metric.TelemetrySnapshot{
					BufferUsedBytes:  0,
					BufferLimitBytes: 100,
					Timestamp:        time.Now(),
				}),
			},
			expectSubstr: []string{
				"● idle_stage",
				"↳ (idle)",
			},
		})
	})

	t.Run("renders active workers per stage and worker capacity in footer", func(t *testing.T) {
		var buf bytes.Buffer
		mon := New(Options{Writer: &buf})

		snap := metric.NewPipelineSnapshotWithWorkers(3, 8,
			metric.NewStageSnapshotWithWorkers("worker_stage", metric.TelemetrySnapshot{
				ElementsIn:       100,
				ElementsOut:      100,
				BufferUsedBytes:  512 * 1024,
				BufferLimitBytes: 1024 * 1024,
				Timestamp:        time.Now(),
			}, 3),
		)

		output := mon.Render(snap)
		require.Contains(t, output, "● worker_stage")
		require.Contains(t, output, "(3/8)")
		require.Contains(t, output, "workers: 3/8")
		require.Contains(t, output, "mem: 512.0 KB/1.0 MB (50%)")
	})
}

func TestUnitMonitorConsoleRetry(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var buf bytes.Buffer
		mon := New(Options{
			Writer: &buf,
		})

		mon.OnRetry(ctx, observer.RetryEntry{
			Stage:   observer.StageInfo{ID: "cluster_task"},
			Attempt: 2,
			Max:     5,
			Delay:   150 * time.Millisecond,
			Err:     errors.New("connection reset by peer"),
		})

		snap := metric.NewPipelineSnapshot(
			metric.NewStageSnapshot("cluster_task", metric.TelemetrySnapshot{
				Timestamp: time.Now(),
			}),
		)

		output := mon.Render(snap)
		require.Contains(t, output, "● cluster_task")
		require.Contains(t, output, "↳ [RETRY] retry 2/5 (backing off 150ms): connection reset by peer")
	}

	t.Run("records and renders retry status with attempt count and backoff delay", func(t *testing.T) {
		check(t, testScenario{
			name: "records and renders retry status with attempt count and backoff delay",
		})
	})
}

func TestUnitMonitorConsoleOnTickInPlace(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var buf mockCharDeviceWriter
		buf.mode = os.ModeCharDevice
		mon := New(Options{
			Writer:  &buf,
			InPlace: true,
		})

		now := time.Now()
		snap1 := metric.NewPipelineSnapshot(
			metric.NewStageSnapshot("stage1", metric.TelemetrySnapshot{
				ElementsOut: 100,
				Timestamp:   now,
			}),
		)
		mon.OnTick(ctx, snap1)
		firstOutput := buf.String()
		require.Contains(t, firstOutput, "● stage1")
		require.NotContains(t, firstOutput, "\033[") // First tick does not rewind

		// Second tick should emit ANSI rewind code
		buf.Reset()
		snap2 := metric.NewPipelineSnapshot(
			metric.NewStageSnapshot("stage1", metric.TelemetrySnapshot{
				ElementsOut: 300,
				Timestamp:   now.Add(100 * time.Millisecond),
			}),
		)
		mon.OnTick(ctx, snap2)
		secondOutput := buf.String()
		require.True(t, strings.HasPrefix(secondOutput, "\033["))
		require.Contains(t, secondOutput, "● stage1")

		// Verify that a non-terminal writer automatically disables in-place mode
		var nonTermBuf bytes.Buffer
		nonTermMon := New(Options{
			Writer:  &nonTermBuf,
			InPlace: true,
		})
		nonTermMon.OnTick(ctx, snap1)
		nonTermBuf.Reset()
		nonTermMon.OnTick(ctx, snap2)
		require.NotContains(t, nonTermBuf.String(), "\033[")

		// Verify that ForceTerminal keeps in-place enabled even on non-terminal writer
		var forcedBuf bytes.Buffer
		forcedMon := New(Options{
			Writer:        &forcedBuf,
			InPlace:       true,
			ForceTerminal: true,
		})
		forcedMon.OnTick(ctx, snap1)
		forcedBuf.Reset()
		forcedMon.OnTick(ctx, snap2)
		require.True(t, strings.HasPrefix(forcedBuf.String(), "\033["))
	}

	t.Run("in-place mode emits ANSI cursor reposition codes after first tick", func(t *testing.T) {
		check(t, testScenario{
			name: "in-place mode emits ANSI cursor reposition codes after first tick",
		})
	})
}

type mockFileInfo struct {
	mode os.FileMode
}

func (m mockFileInfo) Name() string       { return "mock" }
func (m mockFileInfo) Size() int64        { return 0 }
func (m mockFileInfo) Mode() os.FileMode  { return m.mode }
func (m mockFileInfo) ModTime() time.Time { return time.Time{} }
func (m mockFileInfo) IsDir() bool        { return false }
func (m mockFileInfo) Sys() any           { return nil }

type mockCharDeviceWriter struct {
	bytes.Buffer
	mode os.FileMode
}

func (w *mockCharDeviceWriter) Stat() (os.FileInfo, error) {
	return mockFileInfo{mode: w.mode}, nil
}

type mockWrappedWriter struct {
	inner io.Writer
}

func (w *mockWrappedWriter) Write(p []byte) (int, error) {
	return w.inner.Write(p)
}

func (w *mockWrappedWriter) Unwrap() io.Writer {
	return w.inner
}

func TestUnitMonitorConsoleIsTerminal(t *testing.T) {
	type testScenario struct {
		name     string
		writer   io.Writer
		termEnv  string
		expected bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		if s.termEnv != "" {
			t.Setenv("TERM", s.termEnv)
		} else {
			t.Setenv("TERM", "xterm-256color")
		}

		actual := IsTerminal(s.writer)
		require.Equal(t, s.expected, actual)
	}

	t.Run("returns false for nil writer", func(t *testing.T) {
		check(t, testScenario{
			name:     "returns false for nil writer",
			writer:   nil,
			expected: false,
		})
	})

	t.Run("returns false for in-memory buffer", func(t *testing.T) {
		check(t, testScenario{
			name:     "returns false for in-memory buffer",
			writer:   &bytes.Buffer{},
			expected: false,
		})
	})

	t.Run("returns true for character device terminal", func(t *testing.T) {
		check(t, testScenario{
			name: "returns true for character device terminal",
			writer: &mockCharDeviceWriter{
				mode: os.ModeCharDevice | 0620,
			},
			expected: true,
		})
	})

	t.Run("returns false for regular file", func(t *testing.T) {
		check(t, testScenario{
			name: "returns false for regular file",
			writer: &mockCharDeviceWriter{
				mode: 0644,
			},
			expected: false,
		})
	})

	t.Run("returns false when TERM is dumb even on character device", func(t *testing.T) {
		check(t, testScenario{
			name: "returns false when TERM is dumb even on character device",
			writer: &mockCharDeviceWriter{
				mode: os.ModeCharDevice | 0620,
			},
			termEnv:  "dumb",
			expected: false,
		})
	})

	t.Run("unwraps nested writer to detect underlying character device", func(t *testing.T) {
		check(t, testScenario{
			name: "unwraps nested writer to detect underlying character device",
			writer: &mockWrappedWriter{
				inner: &mockCharDeviceWriter{
					mode: os.ModeCharDevice | 0620,
				},
			},
			expected: true,
		})
	})
}

func TestUnitMonitorConsoleTaskPipes(t *testing.T) {
	type testScenario struct {
		name         string
		stage        metric.StageSnapshot
		log          observer.LogEntry
		expectSubstr []string
		expectedLine int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()

		var buf bytes.Buffer
		mon := New(Options{
			Writer:     &buf,
			GaugeWidth: 10,
		})

		mon.OnLog(ctx, s.log)
		snap := metric.NewPipelineSnapshot(s.stage)
		rendered, lines := mon.RenderWithLines(snap)

		for _, exp := range s.expectSubstr {
			require.Contains(t, rendered, exp)
		}

		require.Equal(t, s.expectedLine, lines)
	}

	t.Run("renders_separate_tasks_and_pipes_sections_with_directional_routing", func(t *testing.T) {
		total := int64(100)
		now := time.Now()
		check(t, testScenario{
			name: "task with in and out pipes",
			log: observer.LogEntry{
				Stage:   observer.StageInfo{ID: "event_enricher"},
				Level:   observer.LogLevelInfo,
				Message: "processed batch of 50 events",
			},
			stage: metric.NewStageSnapshot("event_enricher", metric.TelemetrySnapshot{
				Pipes: []metric.PipeSnapshot{
					metric.NewPipeSnapshotWithDirection("raw_events", metric.PipeDirIn, metric.TelemetrySnapshot{
						TotalElements:    &total,
						ElementsOut:      50,
						BufferUsedBytes:  200,
						BufferLimitBytes: 1000,
						Timestamp:        now,
					}),
					metric.NewPipeSnapshotWithDirection("enriched_events", metric.PipeDirOut, metric.TelemetrySnapshot{
						BufferUsedBytes:  800,
						BufferLimitBytes: 1000,
						Timestamp:        now,
					}),
				},
				Timestamp: now,
			}),
			expectSubstr: []string{
				"-- Tasks --",
				"● event_enricher",
				"(0/4): raw_events => enriched_events",
				"↳ [INFO] processed batch of 50 events",
				"○ idle",
				"-- Pipes --",
				"■ raw_events",
				"work: [█████░░░░░]  50%",
				"buf: [██░░░░░░░░]  20%",
				"■ enriched_events",
				"buf: [████████░░]  80%",
				"── flowz ──",
			},
			expectedLine: 10,
		})
	})
}
