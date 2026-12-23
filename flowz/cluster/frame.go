// Package cluster provides HTTP/2 distributed cluster transport and execution for flowz.
package cluster

import (
	"github.com/infinity6-ai/gox/flowz/internal/clusterframe"
)

// WriteFrame writes a 4-byte big-endian length prefix followed by data to w.
var WriteFrame = clusterframe.WriteFrame

// ReadFrame reads a 4-byte big-endian length prefix and returns the payload bytes.
var ReadFrame = clusterframe.ReadFrame
