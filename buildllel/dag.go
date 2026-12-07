package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Component represents a modular gox package and its direct internal dependencies.
type Component struct {
	Name string   `json:"name"`
	Deps []string `json:"deps,omitempty"`
}

// KnownComponents defines the baseline components and their dependency order.
var KnownComponents = []Component{
	{Name: "versionz", Deps: nil},
	{Name: "commonz", Deps: []string{"versionz"}},
	{Name: "godev", Deps: []string{"commonz"}},
	{Name: "cryptz", Deps: []string{"commonz"}},
	{Name: "schemaz", Deps: []string{"commonz"}},
	{Name: "httpz", Deps: []string{"commonz"}},
	{Name: "fsz", Deps: []string{"commonz"}},
	{Name: "routez", Deps: []string{"schemaz", "httpz"}},
	{Name: "msgz", Deps: []string{"fsz"}},
	{Name: "storez", Deps: []string{"cryptz"}},
	{Name: "bqz", Deps: []string{"fsz"}},
	{Name: "brwjsz", Deps: []string{"httpz"}},
}

const goxModulePrefix = "github.com/infinity6-ai/gox/"

// DiscoverComponents discovers all components in rootDir by inspecting child directories with a go.mod file.
func DiscoverComponents(rootDir string) ([]Component, error) {
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read root directory %s: %w", rootDir, err)
	}

	var comps []Component
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || name == "buildllel" || name == "meta" || name == "internal" {
			continue
		}

		modPath := filepath.Join(rootDir, name, "go.mod")
		if !fileExists(modPath) {
			continue
		}

		deps, err := parseInternalDeps(modPath)
		if err != nil {
			return nil, fmt.Errorf("failed to parse dependencies for %s: %w", name, err)
		}

		comps = append(comps, Component{
			Name: name,
			Deps: deps,
		})
	}

	if len(comps) == 0 {
		return KnownComponents, nil
	}

	// Sort components topologically
	ordered, err := OrderComponents(comps)
	if err != nil {
		return nil, fmt.Errorf("failed to order discovered components: %w", err)
	}

	return ordered, nil
}

func parseInternalDeps(modPath string) ([]string, error) {
	f, err := os.Open(modPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open %s: %w", modPath, err)
	}
	defer f.Close()

	var deps []string
	seen := make(map[string]bool)
	scanner := bufio.NewScanner(f)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		// Strip leading require or replace if present
		line = strings.TrimPrefix(line, "require ")
		line = strings.TrimPrefix(line, "replace ")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, goxModulePrefix) {
			fields := strings.Fields(line)
			if len(fields) > 0 {
				depName := strings.TrimPrefix(fields[0], goxModulePrefix)
				// Remove subpackages if any
				if slashIdx := strings.IndexByte(depName, '/'); slashIdx != -1 {
					depName = depName[:slashIdx]
				}
				if depName != "" && !seen[depName] {
					seen[depName] = true
					deps = append(deps, depName)
				}
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("error reading %s: %w", modPath, err)
	}

	sort.Strings(deps)
	return deps, nil
}

// OrderComponents orders components topologically so dependencies always precede dependents.
func OrderComponents(comps []Component) ([]Component, error) {
	compMap := make(map[string]Component)
	for _, c := range comps {
		compMap[c.Name] = c
	}

	visited := make(map[string]int) // 0: unvisited, 1: visiting, 2: visited
	var order []Component

	var visit func(name string) error
	visit = func(name string) error {
		state := visited[name]
		if state == 1 {
			return fmt.Errorf("cyclic dependency detected involving %s", name)
		}
		if state == 2 {
			return nil
		}

		visited[name] = 1
		c, ok := compMap[name]
		if ok {
			for _, dep := range c.Deps {
				if err := visit(dep); err != nil {
					return err
				}
			}
			order = append(order, c)
		}
		visited[name] = 2
		return nil
	}

	// Sort component names deterministically before visiting
	names := make([]string, 0, len(comps))
	for _, c := range comps {
		names = append(names, c.Name)
	}
	sort.Strings(names)

	for _, name := range names {
		if visited[name] == 0 {
			if err := visit(name); err != nil {
				return nil, err
			}
		}
	}

	return order, nil
}

// ComputeWaves partitions components into parallel execution tiers/waves (Level 0, 1, 2...).
func ComputeWaves(comps []Component) ([][]Component, error) {
	compMap := make(map[string]Component)
	inDegree := make(map[string]int)
	dependents := make(map[string][]string)

	for _, c := range comps {
		compMap[c.Name] = c
		inDegree[c.Name] = 0
	}

	for _, c := range comps {
		for _, dep := range c.Deps {
			if _, ok := compMap[dep]; ok {
				inDegree[c.Name]++
				dependents[dep] = append(dependents[dep], c.Name)
			}
		}
	}

	var waves [][]Component
	ready := make([]string, 0)
	for name, deg := range inDegree {
		if deg == 0 {
			ready = append(ready, name)
		}
	}
	sort.Strings(ready)

	processed := 0
	for len(ready) > 0 {
		waveComps := make([]Component, 0, len(ready))
		var nextReady []string

		for _, name := range ready {
			waveComps = append(waveComps, compMap[name])
			processed++

			for _, depName := range dependents[name] {
				inDegree[depName]--
				if inDegree[depName] == 0 {
					nextReady = append(nextReady, depName)
				}
			}
		}

		waves = append(waves, waveComps)
		sort.Strings(nextReady)
		ready = nextReady
	}

	if processed < len(comps) {
		return nil, fmt.Errorf("cyclic dependency detected: only processed %d of %d components", processed, len(comps))
	}

	return waves, nil
}
