// Package godevgowork provides operations for inspecting and managing go.work workspaces.
package godevgowork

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

// CheckCyclic analyzes go.work module dependencies by parsing .go imports and reports any cyclic dependency paths.
type CheckCyclic struct {
	Gowork        string     `json:"gowork"`
	IncludeTests  bool       `json:"include_tests,omitempty"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

// Execute parses the specified go.work file, inspects .go imports across all member modules, and detects circular dependencies.
func (c *CheckCyclic) Execute(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("CheckCyclic instance cannot be nil")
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

	type modInfo struct {
		name string
		dir  string
	}
	var mods []modInfo
	moduleDirMap := make(map[string]string)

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
		logger.Info(ctx, "scanned file", map[string]any{"file": modPath})

		modContent, err := os.ReadFile(modPath)
		if err != nil {
			return fmt.Errorf("failed to read %s: %w", modPath, err)
		}

		parsed, err := modfile.Parse(modPath, modContent, nil)
		if err != nil {
			return fmt.Errorf("failed to parse %s: %w", modPath, err)
		}

		if parsed.Module != nil && parsed.Module.Mod.Path != "" {
			modName := parsed.Module.Mod.Path
			moduleDirMap[modName] = useDiskPath
			mods = append(mods, modInfo{
				name: modName,
				dir:  useDiskPath,
			})
		}
	}

	var sortedModulesDesc []string
	for _, m := range mods {
		sortedModulesDesc = append(sortedModulesDesc, m.name)
	}
	slices.SortFunc(sortedModulesDesc, func(a, b string) int {
		return len(b) - len(a)
	})

	findOwningModule := func(pkg string) string {
		for _, m := range sortedModulesDesc {
			if pkg == m || strings.HasPrefix(pkg, m+"/") {
				return m
			}
		}
		return ""
	}

	adj := make(map[string]map[string]string)
	for _, m := range mods {
		adj[m.name] = make(map[string]string)
	}

	fset := token.NewFileSet()

	for _, m := range mods {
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
				// Skip nested submodules if they have their own go.mod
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
				if targetMod != "" && targetMod != m.name {
					if _, exists := adj[m.name][targetMod]; !exists {
						adj[m.name][targetMod] = path
					}
				}
			}

			return nil
		})
		if err != nil {
			return fmt.Errorf("failed to analyze Go files in module %s (%s): %w", m.name, m.dir, err)
		}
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

	var sortedMods []string
	for _, m := range mods {
		sortedMods = append(sortedMods, m.name)
	}
	slices.Sort(sortedMods)

	for _, m := range sortedMods {
		if state[m] == unvisited {
			dfs(m)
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
		return fmt.Errorf("found %d cyclic dependency path(s):\n%s", len(foundCycles), c.OutputContent)
	}

	return nil
}
