// Package godevgomod provides operations for analyzing and updating go.mod files.
package godevgomod

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// CheckCyclicImports analyzes Go source code imports to ensure a module's directories and subdirectories
// have no circular dependencies, enabling clean extraction into independent repositories.
type CheckCyclicImports struct {
	Gomod         string     `json:"gomod"`
	IncludeTests  bool       `json:"include_tests,omitempty"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

type importEdge struct {
	fromPkg string
	toPkg   string
	file    string
}

// Execute checks the target module for any directory-level or package-level circular dependency paths.
func (c *CheckCyclicImports) Execute(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("CheckCyclicImports instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	gomodPath := strings.TrimSpace(c.Gomod)
	if gomodPath == "" {
		gomodPath = "go.mod"
	}

	absGomodPath, err := filepath.Abs(gomodPath)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", gomodPath, err)
	}

	info, err := os.Stat(absGomodPath)
	if err != nil {
		return fmt.Errorf("failed to stat %s: %w", absGomodPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("path %s is a directory, expected a go.mod file", absGomodPath)
	}

	content, err := os.ReadFile(absGomodPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", absGomodPath, err)
	}

	targetParsed, err := modfile.Parse(absGomodPath, content, nil)
	if err != nil {
		return fmt.Errorf("failed to parse %s: %w", absGomodPath, err)
	}
	if targetParsed.Module == nil || targetParsed.Module.Mod.Path == "" {
		return fmt.Errorf("go.mod at %s has no module statement", absGomodPath)
	}

	moduleRoot := filepath.Dir(absGomodPath)
	modulePath := targetParsed.Module.Mod.Path

	logger.Info(ctx, "checking cyclic imports for module", map[string]any{"module": modulePath, "file": absGomodPath})

	allPkgsSet := make(map[string]bool)
	var rawEdges []importEdge

	fset := token.NewFileSet()

	err = filepath.WalkDir(moduleRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" || name == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}

		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		if !c.IncludeTests && strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		relDir, err := filepath.Rel(moduleRoot, filepath.Dir(path))
		if err != nil {
			return fmt.Errorf("failed to get relative path for %s: %w", path, err)
		}
		relDir = filepath.ToSlash(relDir)
		if relDir == "" || relDir == "." {
			relDir = "."
		}

		allPkgsSet[relDir] = true

		node, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("failed to parse imports in %s: %w", path, err)
		}

		for _, imp := range node.Imports {
			if imp == nil || imp.Path == nil {
				continue
			}
			impPkg := strings.Trim(imp.Path.Value, `"`)

			if impPkg == modulePath || strings.HasPrefix(impPkg, modulePath+"/") {
				targetPkg := strings.TrimPrefix(impPkg, modulePath)
				targetPkg = strings.TrimPrefix(targetPkg, "/")
				if targetPkg == "" {
					targetPkg = "."
				}

				if targetPkg != relDir {
					rawEdges = append(rawEdges, importEdge{
						fromPkg: relDir,
						toPkg:   targetPkg,
						file:    path,
					})
				}
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to scan Go files in %s: %w", moduleRoot, err)
	}

	candidateDirsSet := make(map[string]bool)
	for pkg := range allPkgsSet {
		if pkg == "." {
			continue
		}
		parts := strings.Split(pkg, "/")
		for i := 1; i <= len(parts); i++ {
			candidateDirsSet[strings.Join(parts[:i], "/")] = true
		}
	}

	var candidateDirs []string
	for dir := range candidateDirsSet {
		candidateDirs = append(candidateDirs, dir)
	}
	slices.Sort(candidateDirs)

	type cyclePathInfo struct {
		displayCycle []string
		steps        []string
	}
	var foundCycles []cyclePathInfo
	visitedCycleKeys := make(map[string]bool)

	type graphEdge struct {
		target    string
		rawTarget string
		file      string
	}

	canonicalize := func(cycle []string) []string {
		if len(cycle) <= 1 {
			return cycle
		}
		nodes := cycle[:len(cycle)-1]
		if len(nodes) == 0 {
			return cycle
		}

		minIdx := 0
		for i := 1; i < len(nodes); i++ {
			if nodes[i] < nodes[minIdx] {
				minIdx = i
			}
		}

		canonical := make([]string, len(nodes))
		for i := 0; i < len(nodes); i++ {
			canonical[i] = nodes[(minIdx+i)%len(nodes)]
		}
		canonical = append(canonical, canonical[0])
		return canonical
	}

	for _, candidate := range candidateDirs {
		// In Go, internal packages cannot be imported outside the module and are never split into separate repositories
		if candidate == "internal" || strings.HasPrefix(candidate, "internal/") || strings.Contains(candidate, "/internal") {
			continue
		}

		inCandidate := func(p string) bool {
			return p == candidate || strings.HasPrefix(p, candidate+"/")
		}

		adj := make(map[string][]graphEdge)
		for _, edge := range rawEdges {
			n1 := edge.fromPkg
			if inCandidate(edge.fromPkg) {
				n1 = candidate
			}
			n2 := edge.toPkg
			if inCandidate(edge.toPkg) {
				n2 = candidate
			}
			if n1 != n2 {
				adj[n1] = append(adj[n1], graphEdge{
					target:    n2,
					rawTarget: edge.toPkg,
					file:      edge.file,
				})
			}
		}

		type dfsStep struct {
			node      string
			rawTarget string
			file      string
		}

		var dfsStack []dfsStep
		inStack := make(map[string]bool)
		visited := make(map[string]bool)

		var findCycleFromCandidate func(curr string) bool
		findCycleFromCandidate = func(curr string) bool {
			inStack[curr] = true

			for _, edge := range adj[curr] {
				dfsStack = append(dfsStack, dfsStep{
					node:      edge.target,
					rawTarget: edge.rawTarget,
					file:      edge.file,
				})

				if edge.target == candidate {
					var displayCycle []string
					var steps []string

					displayCycle = append(displayCycle, candidate)
					for i, step := range dfsStack {
						if i == len(dfsStack)-1 && step.rawTarget != candidate {
							displayCycle = append(displayCycle, fmt.Sprintf("%s (inside %s)", step.rawTarget, candidate))
						} else {
							displayCycle = append(displayCycle, step.node)
						}

						fromName := candidate
						if i > 0 {
							fromName = dfsStack[i-1].node
						}
						targetDesc := step.node
						if i == len(dfsStack)-1 && step.rawTarget != candidate {
							targetDesc = step.rawTarget
						}
						steps = append(steps, fmt.Sprintf("  %s imports %s in %s", fromName, targetDesc, step.file))
					}

					key := strings.Join(displayCycle, " -> ")
					lastStep := dfsStack[len(dfsStack)-1]
					if lastStep.rawTarget == candidate {
						canon := canonicalize(displayCycle)
						key = strings.Join(canon, " -> ")
					}

					if !visitedCycleKeys[key] {
						visitedCycleKeys[key] = true
						foundCycles = append(foundCycles, cyclePathInfo{
							displayCycle: displayCycle,
							steps:        steps,
						})
					}

					dfsStack = dfsStack[:len(dfsStack)-1]
					return true
				}

				if !inStack[edge.target] && !visited[edge.target] {
					if findCycleFromCandidate(edge.target) {
						dfsStack = dfsStack[:len(dfsStack)-1]
						return true
					}
				}

				dfsStack = dfsStack[:len(dfsStack)-1]
			}

			inStack[curr] = false
			visited[curr] = true
			return false
		}

		findCycleFromCandidate(candidate)
	}

	slices.SortFunc(foundCycles, func(a, b cyclePathInfo) int {
		return strings.Compare(strings.Join(a.displayCycle, " -> "), strings.Join(b.displayCycle, " -> "))
	})

	var resultCycles [][]string
	var lines []string
	for _, item := range foundCycles {
		resultCycles = append(resultCycles, item.displayCycle)
		lines = append(lines, strings.Join(item.displayCycle, " -> "))
		lines = append(lines, item.steps...)
	}

	if resultCycles == nil {
		resultCycles = [][]string{}
	}

	c.Cycles = resultCycles
	c.OutputContent = strings.Join(lines, "\n")

	if len(resultCycles) > 0 {
		return fmt.Errorf("found %d cyclic dependency path(s):\n%s", len(resultCycles), c.OutputContent)
	}

	return nil
}
