package flowztktransformv2

import (
	"context"

	"github.com/infinity6-ai/gox/flowz/flowz"
)

type PipeParams struct {
	Pipe flowz.PipeInfo
}

type PipeState[P any] struct {
	Params PipeParams
	State  P
}

type SplitState[S, P any] struct {
	Pipe  PipeState[P]
	Split flowz.SplitInfo
	State S
}

type Options[I, O, S, P any] struct {
	Name         string
	BeginPipe    func(ctx context.Context, params PipeParams) (P, error)
	BeginSplits  func(ctx context.Context, state PipeState[P], out []S) (int, error)
	EmitElements func(ctx context.Context, state SplitState[S, P], out []O) (int, error)
	EndSplit     func(ctx context.Context, state SplitState[S, P], out []O) (int, error)
	DeferSplit   func(ctx context.Context, state SplitState[S, P])
	DeferPipe    func(ctx context.Context, state PipeState[P])
}
