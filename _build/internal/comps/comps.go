package comps

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/must"
)

// Comp defines a monorepo component and its direct internal dependencies.
type Comp struct {
	Name string
	Deps []string
}

// registry defines all 13 components in topological dependency order.
var registry = []Comp{
	{Name: "versionz"},
	{Name: "commonz", Deps: []string{"versionz"}},
	{Name: "godev", Deps: []string{"commonz", "versionz"}},
	{Name: "cryptz", Deps: []string{"commonz", "versionz"}},
	{Name: "schemaz", Deps: []string{"commonz", "versionz"}},
	{Name: "httpz", Deps: []string{"commonz", "versionz"}},
	{Name: "routez", Deps: []string{"commonz", "httpz", "schemaz", "versionz"}},
	{Name: "fsz", Deps: []string{"commonz", "versionz"}},
	{Name: "msgz", Deps: []string{"commonz", "fsz", "versionz"}},
	{Name: "storez", Deps: []string{"commonz", "cryptz", "versionz"}},
	{Name: "bqz", Deps: []string{"commonz", "fsz", "versionz"}},
	{Name: "brwjsz", Deps: []string{"commonz", "httpz", "versionz"}},
	{Name: "flowz", Deps: []string{"commonz", "fsz", "versionz"}},
}

// All returns a copy of all registered components.
func All() []Comp {
	result := make([]Comp, len(registry))
	copy(result, registry)
	return result
}

// Names returns the names of all registered components in order.
func Names() []string {
	names := make([]string, len(registry))
	for i, c := range registry {
		names[i] = c.Name
	}
	return names
}

// Find looks up a component by name.
func Find(name string) (Comp, bool) {
	for _, c := range registry {
		if c.Name == name {
			return c, true
		}
	}
	return Comp{}, false
}

// MustFind returns a component by name or panics if not found.
func MustFind(name string) Comp {
	c, ok := Find(name)
	if !ok {
		panic(fmt.Errorf("component not found: %s", name))
	}
	return c
}

// HasTestScript returns true if the component directory contains a cmd_unit_test.sh script.
func HasTestScript(repoDir, compName string) bool {
	if repoDir == "" {
		repoDir = "."
	}
	scriptPath := filepath.Join(repoDir, compName, "cmd_unit_test.sh")
	info, err := os.Stat(scriptPath)
	return err == nil && !info.IsDir()
}

// HasBenchmark returns true if the component directory contains a Dockerfile.benchmark file.
func HasBenchmark(repoDir, compName string) bool {
	if repoDir == "" {
		repoDir = "."
	}
	dockerfilePath := filepath.Join(repoDir, compName, "Dockerfile.benchmark")
	info, err := os.Stat(dockerfilePath)
	return err == nil && !info.IsDir()
}

// ValidateGraph verifies that a list of components forms a valid DAG with no cycles
// and no missing dependencies.
func ValidateGraph(comps []Comp) error {
	compMap := make(map[string]Comp, len(comps))
	for _, c := range comps {
		if _, exists := compMap[c.Name]; exists {
			return fmt.Errorf("duplicate component name: %s", c.Name)
		}
		compMap[c.Name] = c
	}

	for _, c := range comps {
		for _, dep := range c.Deps {
			if _, exists := compMap[dep]; !exists {
				return fmt.Errorf("component %q has unknown dependency %q", c.Name, dep)
			}
		}
	}

	// Cycle detection using DFS state: 0 = unvisited, 1 = visiting, 2 = visited
	visited := make(map[string]int, len(comps))
	var visit func(name string) error
	visit = func(name string) error {
		state := visited[name]
		if state == 1 {
			return fmt.Errorf("circular dependency detected involving component: %s", name)
		}
		if state == 2 {
			return nil
		}
		visited[name] = 1
		for _, dep := range compMap[name].Deps {
			if err := visit(dep); err != nil {
				return err
			}
		}
		visited[name] = 2
		return nil
	}

	for _, c := range comps {
		if visited[c.Name] == 0 {
			if err := visit(c.Name); err != nil {
				return err
			}
		}
	}
	return nil
}

// ValidateDirs checks that each component exists as a directory containing a go.mod file.
func ValidateDirs(repoDir string, comps []Comp) error {
	if repoDir == "" {
		repoDir = "."
	}
	for _, c := range comps {
		dir := filepath.Join(repoDir, c.Name)
		info, err := os.Stat(dir)
		if err != nil {
			return fmt.Errorf("component directory missing for %q: %w", c.Name, err)
		}
		if !info.IsDir() {
			return fmt.Errorf("component path is not a directory: %s", dir)
		}
		modPath := filepath.Join(dir, "go.mod")
		if _, err := os.Stat(modPath); err != nil {
			return fmt.Errorf("missing go.mod in component %q: %w", c.Name, err)
		}
	}
	return nil
}

// Validate validates both the graph topology and the disk structure for registry.
func Validate(repoDir string) error {
	if err := ValidateGraph(registry); err != nil {
		return err
	}
	return ValidateDirs(repoDir, registry)
}

// MustValidate runs Validate and panics on error.
func MustValidate(repoDir string) {
	must.Must(Validate(repoDir))
}
