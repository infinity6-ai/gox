// Package monitorconsole provides a minimalist console telemetry monitor rendering live stage gauges and latest logs.
package monitorconsole

import (
	"context"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/observer"
)

// Options configures console monitor rendering and thresholds.
type Options struct {
	// Writer specifies the output destination. Defaults to os.Stderr if nil.
	Writer io.Writer

	// MaxLogLength limits the maximum character length for log messages to prevent terminal wrapping.
	// Defaults to 80 if <= 0.
	MaxLogLength int

	// GaugeWidth sets the character width of the [████░░░░] saturation bar. Defaults to 10 if <= 0.
	GaugeWidth int

	// InPlace, if true, rewinds the cursor using ANSI escape sequences to update in place.
	InPlace bool

	// ForceTerminal, if true, treats Writer as an interactive character device TTY even if IsTerminal(w) is false.
	ForceTerminal bool

	// HideLogIfEmpty, if true, omits the log line when no log has been received for that stage.
	HideLogIfEmpty bool
}

type stageLog struct {
	level   string
	message string
}

type prevSnapshot struct {
	elementsOut int64
	bytesOut    int64
	timestamp   time.Time
}

// ConsoleMonitor observes pipeline execution and renders minimalist head gauges with last logs.
// It implements observer.Observer.
type ConsoleMonitor struct {
	mu             sync.RWMutex
	opts           Options
	writer         io.Writer
	maxLogLength   int
	gaugeWidth     int
	lastLogs       map[string]stageLog
	prev           map[string]prevSnapshot
	prevPipes      map[string]prevSnapshot
	linesPrevDrawn int
}

// New creates a new ConsoleMonitor with configured options.
func New(opts Options) *ConsoleMonitor {
	w := opts.Writer
	if w == nil {
		w = os.Stderr
	}
	maxLog := opts.MaxLogLength
	if maxLog <= 0 {
		maxLog = 80
	}
	gWidth := opts.GaugeWidth
	if gWidth <= 0 {
		gWidth = 10
	}

	if opts.InPlace && !opts.ForceTerminal && !IsTerminal(w) {
		opts.InPlace = false
	}

	return &ConsoleMonitor{
		opts:         opts,
		writer:       w,
		maxLogLength: maxLog,
		gaugeWidth:   gWidth,
		lastLogs:     make(map[string]stageLog),
		prev:         make(map[string]prevSnapshot),
		prevPipes:    make(map[string]prevSnapshot),
	}
}

// OnSpanBegin satisfies observer.Observer.
func (m *ConsoleMonitor) OnSpanBegin(ctx context.Context, span observer.Span) {}

// OnSpanEnd satisfies observer.Observer.
func (m *ConsoleMonitor) OnSpanEnd(ctx context.Context, span observer.Span) {}

// OnRetry records retry warnings under the given stage ID.
func (m *ConsoleMonitor) OnRetry(ctx context.Context, entry observer.RetryEntry) {
	stageID := entry.Stage.ID
	if stageID == "" {
		stageID = "pipeline"
	}

	msg := fmt.Sprintf("retry %d/%d (backing off %v): %v", entry.Attempt, entry.Max, entry.Delay, entry.Err)
	m.recordLog(stageID, "RETRY", msg)
}

// OnLog records the most recent log entry for the given stage ID.
func (m *ConsoleMonitor) OnLog(ctx context.Context, entry observer.LogEntry) {
	stageID := entry.Stage.ID
	if stageID == "" {
		stageID = "pipeline"
	}

	levelStr := "INFO"
	switch entry.Level {
	case observer.LogLevelDebug:
		levelStr = "DEBUG"
	case observer.LogLevelInfo:
		levelStr = "INFO"
	case observer.LogLevelWarn:
		levelStr = "WARN"
	case observer.LogLevelError:
		levelStr = "ERROR"
	}

	msg := entry.Message
	if entry.Err != nil {
		msg = fmt.Sprintf("%s: %v", msg, entry.Err)
	}

	m.recordLog(stageID, levelStr, msg)
}

func (m *ConsoleMonitor) recordLog(stageID, level, message string) {
	cleanMsg := strings.TrimSpace(strings.ReplaceAll(message, "\n", " "))
	if len(cleanMsg) > m.maxLogLength {
		cleanMsg = cleanMsg[:m.maxLogLength-3] + "..."
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.lastLogs[stageID] = stageLog{
		level:   level,
		message: cleanMsg,
	}
}

// OnTick renders current pipeline telemetry and latest log lines to Writer.
func (m *ConsoleMonitor) OnTick(ctx context.Context, snap metric.PipelineSnapshot) {
	output, lineCount := m.RenderWithLines(snap)

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.opts.InPlace && m.linesPrevDrawn > 0 {
		// Rewind cursor up by linesPrevDrawn
		fmt.Fprintf(m.writer, "\033[%dA", m.linesPrevDrawn)
	}

	fmt.Fprint(m.writer, output)
	m.linesPrevDrawn = lineCount
}

// Render formats the current pipeline snapshot into a string without writing.
func (m *ConsoleMonitor) Render(snap metric.PipelineSnapshot) string {
	out, _ := m.RenderWithLines(snap)
	return out
}

// RenderWithLines formats the pipeline snapshot and returns the string and total lines rendered.
func (m *ConsoleMonitor) RenderWithLines(snap metric.PipelineSnapshot) (string, int) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var sb strings.Builder
	stages := snap.Stages()
	lineCount := 0

	var totalIn, totalOut, totalInFlight, totalErrors int64
	var totalBufUsed, totalBufLimit int64

	// 1. Tasks section header
	sb.WriteString("-- Tasks --\n")
	lineCount++

	maxWorkers := snap.MaxWorkers()
	if maxWorkers <= 0 {
		maxWorkers = 4
	}

	nameWidth := 16
	for _, st := range stages {
		if l := len(st.Name()); l > nameWidth {
			nameWidth = l
		}
	}
	if nameWidth < 4 {
		nameWidth = 4
	}

	totalActiveWorkers := 0
	uniquePipes := make(map[string]metric.PipeSnapshot)
	var pipeOrder []string

	for _, st := range stages {
		name := st.Name()
		ts := st.Snapshot()
		workers := st.ActiveWorkers()
		totalActiveWorkers += workers

		totalIn += ts.ElementsIn
		totalOut += ts.ElementsOut
		totalInFlight += ts.InFlight
		totalErrors += ts.Errors

		var inPipes, outPipes []string
		pipes := st.Pipes()
		if len(pipes) > 0 {
			for _, p := range pipes {
				if _, seen := uniquePipes[p.Name]; !seen {
					uniquePipes[p.Name] = p
					pipeOrder = append(pipeOrder, p.Name)
					totalBufUsed += p.BufferUsedBytes
					totalBufLimit += p.BufferLimitBytes
				} else {
					if p.BufferLimitBytes > 0 && uniquePipes[p.Name].BufferLimitBytes == 0 {
						uniquePipes[p.Name] = p
					}
				}
				if p.Direction == metric.PipeDirIn {
					inPipes = append(inPipes, p.Name)
				} else if p.Direction == metric.PipeDirOut {
					outPipes = append(outPipes, p.Name)
				} else {
					outPipes = append(outPipes, p.Name)
				}
			}
		} else if ts.BufferLimitBytes > 0 {
			pName := name
			if _, seen := uniquePipes[pName]; !seen {
				uniquePipes[pName] = metric.NewPipeSnapshotWithDirection(pName, metric.PipeDirOut, ts)
				pipeOrder = append(pipeOrder, pName)
				totalBufUsed += ts.BufferUsedBytes
				totalBufLimit += ts.BufferLimitBytes
			}
			outPipes = append(outPipes, pName)
		}

		// Line 1: Task routing and workers
		workerSat := float64(workers) / float64(maxWorkers)
		workerBar := renderGauge(workerSat, m.gaugeWidth)

		var routing string
		inStr := strings.Join(inPipes, ", ")
		outStr := strings.Join(outPipes, ", ")
		if inStr != "" && outStr != "" {
			routing = fmt.Sprintf(": %s => %s", inStr, outStr)
		} else if inStr != "" {
			routing = fmt.Sprintf(": %s =>", inStr)
		} else if outStr != "" {
			routing = fmt.Sprintf(": => %s", outStr)
		}

		taskLine := fmt.Sprintf("● %-*s  [%s] (%d/%d)%s\n", nameWidth, name, workerBar, workers, maxWorkers, routing)
		sb.WriteString(taskLine)
		lineCount++

		// Line 2: Last log line directly underneath
		lastLog, hasLog := m.lastLogs[name]
		if hasLog {
			logLine := fmt.Sprintf("  ↳ [%s] %s\n", lastLog.level, lastLog.message)
			sb.WriteString(logLine)
			lineCount++
		} else if !m.opts.HideLogIfEmpty {
			sb.WriteString("  ↳ (idle)\n")
			lineCount++
		}
	}

	// Idle worker pool row
	idleWorkers := maxWorkers - totalActiveWorkers
	if idleWorkers < 0 {
		idleWorkers = 0
	}
	idleSat := float64(idleWorkers) / float64(maxWorkers)
	idleBar := renderGauge(idleSat, m.gaugeWidth)
	idleLine := fmt.Sprintf("○ %-*s  [%s] (%d/%d)\n", nameWidth, "idle", idleBar, idleWorkers, maxWorkers)
	sb.WriteString(idleLine)
	lineCount++

	// 2. Pipes section
	if len(pipeOrder) > 0 {
		sb.WriteString("\n-- Pipes --\n")
		lineCount += 2

		pipeNameWidth := 16
		for _, pName := range pipeOrder {
			if l := len(pName); l > pipeNameWidth {
				pipeNameWidth = l
			}
		}

		for _, pName := range pipeOrder {
			p := uniquePipes[pName]
			pts := p.Snapshot

			// Pipe rate calculation from previous snapshot
			prev, hasPrev := m.prevPipes[pName]
			var elemRate, byteRate float64
			curElems := pts.ElementsOut
			if curElems == 0 && pts.ElementsIn > 0 {
				curElems = pts.ElementsIn
			}
			curBytes := pts.BytesOut
			if curBytes == 0 && pts.BytesIn > 0 {
				curBytes = pts.BytesIn
			}

			if hasPrev {
				dt := pts.Timestamp.Sub(prev.timestamp).Seconds()
				if dt > 0.05 {
					elemRate = float64(curElems-prev.elementsOut) / dt
					byteRate = float64(curBytes-prev.bytesOut) / dt
					if elemRate < 0 {
						elemRate = 0
					}
					if byteRate < 0 {
						byteRate = 0
					}
				}
			}
			m.prevPipes[pName] = prevSnapshot{
				elementsOut: curElems,
				bytesOut:    curBytes,
				timestamp:   pts.Timestamp,
			}

			// Work progress gauge
			workPart := ""
			if prog, hasProg := p.WorkProgress(); hasProg {
				workBar := renderGauge(prog, m.gaugeWidth)
				workPart = fmt.Sprintf("work: [%s] %3.0f%%", workBar, prog*100)
			} else if curElems > 0 {
				workPart = fmt.Sprintf("stream: %s elems", formatCount(curElems))
			}

			// Buffer saturation gauge
			bufPart := ""
			pSat := p.BufferSaturation()
			if p.BufferLimitBytes > 0 || pts.BufferLimitBytes > 0 {
				bufBar := renderGauge(pSat, m.gaugeWidth)
				warnBadge := ""
				if pSat >= 0.85 {
					warnBadge = " ⚠️"
				}
				bufPart = fmt.Sprintf("buf: [%s] %3.0f%%%s", bufBar, pSat*100, warnBadge)
			}

			// Speed & memory
			ratePart := fmt.Sprintf("%8s (%8s)", formatRate(elemRate), formatBytes(byteRate))
			memPart := ""
			limit := p.BufferLimitBytes
			if limit <= 0 {
				limit = pts.BufferLimitBytes
			}
			used := p.BufferUsedBytes
			if used <= 0 {
				used = pts.BufferUsedBytes
			}
			if limit > 0 {
				memPart = fmt.Sprintf("(%s / %s)", formatMemory(used), formatMemory(limit))
			} else if used > 0 {
				memPart = fmt.Sprintf("(%s)", formatMemory(used))
			}

			var pipeLineParts []string
			pipeLineParts = append(pipeLineParts, fmt.Sprintf("■ %-*s", pipeNameWidth, pName))
			if workPart != "" {
				pipeLineParts = append(pipeLineParts, workPart)
			}
			if bufPart != "" {
				pipeLineParts = append(pipeLineParts, bufPart)
			}
			pipeLineParts = append(pipeLineParts, ratePart)
			if memPart != "" {
				pipeLineParts = append(pipeLineParts, memPart)
			}

			pipeLine := strings.Join(pipeLineParts, "  ") + "\n"
			sb.WriteString(pipeLine)
			lineCount++
		}
	}

	// 4. Summary footer
	var parts []string
	parts = append(parts, fmt.Sprintf("in: %s", formatCount(totalIn)))
	parts = append(parts, fmt.Sprintf("out: %s", formatCount(totalOut)))

	activeWorkers := snap.ActiveWorkers()
	if maxWorkers > 0 {
		parts = append(parts, fmt.Sprintf("workers: %d/%d", activeWorkers, maxWorkers))
	} else if activeWorkers > 0 {
		parts = append(parts, fmt.Sprintf("workers: %d", activeWorkers))
	}

	parts = append(parts, fmt.Sprintf("in-flight: %d", totalInFlight))

	if totalBufLimit > 0 {
		memPct := float64(totalBufUsed) / float64(totalBufLimit) * 100
		parts = append(parts, fmt.Sprintf("mem: %s/%s (%.0f%%)",
			formatMemory(totalBufUsed), formatMemory(totalBufLimit), memPct))
	} else if totalBufUsed > 0 {
		parts = append(parts, fmt.Sprintf("mem: %s", formatMemory(totalBufUsed)))
	}

	parts = append(parts, fmt.Sprintf("errors: %d", totalErrors))

	footer := fmt.Sprintf("\n── flowz ── %s\n", strings.Join(parts, " | "))
	sb.WriteString(footer)
	lineCount += 2

	return sb.String(), lineCount
}

func renderGauge(sat float64, width int) string {
	if sat < 0 {
		sat = 0
	}
	filled := int(math.Round(sat * float64(width)))
	if filled > width {
		filled = width
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func formatRate(r float64) string {
	if r >= 1_000_000 {
		return fmt.Sprintf("%.1fM/s", r/1_000_000)
	}
	if r >= 1_000 {
		return fmt.Sprintf("%.1fk/s", r/1_000)
	}
	return fmt.Sprintf("%.0f/s", r)
}

func formatBytes(b float64) string {
	const unit = 1024.0
	if b < unit {
		return fmt.Sprintf("%.0f B/s", b)
	}
	div, exp := unit, 0
	for n := b / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB/s", b/div, "KMGT"[exp])
}

func formatMemory(b int64) string {
	if b <= 0 {
		return "0 B"
	}
	const unit = 1024.0
	if b < int64(unit) {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := unit, 0
	fb := float64(b)
	for n := fb / unit; n >= unit && exp < 3; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", fb/div, "KMGT"[exp])
}

func formatCount(n int64) string {
	if n >= 1_000_000 {
		return fmt.Sprintf("%.2fM", float64(n)/1_000_000)
	}
	if n >= 1_000 {
		return fmt.Sprintf("%.1fk", float64(n)/1_000)
	}
	return fmt.Sprintf("%d", n)
}

// IsTerminal returns true if w is connected to an interactive character device terminal (TTY)
// and the TERM environment variable is not set to "dumb".
func IsTerminal(w io.Writer) bool {
	if w == nil {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}

	type unwrapper interface {
		Unwrap() io.Writer
	}
	for {
		if u, ok := w.(unwrapper); ok {
			w = u.Unwrap()
		} else {
			break
		}
	}

	type fileStat interface {
		Stat() (os.FileInfo, error)
	}
	if f, ok := w.(fileStat); ok {
		if fi, err := f.Stat(); err == nil && (fi.Mode()&os.ModeCharDevice) != 0 {
			return true
		}
	}
	return false
}
