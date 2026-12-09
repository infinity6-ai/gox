// Package shgodev exposes the godev CLI suite as an execllel virtual proc.
package shgodev

import (
	"context"

	"github.com/infinity6-ai/execllel/procs"
	"github.com/infinity6-ai/execllel/shs/shcobra"
	"github.com/infinity6-ai/gox/godev/cmdgodev"
)

var (
	// Godev is an execllel virtual proc that executes the godev Cobra CLI suite.
	Godev *procs.Proc = shcobra.Register("shs/godev/godev.llel", cmdgodev.Prepare(context.Background()))
)

// Register ensures that the Godev virtual proc is initialized and registered in execllel.
func Register() {
	_ = Godev
}
