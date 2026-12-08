package tasks

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/gox/_build/internal/comps"
)

// Dispatch executes a command and arguments inside each component module directory
// in topological DAG order, respecting prerequisite module dependencies before downstream modules start.
func Dispatch(ctx context.Context, r *execllel.Runner, repoDir string, cmdAndArgs ...string) {
	if len(cmdAndArgs) == 0 {
		panic(fmt.Errorf("command is required: ./build.sh dispatch -- <cmd> [args...]"))
	}

	doneChans := make(map[string]chan struct{}, len(comps.All()))
	for _, c := range comps.All() {
		doneChans[c.Name] = make(chan struct{})
	}

	var wg sync.WaitGroup
	var (
		errMu    sync.Mutex
		firstErr error
	)

	for _, c := range comps.All() {
		wg.Add(1)
		go func(comp comps.Comp) {
			defer wg.Done()
			defer close(doneChans[comp.Name])

			// 1. Wait for all prerequisite dependencies to finish successfully
			for _, dep := range comp.Deps {
				select {
				case <-ctx.Done():
					return
				case <-doneChans[dep]:
					errMu.Lock()
					failed := firstErr != nil
					errMu.Unlock()
					if failed {
						return
					}
				}
			}

			errMu.Lock()
			aborted := firstErr != nil || ctx.Err() != nil
			errMu.Unlock()
			if aborted {
				return
			}

			// 2. Execute command inside this component directory
			compDir := filepath.Join(repoDir, comp.Name)
			cmdArgs := append([]string{"id:" + comp.Name}, cmdAndArgs...)
			job := r.Push(r.Command(cmdArgs[0], cmdArgs[1:]...).WithDir(compDir))
			if err := job.Wait(); err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = fmt.Errorf("dispatch failed in %s: %w", comp.Name, err)
				}
				errMu.Unlock()
			}
		}(c)
	}

	wg.Wait()
	if firstErr != nil {
		panic(firstErr)
	}
}
