package flowztkreconfig

import (
	"context"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/flowz"
)

type PipeConfig struct {
	SplitTotal      optionalz.Optional[int]
	SplitsOrdered   optionalz.Optional[bool]
	ElementsOrdered optionalz.Optional[bool]
}

type SplitConfig struct {
	ElementTotal optionalz.Optional[int]
}

type Options struct {
	Pipe        PipeConfig
	SplitConfig SplitConfig
	BeforePipe  func(ctx context.Context, pipe flowz.PipeInfo) (PipeConfig, error)
	BeforeSplit func(ctx context.Context, pipe flowz.PipeInfo, split flowz.SplitInfo) (SplitConfig, error)
}

func Reconfig[T any](in flowz.Pipe[T], opts Options) flowz.Pipe[T] {
	panic("implement")
}
