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

// CheckCyclicImports analyzes Go source code imports to ensure a module (and its submodules) has no cyclic dependencies.
type CheckCyclicImports struct {
	Gomod         string     `json:"gomod"`
	WorkspaceRoot string     `json:"workspace_root,omitempty"`
	IncludeTests  bool       `json:"include_tests,omitempty"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

type moduleRecord struct {
	name string
	dir  string
}

type rawImportEdge struct {
	fromMod string
	toMod   string
	file    string
}

// Execute checks the target go.mod and its directory hierarchy for circular dependency paths.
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

	targetModName := targetParsed.Module.Mod.Path
	targetModDir := filepath.Dir(absGomodPath)

	logger.Info(ctx, "checking cyclic imports for module", map[string]any{"module": targetModName, "file": absGomodPath})

	// Find the workspace / repo root by searching upward for go.work or .git
	workspaceRoot := strings.TrimSpace(c.WorkspaceRoot)
	if workspaceRoot == "" {
		curr := targetModDir
		for {
			if _, err := os.Stat(filepath.Join(curr, "go.work")); err == nil {
				workspaceRoot = curr
				break
			}
			if _, err := os.Stat(filepath.Join(curr, ".git")); err == nil {
				workspaceRoot = curr
				break
			}
			parent := filepath.Dir(curr)
			if parent == curr {
				break
			}
			curr = parent
		}
		if workspaceRoot == "" {
			workspaceRoot = filepath.Dir(targetModDir)
		}
	}

	var allModules []moduleRecord
	err = filepath.WalkDir(workspaceRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Name() == "go.mod" {
			logger.Info(ctx, "scanned file", map[string]any{"file": path})
			modBytes, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("failed to read %s: %w", path, err)
			}
			parsed, err := modfile.Parse(path, modBytes, nil)
			if err != nil {
				return fmt.Errorf("failed to parse %s: %w", path, err)
			}
			if parsed.Module != nil && parsed.Module.Mod.Path != "" {
				allModules = append(allModules, moduleRecord{
					name: parsed.Module.Mod.Path,
					dir:  filepath.Dir(path),
				})
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to scan modules in %s: %w", workspaceRoot, err)
	}

	var sortedModulesDesc []moduleRecord
	sortedModulesDesc = append(sortedModulesDesc, allModules...)
	slices.SortFunc(sortedModulesDesc, func(a, b moduleRecord) int {
		return len(b.name) - len(a.name)
	})

	findOwningModule := func(pkg string) *moduleRecord {
		for i := range sortedModulesDesc {
			m := &sortedModulesDesc[i]
			if pkg == m.name || strings.HasPrefix(pkg, m.name+"/") {
				return m
			}
		}
		return nil
	}

	isSubdirOf := func(subDir, parentDir string) bool {
		if subDir == parentDir {
			return false
		}
		rel, err := filepath.Rel(parentDir, subDir)
		if err != nil {
			return false
		}
		return !strings.HasPrefix(rel, "..") && rel != "."
	}

	containedMods := make(map[string]bool)
	for _, m := range allModules {
		if m.name == targetModName || isSubdirOf(m.dir, targetModDir) {
			containedMods[m.name] = true
		}
	}

	fset := token.NewFileSet()
	var allRawEdges []rawImportEdge

	for _, m := range allModules {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context canceled: %w", err)
		}

		err = filepath.WalkDir(m.dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				name := d.Name()
				if name == ".git" || name == "vendor" || name == "node_modules" || name == "testdata" {
					return filepath.SkipDir
				}
				if path != m.dir {
					if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
						return filepath.SkipDir
					}
				}
				return nil
			}

			if !strings.HasSuffix(d.Name(), ".go") {
				return nil
			}
			if !c.IncludeTests && strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}

			node, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
			if err != nil {
				return fmt.Errorf("failed to parse imports in %s: %w", path, err)
			}

			for _, imp := range node.Imports {
				if imp == nil || imp.Path == nil {
					continue
				}
				pkg := strings.Trim(imp.Path.Value, `"`)
				target := findOwningModule(pkg)
				if target != nil && target.name != m.name {
					allRawEdges = append(allRawEdges, rawImportEdge{
						fromMod: m.name,
						toMod:   target.name,
						file:    path,
					})
				}
			}

			return nil
		})
		if err != nil {
			return fmt.Errorf("failed to analyze Go files in %s: %w", m.dir, err)
		}
	}

	type collapsedEdge struct {
		target    string
		rawTarget string
		file      string
	}
	adj := make(map[string][]collapsedEdge)

	for _, edge := range allRawEdges {
		fromNode := edge.fromMod
		if containedMods[edge.fromMod] {
			fromNode = targetModName
		}

		toNode := edge.toMod
		if containedMods[edge.toMod] {
			toNode = targetModName
		}

		if fromNode == toNode {
			continue
		}

		adj[fromNode] = append(adj[fromNode], collapsedEdge{
			target:    toNode,
			rawTarget: edge.toMod,
			file:      edge.file,
		})
	}

	type dfsStep struct {
		node      string
		rawTarget string
		file      string
	}

	var dfsStack []dfsStep
	inStack := make(map[string]bool)
	visited := make(map[string]bool)

	type cyclePathInfo struct {
		displayCycle []string
		steps        []string
	}
	var foundCycles []cyclePathInfo
	visitedCycleKeys := make(map[string]bool)

	var findCycle func(curr string) bool
	findCycle = func(curr string) bool {
		inStack[curr] = true

		for _, edge := range adj[curr] {
			dfsStack = append(dfsStack, dfsStep{
				node:      edge.target,
				rawTarget: edge.rawTarget,
				file:      edge.file,
			})

			if edge.target == targetModName {
				var displayCycle []string
				var steps []string

				displayCycle = append(displayCycle, targetModName)
				for i, step := range dfsStack {
					if i == len(dfsStack)-1 && step.rawTarget != targetModName {
						displayCycle = append(displayCycle, fmt.Sprintf("%s (inside %s)", step.rawTarget, targetModName))
					} else {
						displayCycle = append(displayCycle, step.node)
					}

					fromName := targetModName
					if i > 0 {
						fromName = dfsStack[i-1].node
					}
					targetDesc := step.node
					if i == len(dfsStack)-1 && step.rawTarget != targetModName {
						targetDesc = step.rawTarget
					}
					steps = append(steps, fmt.Sprintf("  %s imports %s in %s", fromName, targetDesc, step.file))
				}

				key := strings.Join(displayCycle, " -> ")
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
				if findCycle(edge.target) {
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

	findCycle(targetModName)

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
