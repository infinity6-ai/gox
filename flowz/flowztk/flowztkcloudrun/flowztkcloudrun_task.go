// Package flowztkcloudrun provides Google Cloud Run integration aliases for flowz cluster tasks.
package flowztkcloudrun

import (
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcluster"
)

// Options aliases flowztkcluster.TaskOptions.
type Options = flowztkcluster.TaskOptions

// NewTask creates a new ClusterTask targeting a Cloud Run worker service.
func NewTask[In, Out any](taskName string, in flowz.Pipe[In], opts Options) *flowztkcluster.ClusterTask[In, Out] {
	return flowztkcluster.NewTask[In, Out](taskName, in, opts)
}
