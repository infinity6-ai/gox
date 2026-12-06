// Package godevgowork provides operations for inspecting and managing go.work workspaces.
package godevgowork

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/infinity6-ai/gox/godev/godevgomod"
	"github.com/infinity6-ai/gox/godev/godevop"
	"golang.org/x/mod/modfile"
)

// CheckCyclicImports runs CheckCyclicImports on every module referenced in go.work.
type CheckCyclicImports struct {
	Gowork        string     `json:"gowork"`
	IncludeTests  bool       `json:"include_tests,omitempty"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

// Execute iterates through all modules referenced in go.work and checks each one for circular imports.
func (c *CheckCyclicImports) Execute(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("CheckCyclicImports instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	goworkPath := strings.TrimSpace(c.Gowork)
	if goworkPath == "" {
		goworkPath = "go.work"
	}

	absGoworkPath, err := filepath.Abs(goworkPath)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", goworkPath, err)
	}

	goworkContent, err := os.ReadFile(absGoworkPath)
	if err != nil {
		return fmt.Errorf("failed to read go.work file at %s: %w", absGoworkPath, err)
	}

	workFile, err := modfile.ParseWork(absGoworkPath, goworkContent, nil)
	if err != nil {
		return fmt.Errorf("failed to parse go.work file at %s: %w", absGoworkPath, err)
	}

	goworkDir := filepath.Dir(absGoworkPath)

	var allCycles [][]string
	var allOutputs []string

	for _, use := range workFile.Use {
		if use == nil || strings.TrimSpace(use.Path) == "" {
			continue
		}

		useDiskPath := use.Path
		if !filepath.IsAbs(useDiskPath) {
			useDiskPath = filepath.Join(goworkDir, useDiskPath)
		}
		useDiskPath = filepath.Clean(useDiskPath)

		modPath := filepath.Join(useDiskPath, "go.mod")
		logger.Info(ctx, "checking module for cyclic imports", map[string]any{"file": modPath})

		subCheck := &godevgomod.CheckCyclicImports{
			Gomod:        modPath,
			IncludeTests: c.IncludeTests,
		}

		_, _ = godevop.Execute(ctx, subCheck)
		if len(subCheck.Cycles) > 0 {
			allCycles = append(allCycles, subCheck.Cycles...)
			allOutputs = append(allOutputs, subCheck.OutputContent)
		}
	}

	if allCycles == nil {
		allCycles = [][]string{}
	}

	c.Cycles = allCycles
	c.OutputContent = strings.Join(allOutputs, "\n")

	if len(allCycles) > 0 {
		return fmt.Errorf("found %d cyclic dependency path(s) across go.work modules:\n%s", len(allCycles), c.OutputContent)
	}

	return nil
}
