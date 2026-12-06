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

// ReplaceItem represents a replace directive found in a go.mod file.
type ReplaceItem struct {
	File    string `json:"file"`
	OldPath string `json:"old_path"`
	NewPath string `json:"new_path"`
}

// CheckGomodNoReplaces verifies that no replace directives exist across go.mod files referenced in go.work.
type CheckGomodNoReplaces struct {
	Gowork        string        `json:"gowork"`
	FoundReplaces []ReplaceItem `json:"found_replaces"`
	OutputContent string        `json:"output_content"`
}

// Execute parses the specified go.work file and verifies that none of the referenced go.mod files contain replaces.
func (c *CheckGomodNoReplaces) Execute(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("CheckGomodNoReplaces instance cannot be nil")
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

	var found []ReplaceItem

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

		for _, rep := range parsed.Replace {
			if rep == nil {
				continue
			}
			newTarget := rep.New.Path
			if rep.New.Version != "" {
				newTarget += " " + rep.New.Version
			}
			found = append(found, ReplaceItem{
				File:    modPath,
				OldPath: rep.Old.Path,
				NewPath: newTarget,
			})
		}
	}

	slices.SortFunc(found, func(a, b ReplaceItem) int {
		if cmp := strings.Compare(a.File, b.File); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.OldPath, b.OldPath)
	})

	if found == nil {
		found = []ReplaceItem{}
	}

	c.FoundReplaces = found

	var lines []string
	for _, r := range found {
		lines = append(lines, fmt.Sprintf("%s: replace %s => %s", r.File, r.OldPath, r.NewPath))
	}
	c.OutputContent = strings.Join(lines, "\n")

	if len(found) > 0 {
		return fmt.Errorf("found %d replace directive(s) across go.work modules:\n%s", len(found), c.OutputContent)
	}

	return nil
}
