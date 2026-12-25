package flowztkflatmap

import (
	"context"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/flowz/element"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/metric"
)

// Split creates a Split that lazily transforms each element of In into zero or more elements of Out.
func Split[In, Out any](sp flowz.Split[In], fn func(In) []Out) flowz.Split[Out] {
	s := &FlatMapSplit[In, Out]{
		sp: sp,
		fn: fn,
	}
	s.MemoryFetcher.FetchFn = s.fetch
	return s
}

// FlatMap creates a Pipe that lazily transforms each element of In into zero or more elements of Out.
func FlatMap[In, Out any](in flowz.Pipe[In], fn func(In) []Out) flowz.Pipe[Out] {
	return &FlatMapPipe[In, Out]{
		in: in,
		fn: fn,
	}
}

// FlatMapPipe lazily transforms elements across splits into zero or more output elements.
type FlatMapPipe[In, Out any] struct {
	in      flowz.Pipe[In]
	fn      func(In) []Out
	metrics metric.AtomicMetrics
}

func (m *FlatMapPipe[In, Out]) ReadSplits(ctx context.Context, dst []flowz.Split[Out]) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}

	inSplits := make([]flowz.Split[In], len(dst))
	n, err := m.in.ReadSplits(ctx, inSplits)
	if err != nil && err != io.EOF {
		return 0, fmt.Errorf("flatmap pipe read splits: %w", err)
	}

	for i := 0; i < n; i++ {
		dst[i] = Split(inSplits[i], m.fn)
		m.metrics.ElementsOut.Add(1)
	}

	return n, err
}

func (m *FlatMapPipe[In, Out]) GetName() string {
	return fmt.Sprintf("flatmapped(%s)", m.in.GetName())
}

func (m *FlatMapPipe[In, Out]) GetSplitTotal() optionalz.Optional[int] {
	return m.in.GetSplitTotal()
}

func (m *FlatMapPipe[In, Out]) IsSplitsOrdered() bool {
	return m.in.IsSplitsOrdered()
}

func (m *FlatMapPipe[In, Out]) IsElementsOrdered() bool {
	return m.in.IsElementsOrdered()
}

func (m *FlatMapPipe[In, Out]) GetMetrics() metric.TelemetrySnapshot {
	return m.metrics.Snapshot()
}

func (m *FlatMapPipe[In, Out]) IsReadyNewSplits() int {
	return m.in.IsReadyNewSplits()
}

func (m *FlatMapPipe[In, Out]) IsReadyToRead() int {
	return m.in.IsReadyToRead()
}

func (m *FlatMapPipe[In, Out]) IsFull() bool {
	return m.in.IsFull()
}

// FlatMapSplit lazily maps elements from sp into zero or more output elements.
type FlatMapSplit[In, Out any] struct {
	flowz.MemoryFetcher[Out]
	sp    flowz.Split[In]
	fn    func(In) []Out
	inBuf []In
	buf   []Out
}

func (s *FlatMapSplit[In, Out]) fetch(ctx context.Context, out []Out, max int) (int, error) {
	if out != nil && max > len(out) {
		panic("flowz: max cannot be greater than len(out)")
	}
	if max <= 0 {
		return 0, nil
	}

	written := 0

	for written < max {
		// 1. Drain pending buffer if any
		if len(s.buf) > 0 {
			count := min(len(s.buf), max-written)
			if out != nil {
				copy(out[written:written+count], s.buf[:count])
			}
			written += count
			s.buf = s.buf[count:]
			if len(s.buf) == 0 {
				s.buf = nil
			}
			if written == max {
				return written, nil
			}
		}

		// 2. Read next batch of In items from upstream split
		if len(s.inBuf) == 0 {
			s.inBuf = make([]In, 64)
		}
		readN, inErr := s.sp.Read(ctx, s.inBuf, len(s.inBuf))
		if readN > 0 {
			for i := 0; i < readN; i++ {
				outs := s.fn(s.inBuf[i])
				if len(outs) == 0 {
					continue
				}
				space := max - written
				if space > 0 {
					count := min(len(outs), space)
					if out != nil {
						copy(out[written:written+count], outs[:count])
					}
					written += count
					if count < len(outs) {
						s.buf = append(s.buf, outs[count:]...)
					}
				} else {
					s.buf = append(s.buf, outs...)
				}
			}
		}

		if inErr == io.EOF {
			if len(s.buf) == 0 {
				return written, io.EOF
			}
			return written, nil
		} else if inErr != nil {
			return written, fmt.Errorf("flatmap split fetch upstream: %w", inErr)
		}
		if readN == 0 {
			break
		}
	}

	return written, nil
}

func (s *FlatMapSplit[In, Out]) ElementTotal() optionalz.Optional[int] {
	return optionalz.Empty[int]()
}

func (s *FlatMapSplit[In, Out]) IsOrdered() bool {
	return s.sp.IsOrdered()
}

func (s *FlatMapSplit[In, Out]) Close() error {
	s.buf = nil
	s.inBuf = nil
	if err := s.sp.Close(); err != nil {
		return fmt.Errorf("flatmap split close: %w", err)
	}
	return nil
}

func (s *FlatMapSplit[In, Out]) ByteSize() int {
	var zero Out
	sz := element.SizeOf(zero)
	if sz <= 0 {
		sz = 8
	}
	bufBytes := s.MemoryFetcher.ByteSize() + len(s.buf)*sz
	if sizer, ok := s.sp.(element.Sizer); ok {
		return bufBytes + sizer.ByteSize()
	}
	return bufBytes + 100*sz
}
