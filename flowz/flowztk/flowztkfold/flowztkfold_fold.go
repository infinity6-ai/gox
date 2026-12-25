package flowztkfold

import (
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/task"
)

// Fold creates an active aggregation stage that folds an upstream Pipe into R,
// emits reshaped output splits, and returns the runnable task.Task and output Pipe.
func Fold[I, S, R, O any](in flowz.Pipe[I], opts Options[I, S, R, O]) (task.Task, flowz.Pipe[O]) {
	_ = in
	_ = opts
	return nil, nil
}
