// Package godevgowork provides operations for inspecting and managing go.work workspaces.
package godevgowork

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// CheckCyclic analyzes go.work module dependencies and reports any cyclic/circular dependency paths.
type CheckCyclic struct {
	Gowork        string     `json:"gowork"`
	Cycles        [][]string `json:"cycles"`
	OutputContent string     `json:"output_content"`
}

// Execute parses the specified go.work file, builds the workspace dependency graph, and detects circular dependencies.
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

	allMods := make(map[string]bool)
	type modInfo struct {
		name string
		path string
		file *modfile.File
	}
	var mods []modInfo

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
			allMods[modName] = true
			mods = append(mods, modInfo{
				name: modName,
				path: modPath,
				file: parsed,
			})
		}
	}

	adj := make(map[string][]string)
	for _, m := range mods {
		var deps []string
		for _, req := range m.file.Require {
			if req != nil && allMods[req.Mod.Path] {
				deps = append(deps, req.Mod.Path)
			}
		}
		slices.Sort(deps)
		adj[m.name] = slices.Compact(deps)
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

		for _, neighbor := range adj[node] {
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
	for m := range allMods {
		sortedMods = append(sortedMods, m)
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
	}
	c.OutputContent = strings.Join(lines, "\n")

	if len(foundCycles) > 0 {
		return fmt.Errorf("found %d cyclic dependency path(s):\n%s", len(foundCycles), c.OutputContent)
	}

	return nil
}
