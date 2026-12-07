package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/pipellel"
)

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

// BuildHub constructs a pipellel.Hub with chained lifecycle stages for each component:
//   <comp>-update -> <comp>-codegen (includes go fmt) -> <comp>-test
// and wires inter-component dependencies across these stages.
//
// Component-specific pipes are organized into nested command subgroups:
//   comp -> <component> -> (test, codegen, update, clean)
// Top-level workspace pipes (test, codegen, update, clean) are registered without a group.
func BuildHub(rootDir string, comps []Component) (*pipellel.Hub, error) {
	compSh := filepath.Join(rootDir, "comp.sh")
	if !fileExists(compSh) {
		return nil, fmt.Errorf("comp.sh not found in root directory: %s", rootDir)
	}

	hub := pipellel.NewHub()
	compRootGrp := pipellel.NewGroup("comp", "Component lifecycle tasks")

	updatePipes := make(map[string]*pipellel.Pipe)
	codegenPipes := make(map[string]*pipellel.Pipe)
	testPipes := make(map[string]*pipellel.Pipe)
	cleanPipes := make(map[string]*pipellel.Pipe)

	var allUpdate []*pipellel.Pipe
	var allCodegen []*pipellel.Pipe
	var allTest []*pipellel.Pipe
	var allClean []*pipellel.Pipe

	// 1. Create pipeline nodes for each component with nested group: comp -> <compName> -> <action>
	for _, c := range comps {
		compName := c.Name
		compDir := filepath.Join(rootDir, compName)
		cGrp := compRootGrp.SubGroup(compName, fmt.Sprintf("Tasks for %s", compName))

		// update: <comp>-update (go mod tidy)
		upPipe := hub.PipeV(compName+"-update", func(ctx context.Context, r *execllel.Runner) {
			if dirExists(compDir) {
				r.Push(r.Command("id:"+compName+"-update", "go", "mod", "tidy").WithDir(compDir)).MustWait()
			}
		}).WithGroup(cGrp).WithCmd("update").WithDesc(fmt.Sprintf("Tidy Go module for %s", compName))

		// codegen: <comp>-codegen (go generate ./... followed immediately by go fmt ./...)
		cgPipe := hub.PipeV(compName+"-codegen", func(ctx context.Context, r *execllel.Runner) {
			r.Cmd("id:"+compName+"-codegen", "bash", compSh, compName, "codegen").MustWait()
			r.Cmd("id:"+compName+"-fmt", "bash", compSh, compName, "fmt").MustWait()
		}).WithGroup(cGrp).WithCmd("codegen").WithDesc(fmt.Sprintf("Generate and format code for %s", compName))

		// test: <comp>-test (runs test_unit + test_web)
		tPipe := hub.PipeV(compName+"-test", func(ctx context.Context, r *execllel.Runner) {
			r.Cmd("id:"+compName+"-test", "bash", compSh, compName, "test").MustWait()
		}).WithGroup(cGrp).WithCmd("test").WithDesc(fmt.Sprintf("Run all tests for %s", compName))

		// clean: <comp>-clean (remove build targets)
		clPipe := hub.PipeV(compName+"-clean", func(ctx context.Context, r *execllel.Runner) {
			r.Cmd("id:"+compName+"-clean", "bash", compSh, compName, "clean").MustWait()
		}).WithGroup(cGrp).WithCmd("clean").WithDesc(fmt.Sprintf("Clean build targets for %s", compName))

		// Intra-component chain: update -> codegen -> test
		cgPipe.DependsOn(upPipe)
		tPipe.DependsOn(cgPipe)

		updatePipes[compName] = upPipe
		codegenPipes[compName] = cgPipe
		testPipes[compName] = tPipe
		cleanPipes[compName] = clPipe

		allUpdate = append(allUpdate, upPipe)
		allCodegen = append(allCodegen, cgPipe)
		allTest = append(allTest, tPipe)
		allClean = append(allClean, clPipe)
	}

	// 2. Wire inter-component dependencies:
	// If comp depends on dep:
	// - <comp>-update depends on <dep>-codegen
	// - <comp>-test depends on <dep>-test
	for _, c := range comps {
		compUp := updatePipes[c.Name]
		compTest := testPipes[c.Name]

		for _, depName := range c.Deps {
			if depCodegen, ok := codegenPipes[depName]; ok {
				compUp.DependsOn(depCodegen)
			}
			if depTest, ok := testPipes[depName]; ok {
				compTest.DependsOn(depTest)
			}
		}
	}

	// 3. Register composite meta-pipelines for whole workspace (no group -> top-level commands)
	hub.Pipes("update", allUpdate...).WithDesc("Tidy Go modules across all components")
	hub.Pipes("codegen", allCodegen...).WithDesc("Generate and format code across all components")
	hub.Pipes("test", allTest...).WithDesc("Run tests across all components respecting lifecycle DAG")
	hub.Pipes("clean", allClean...).WithDesc("Clean build targets across all components")

	return hub, nil
}
