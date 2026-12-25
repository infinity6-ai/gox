package flowztktransformv2

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

// PipeParams provides pipe-level context and active metadata to reduction hooks.
type PipeParams struct {
	InputPipe  flowz.PipeInfo
	OutputPipe flowz.PipeInfo
}

// PipeState encapsulates pipe-level context and shared stage runtime state P.
type PipeState[P any] struct {
	Params PipeParams
	State  P
}

// SplitState provides split-scoped, pipe-scoped context, and an upstream element fetcher.
type SplitState[I, S, P any] struct {
	Pipe        PipeState[P]
	InputSplit  flowz.SplitInfo
	OutputSplit flowz.SplitInfo
	Fetch       flowz.Fetch[I]
	State       S
}

// PipeConfig specifies stage-wide configuration overrides and state P returned by BeginPipe.
type PipeConfig[P any] struct {
	SplitTotal      *int
	SplitsOrdered   *bool
	ElementsOrdered *bool
	State           P
}

// SplitConfig specifies split-scoped configuration overrides and state S returned by BeginSplits.
type SplitConfig[S any] struct {
	ElementTotal *int
	State        S
}

// Options configures the lazy pull-based transform v2 stage.
type Options[I, O, S, P any] struct {
	// Name specifies an optional human-readable stage identifier.
	Name string

	// BeginPipe initializes stage-wide state P when the first split is requested.
	BeginPipe func(ctx context.Context, params PipeParams) (PipeConfig[P], error)

	// BeginSplits initializes per-split states S for an incoming batch of splits.
	// If nil, out is populated with zero values of S.
	BeginSplits func(ctx context.Context, state PipeState[P], in []flowz.SplitInfo, out []SplitConfig[S]) (int, error)

	// EmitElements transforms upstream elements into out.
	// It pulls from state.Fetch and writes transformed items directly into out, returning elements produced.
	EmitElements func(ctx context.Context, state SplitState[I, S, P], out []O) (int, error)

	// EndSplit is an optional hook called when state.Fetch returns io.EOF to flush trailing elements.
	EndSplit func(ctx context.Context, state SplitState[I, S, P], out []O) (int, error)

	// DeferSplit is an optional cleanup hook executed unconditionally when split processing finishes.
	DeferSplit func(ctx context.Context, state SplitState[I, S, P])

	// DeferPipe is an optional cleanup hook executed unconditionally when the pipe reaches EOF or is closed.
	DeferPipe func(ctx context.Context, state PipeState[P])
}
