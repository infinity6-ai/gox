// Package godevgomod provides operations for analyzing and updating go.mod files.
package godevgomod

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// DepVersionItem represents a dependency with its module path, version, and direct/indirect status.
type DepVersionItem struct {
	Module  string `json:"module"`
	Version string `json:"version"`
	Direct  bool   `json:"direct"`
}

// DepGetVersions extracts dependency details from go.mod with optional prefix and direct/indirect filters.
type DepGetVersions struct {
	InputContent  string           `json:"input_content"`
	Prefix        string           `json:"prefix,omitempty"`
	Direct        bool             `json:"direct,omitempty"`
	Indirect      bool             `json:"indirect,omitempty"`
	Dependencies  []DepVersionItem `json:"dependencies"`
	OutputContent string           `json:"output_content"`
}

// Execute extracts dependency entries from InputContent and formats them as TSV in OutputContent.
func (d *DepGetVersions) Execute(ctx context.Context) error {
	if d == nil {
		return fmt.Errorf("DepGetVersions instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	if strings.TrimSpace(d.InputContent) == "" {
		return fmt.Errorf("input content is required")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	f, err := modfile.Parse("go.mod", []byte(d.InputContent), nil)
	if err != nil {
		return fmt.Errorf("failed to parse input go.mod content: %w", err)
	}

	prefix := strings.TrimSpace(d.Prefix)
	prefixClean := strings.TrimSuffix(prefix, "/")
	prefixWithSlash := prefixClean + "/"
	matchesPrefix := func(path string) bool {
		if prefix == "" {
			return true
		}
		return path == prefixClean || strings.HasPrefix(path, prefixWithSlash)
	}

	var items []DepVersionItem
	for _, req := range f.Require {
		if req == nil || req.Mod.Path == "" {
			continue
		}

		if !matchesPrefix(req.Mod.Path) {
			continue
		}

		isDirect := !req.Indirect

		// Filter by direct/indirect flags
		if d.Direct && !d.Indirect && !isDirect {
			continue
		}
		if d.Indirect && !d.Direct && isDirect {
			continue
		}

		items = append(items, DepVersionItem{
			Module:  req.Mod.Path,
			Version: req.Mod.Version,
			Direct:  isDirect,
		})
	}

	slices.SortFunc(items, func(a, b DepVersionItem) int {
		return strings.Compare(a.Module, b.Module)
	})

	if items == nil {
		items = []DepVersionItem{}
	}

	d.Dependencies = items

	var lines []string
	for _, item := range items {
		lines = append(lines, fmt.Sprintf("%s\t%s\t%t", item.Module, item.Version, item.Direct))
	}
	d.OutputContent = strings.Join(lines, "\n")

	return nil
}
