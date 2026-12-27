package genflowz

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

type PipeParams struct {
	Pipe flowz.PipeInfo
}

type PipeState[P any] struct {
	Params PipeParams
	State  P
}

type PipeConfig[P any] struct {
	SplitTotal      optionalz.Optional[int]
	SplitsOrdered   bool
	ElementsOrdered bool
	State           P
}

type SplitState[S, P any] struct {
	Pipe  PipeState[P]
	Split flowz.SplitInfo
	State S
}

type SplitConfig[S any] struct {
	ElementTotal optionalz.Optional[int]
	State        S
}

type Options[O, S, P any] struct {
	Name         string
	BeginPipe    func(ctx context.Context) (PipeConfig[P], error)
	BeginSplits  func(ctx context.Context, state PipeState[P], out []SplitConfig[S]) (int, error)
	EmitElements func(ctx context.Context, state SplitState[S, P], out []O) (int, error)
	EndSplit     func(ctx context.Context, state SplitState[S, P], out []O) (int, error)
	CloseSplit   func(ctx context.Context, state SplitState[S, P])
	ClosePipe    func(ctx context.Context, state PipeState[P])
}
