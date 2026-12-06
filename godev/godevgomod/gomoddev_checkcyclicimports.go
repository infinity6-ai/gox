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

// CheckCyclicImports analyzes a project's internal package imports and reports any circular import paths.
type CheckCyclicImports struct {
	Gomod         string     `json:"gomod"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

// Execute parses the project's go.mod, inspects production .go imports, and detects circular package dependencies.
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

	absPath, err := filepath.Abs(gomodPath)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", gomodPath, err)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("failed to stat %s: %w", absPath, err)
	}

	if info.IsDir() {
		absPath = filepath.Join(absPath, "go.mod")
	}

	content, err := os.ReadFile(absPath)
	if err != nil {
		return fmt.Errorf("failed to read %s: %w", absPath, err)
	}

	parsed, err := modfile.Parse(absPath, content, nil)
	if err != nil {
		return fmt.Errorf("failed to parse %s: %w", absPath, err)
	}

	if parsed.Module == nil || strings.TrimSpace(parsed.Module.Mod.Path) == "" {
		return fmt.Errorf("module path not found in %s", absPath)
	}

	modulePath := strings.TrimSpace(parsed.Module.Mod.Path)
	projectDir := filepath.Dir(absPath)

	allPackages := make(map[string]bool)
	adj := make(map[string]map[string]string)

	fset := token.NewFileSet()

	err = filepath.WalkDir(projectDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" || name == "testdata" {
				return filepath.SkipDir
			}
			// Skip submodules with their own go.mod
			if path != projectDir {
				if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
					return filepath.SkipDir
				}
			}
			return nil
		}

		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		// Always ignore test files
		if strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}

		logger.Info(ctx, "scanned file", map[string]any{"file": path})

		relDir, err := filepath.Rel(projectDir, filepath.Dir(path))
		if err != nil {
			return fmt.Errorf("failed to get relative directory for %s: %w", path, err)
		}

		pkgPath := modulePath
		if relDir != "." {
			pkgPath = modulePath + "/" + filepath.ToSlash(relDir)
		}

		allPackages[pkgPath] = true
		if adj[pkgPath] == nil {
			adj[pkgPath] = make(map[string]string)
		}

		node, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			return fmt.Errorf("failed to parse imports from %s: %w", path, err)
		}

		for _, imp := range node.Imports {
			if imp == nil || imp.Path == nil {
				continue
			}
			targetPkg := strings.Trim(imp.Path.Value, `"`)
			if targetPkg == modulePath || strings.HasPrefix(targetPkg, modulePath+"/") {
				if targetPkg != pkgPath {
					if _, exists := adj[pkgPath][targetPkg]; !exists {
						adj[pkgPath][targetPkg] = path
					}
				}
			}
		}

		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to analyze Go packages in %s: %w", projectDir, err)
	}

	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)

	state := make(map[string]int)
	var path []string
	var foundCycles [][]string
	visitedCycles := make(map[string]bool)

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

	var dfs func(node string)
	dfs = func(node string) {
		state[node] = visiting
		path = append(path, node)

		var neighbors []string
		for neighbor := range adj[node] {
			neighbors = append(neighbors, neighbor)
		}
		slices.Sort(neighbors)

		for _, neighbor := range neighbors {
			if state[neighbor] == visiting {
				var cycle []string
				for i := len(path) - 1; i >= 0; i-- {
					cycle = append([]string{path[i]}, cycle...)
					if path[i] == neighbor {
						break
					}
				}
				cycle = append(cycle, neighbor)
				canon := canonicalize(cycle)
				key := strings.Join(canon, " -> ")
				if !visitedCycles[key] {
					visitedCycles[key] = true
					foundCycles = append(foundCycles, canon)
				}
			} else if state[neighbor] == unvisited {
				dfs(neighbor)
			}
		}

		path = path[:len(path)-1]
		state[node] = visited
	}

	var sortedPkgs []string
	for p := range allPackages {
		sortedPkgs = append(sortedPkgs, p)
	}
	slices.Sort(sortedPkgs)

	for _, p := range sortedPkgs {
		if state[p] == unvisited {
			dfs(p)
		}
	}

	slices.SortFunc(foundCycles, func(a, b []string) int {
		return strings.Compare(strings.Join(a, " -> "), strings.Join(b, " -> "))
	})

	if foundCycles == nil {
		foundCycles = [][]string{}
	}

	c.Cycles = foundCycles

	var lines []string
	for _, cyc := range foundCycles {
		lines = append(lines, strings.Join(cyc, " -> "))
		for i := 0; i < len(cyc)-1; i++ {
			from := cyc[i]
			to := cyc[i+1]
			file := adj[from][to]
			lines = append(lines, fmt.Sprintf("  %s imports %s in %s", from, to, file))
		}
	}
	c.OutputContent = strings.Join(lines, "\n")

	if len(foundCycles) > 0 {
		return fmt.Errorf("found %d cyclic import path(s) in %s:\n%s", len(foundCycles), modulePath, c.OutputContent)
	}

	return nil
}
