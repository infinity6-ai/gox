package fszprovidergs

import (
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/infinity6-ai/gox/fsz/fszprovider/fszprovidergs/internal/gs"
)

type Options = gs.Options

func New(opts Options) fsz.FsProvider {
	return gs.New(opts)
}

func Register(opts Options) {
	fsz.Register("gs", New(opts))
}

func init() {
	Register(Options{})
}
