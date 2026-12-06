// Package godevgofiles provides operations for analyzing Go files and source code trees.
package godevgofiles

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

// CheckCyclicImports detects circular dependency paths across modules and directory hierarchies,
// ensuring directories and subdirectories can be cleanly split into independent repositories.
type CheckCyclicImports struct {
	Dir           string     `json:"dir"`
	IncludeTests  bool       `json:"include_tests,omitempty"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

type moduleInfo struct {
	name string
	dir  string
}

type rawEdge struct {
	fromMod string
	toMod   string
	file    string
}

// Execute scans Dir for Go modules and source code, detecting any circular dependency chains.
func (c *CheckCyclicImports) Execute(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("CheckCyclicImports instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	dir := strings.TrimSpace(c.Dir)
	if dir == "" {
		dir = "."
	}

	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", dir, err)
	}

	info, err := os.Stat(absDir)
	if err != nil {
		return fmt.Errorf("failed to stat directory %s: %w", absDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("path %s is not a directory", absDir)
	}

	logger.Info(ctx, "checking cyclic imports", map[string]any{"dir": absDir})

	var modules []moduleInfo
	moduleDirMap := make(map[string]string)

	err = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, err error) error {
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

			content, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("failed to read %s: %w", path, err)
			}

			parsed, err := modfile.Parse(path, content, nil)
			if err != nil {
				return fmt.Errorf("failed to parse %s: %w", path, err)
			}

			if parsed.Module != nil && parsed.Module.Mod.Path != "" {
				modName := parsed.Module.Mod.Path
				modDir := filepath.Dir(path)
				moduleDirMap[modName] = modDir
				modules = append(modules, moduleInfo{
					name: modName,
					dir:  modDir,
				})
			}
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to discover modules in %s: %w", absDir, err)
	}

	var sortedModulesDesc []moduleInfo
	sortedModulesDesc = append(sortedModulesDesc, modules...)
	slices.SortFunc(sortedModulesDesc, func(a, b moduleInfo) int {
		return len(b.name) - len(a.name)
	})

	findOwningModule := func(pkg string) *moduleInfo {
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

	fset := token.NewFileSet()
	var allRawEdges []rawEdge

	for _, m := range modules {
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
				targetMod := findOwningModule(pkg)
				if targetMod != nil && targetMod.name != m.name {
					allRawEdges = append(allRawEdges, rawEdge{
						fromMod: m.name,
						toMod:   targetMod.name,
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

	type cyclePathInfo struct {
		displayCycle []string
		steps        []string
	}

	var foundCycles []cyclePathInfo
	visitedCycleKeys := make(map[string]bool)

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

	for _, rootCandidate := range modules {
		containedMods := make(map[string]bool)
		for _, m := range modules {
			if m.name == rootCandidate.name || isSubdirOf(m.dir, rootCandidate.dir) {
				containedMods[m.name] = true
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
				fromNode = rootCandidate.name
			}

			toNode := edge.toMod
			if containedMods[edge.toMod] {
				toNode = rootCandidate.name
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

		var findCycleFromRoot func(curr string) bool
		findCycleFromRoot = func(curr string) bool {
			inStack[curr] = true

			for _, edge := range adj[curr] {
				dfsStack = append(dfsStack, dfsStep{
					node:      edge.target,
					rawTarget: edge.rawTarget,
					file:      edge.file,
				})

				if edge.target == rootCandidate.name {
					var displayCycle []string
					var steps []string

					displayCycle = append(displayCycle, rootCandidate.name)
					for i, step := range dfsStack {
						if i == len(dfsStack)-1 && step.rawTarget != rootCandidate.name {
							displayCycle = append(displayCycle, fmt.Sprintf("%s (inside %s)", step.rawTarget, rootCandidate.name))
						} else {
							displayCycle = append(displayCycle, step.node)
						}

						fromName := rootCandidate.name
						if i > 0 {
							fromName = dfsStack[i-1].node
						}
						targetDesc := step.node
						if i == len(dfsStack)-1 && step.rawTarget != rootCandidate.name {
							targetDesc = step.rawTarget
						}
						steps = append(steps, fmt.Sprintf("  %s imports %s in %s", fromName, targetDesc, step.file))
					}

					key := strings.Join(displayCycle, " -> ")
					lastStep := dfsStack[len(dfsStack)-1]
					if lastStep.rawTarget == rootCandidate.name {
						// For simple cycles, canonicalize the key to prevent duplicate reports of the same loop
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
					if findCycleFromRoot(edge.target) {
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

		findCycleFromRoot(rootCandidate.name)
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
