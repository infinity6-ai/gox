package control

import (
	"sync"
	"time"

	"github.com/infinity6-ai/gox/flowz/metric"
)

// Options configures the autonomic adaptive controller parameters.
type Options struct {
	InitialConcurrency int           // Starting worker concurrency (default: 4)
	MinConcurrency     int           // Minimum concurrency floor (default: 1)
	MaxConcurrency     int           // Maximum concurrency ceiling (default: 64)
	InitialBufferBytes int64         // Starting buffer limit in bytes (default: 1 MB)
	MinBufferBytes     int64         // Minimum buffer limit floor (default: 64 KB)
	MaxBufferBytes     int64         // Maximum buffer limit ceiling (default: 50 MB)
	LatencyBaseline    time.Duration // Target latency baseline (e.g. 50ms)
	ErrorThreshold     float64       // Error ratio triggering decrease (default: 0.05)
	CooldownTicks      int           // Ticks to pause increases after decrease (default: 3)
}

// Recommendation captures the output of one evaluation cycle of the controller.
type Recommendation struct {
	Concurrency      int
	BufferLimitBytes int64
	Decreased        bool
	Increased        bool
	BufferExpanded   bool
	BufferShrunk     bool
}

// AdaptiveController evaluates stage telemetry and applies AIMD feedback adjustments.
type AdaptiveController struct {
	mu sync.Mutex

	opts               Options
	currentConcurrency int
	currentBufferBytes int64

	prevSnapshot metric.TelemetrySnapshot
	prevDeltaOut int64
	hasPrev      bool
	cooldownRem  int
}

// New creates a new AdaptiveController initialized with normalized options.
func New(opts Options) *AdaptiveController {
	norm := normalizeOptions(opts)
	return &AdaptiveController{
		opts:               norm,
		currentConcurrency: norm.InitialConcurrency,
		currentBufferBytes: norm.InitialBufferBytes,
	}
}

// Evaluate analyzes the point-in-time snapshot and returns adjusted concurrency and buffer limits.
func (c *AdaptiveController) Evaluate(snap metric.TelemetrySnapshot) Recommendation {
	c.mu.Lock()
	defer c.mu.Unlock()

	var deltaIn, deltaOut, deltaErrors, deltaLatencyNs int64
	if c.hasPrev {
		deltaIn = snap.ElementsIn - c.prevSnapshot.ElementsIn
		deltaOut = snap.ElementsOut - c.prevSnapshot.ElementsOut
		deltaErrors = snap.Errors - c.prevSnapshot.Errors
		deltaLatencyNs = snap.TotalLatencyNs - c.prevSnapshot.TotalLatencyNs
	} else {
		deltaIn = snap.ElementsIn
		deltaOut = snap.ElementsOut
		deltaErrors = snap.Errors
		deltaLatencyNs = snap.TotalLatencyNs
	}

	var avgLatencyNs int64
	if deltaOut > 0 {
		avgLatencyNs = deltaLatencyNs / deltaOut
	}

	var errorRatio float64
	if deltaIn > 0 {
		errorRatio = float64(deltaErrors) / float64(deltaIn)
	}

	var fillRatio float64
	limit := snap.BufferLimitBytes
	if limit <= 0 {
		limit = c.currentBufferBytes
	}
	if limit > 0 {
		fillRatio = float64(snap.BufferUsedBytes) / float64(limit)
	}

	rec := Recommendation{
		Concurrency:      c.currentConcurrency,
		BufferLimitBytes: c.currentBufferBytes,
	}

	// 1. Multiplicative Decrease: error ratio exceeds threshold or latency > 2x baseline
	latencySpiked := c.opts.LatencyBaseline > 0 && avgLatencyNs > 2*c.opts.LatencyBaseline.Nanoseconds()
	errorSpiked := errorRatio > c.opts.ErrorThreshold

	if errorSpiked || latencySpiked {
		newConcurrency := c.currentConcurrency / 2
		if newConcurrency < c.opts.MinConcurrency {
			newConcurrency = c.opts.MinConcurrency
		}
		if newConcurrency < c.currentConcurrency {
			c.currentConcurrency = newConcurrency
			rec.Concurrency = c.currentConcurrency
			rec.Decreased = true
		}
		c.cooldownRem = c.opts.CooldownTicks
	} else if c.cooldownRem > 0 {
		c.cooldownRem--
	} else {
		// 2. Additive Increase: healthy error ratio, latency <= baseline, saturated workers, throughput rises > 2%
		latencyHealthy := c.opts.LatencyBaseline <= 0 || avgLatencyNs <= c.opts.LatencyBaseline.Nanoseconds()
		workersSaturated := snap.InFlight >= int64(c.currentConcurrency)
		throughputRising := !c.hasPrev || deltaOut > (c.prevDeltaOut*102)/100

		if latencyHealthy && workersSaturated && throughputRising {
			if c.currentConcurrency < c.opts.MaxConcurrency {
				c.currentConcurrency++
				rec.Concurrency = c.currentConcurrency
				rec.Increased = true
			}
		}
	}

	// 3. Dynamic Buffer Budgeting
	if fillRatio > 0.85 {
		// Expand buffer limit by +25% up to MaxBufferBytes
		expanded := int64(float64(c.currentBufferBytes) * 1.25)
		if expanded > c.opts.MaxBufferBytes {
			expanded = c.opts.MaxBufferBytes
		}
		if expanded > c.currentBufferBytes {
			c.currentBufferBytes = expanded
			rec.BufferLimitBytes = c.currentBufferBytes
			rec.BufferExpanded = true
		}
	} else if fillRatio < 0.25 {
		// Shrink buffer limit by -12.5% down to MinBufferBytes
		shrunk := int64(float64(c.currentBufferBytes) * 0.875)
		if shrunk < c.opts.MinBufferBytes {
			shrunk = c.opts.MinBufferBytes
		}
		if shrunk < c.currentBufferBytes {
			c.currentBufferBytes = shrunk
			rec.BufferLimitBytes = c.currentBufferBytes
			rec.BufferShrunk = true
		}
	}

	c.prevSnapshot = snap
	c.prevDeltaOut = deltaOut
	c.hasPrev = true

	return rec
}

// Concurrency returns the active worker concurrency limit.
func (c *AdaptiveController) Concurrency() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentConcurrency
}

// BufferLimit returns the active buffer byte budget.
func (c *AdaptiveController) BufferLimit() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentBufferBytes
}

func normalizeOptions(opts Options) Options {
	norm := opts
	if norm.InitialConcurrency <= 0 {
		norm.InitialConcurrency = 4
	}
	if norm.MinConcurrency <= 0 {
		norm.MinConcurrency = 1
	}
	if norm.MaxConcurrency <= 0 {
		norm.MaxConcurrency = 64
	}
	if norm.InitialConcurrency < norm.MinConcurrency {
		norm.InitialConcurrency = norm.MinConcurrency
	}
	if norm.InitialConcurrency > norm.MaxConcurrency {
		norm.InitialConcurrency = norm.MaxConcurrency
	}

	if norm.InitialBufferBytes <= 0 {
		norm.InitialBufferBytes = 1024 * 1024 // 1 MB
	}
	if norm.MinBufferBytes <= 0 {
		norm.MinBufferBytes = 64 * 1024 // 64 KB
	}
	if norm.MaxBufferBytes <= 0 {
		norm.MaxBufferBytes = 50 * 1024 * 1024 // 50 MB
	}
	if norm.InitialBufferBytes < norm.MinBufferBytes {
		norm.InitialBufferBytes = norm.MinBufferBytes
	}
	if norm.InitialBufferBytes > norm.MaxBufferBytes {
		norm.InitialBufferBytes = norm.MaxBufferBytes
	}

	if norm.ErrorThreshold <= 0 {
		norm.ErrorThreshold = 0.05 // 5%
	}
	if norm.CooldownTicks <= 0 {
		norm.CooldownTicks = 3
	}

	return norm
}
