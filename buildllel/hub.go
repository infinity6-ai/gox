package main

import (
	"context"
	"fmt"
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/pipellel"
)

// ActionConfig defines the execution and dependency characteristics of a build command.
type ActionConfig struct {
	Name        string
	Action      string
	Description string
	RespectDAG  bool
}

// DefaultActions returns the standard suite of supported gox build actions.
func DefaultActions() []ActionConfig {
	return []ActionConfig{
		{
			Name:        "test",
			Action:      "test",
			Description: "Run unit and web tests across components respecting dependency order",
			RespectDAG:  true,
		},
		{
			Name:        "test-unit",
			Action:      "test_unit",
			Description: "Run unit tests and custom test scripts across components",
			RespectDAG:  true,
		},
		{
			Name:        "test-web",
			Action:      "test_web",
			Description: "Run browser-based web tests across components",
			RespectDAG:  false,
		},
		{
			Name:        "test-remote",
			Action:      "test_remote",
			Description: "Run remote integration tests across components",
			RespectDAG:  false,
		},
		{
			Name:        "test-manual",
			Action:      "test_manual",
			Description: "Run manual tests across components",
			RespectDAG:  false,
		},
		{
			Name:        "codegen",
			Action:      "codegen",
			Description: "Generate code (go generate) across components respecting dependency order",
			RespectDAG:  true,
		},
		{
			Name:        "update",
			Action:      "update",
			Description: "Tidy modules and run code generation respecting dependency order",
			RespectDAG:  true,
		},
		{
			Name:        "fmt",
			Action:      "fmt",
			Description: "Format source code (go fmt) across all components concurrently",
			RespectDAG:  false,
		},
		{
			Name:        "clean",
			Action:      "clean",
			Description: "Remove build target artifacts across all components concurrently",
			RespectDAG:  false,
		},
	}
}

// BuildHub constructs a pipellel.Hub configured with all component pipelines and composite meta-pipes.
func BuildHub(rootDir string, comps []Component, actions ...ActionConfig) (*pipellel.Hub, error) {
	if len(actions) == 0 {
		actions = DefaultActions()
	}

	compSh := filepath.Join(rootDir, "comp.sh")
	if !fileExists(compSh) {
		return nil, fmt.Errorf("comp.sh not found in root directory: %s", rootDir)
	}

	hub := pipellel.NewHub()

	// Index components by name for quick lookup
	compMap := make(map[string]Component)
	for _, c := range comps {
		compMap[c.Name] = c
	}

	for _, act := range actions {
		actionName := act.Name
		compAction := act.Action
		pipeMap := make(map[string]*pipellel.Pipe)
		var allActionPipes []*pipellel.Pipe

		// 1. Register component pipes for this action
		for _, c := range comps {
			compName := c.Name
			pipeName := fmt.Sprintf("%s:%s", actionName, compName)

			p := hub.PipeV(pipeName, func(ctx context.Context, r *execllel.Runner) {
				r.Cmd("id:"+compName, "bash", compSh, compName, compAction).MustWait()
			}).WithDesc(fmt.Sprintf("%s for %s", act.Description, compName))

			pipeMap[compName] = p
			allActionPipes = append(allActionPipes, p)
		}

		// 2. Wire dependencies if RespectDAG is enabled
		if act.RespectDAG {
			for _, c := range comps {
				p := pipeMap[c.Name]
				for _, depName := range c.Deps {
					if depPipe, ok := pipeMap[depName]; ok {
						p.DependsOn(depPipe)
					}
				}
			}
		}

		// 3. Register composite meta-pipeline for the action (e.g. "test", "fmt", "clean")
		hub.Pipes(actionName, allActionPipes...).WithDesc(act.Description)
	}

	return hub, nil
}
