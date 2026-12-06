// Package godevgomod provides operations for analyzing and updating go.mod files.
package godevgomod

import (
	"context"
	"fmt"
	"io/fs"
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

// CheckNoReplaces verifies that no replace directives exist across target go.mod files, directories, or go.work references.
type CheckNoReplaces struct {
	Target        string        `json:"target"`
	InputContent  string        `json:"input_content,omitempty"`
	FoundReplaces []ReplaceItem `json:"found_replaces"`
	OutputContent string        `json:"output_content"`
}

// Execute checks the target for any replace directives and returns an error if any are found.
func (c *CheckNoReplaces) Execute(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("CheckNoReplaces instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	target := strings.TrimSpace(c.Target)
	if target == "" {
		target = "."
	}

	var found []ReplaceItem

	checkFile := func(filePath string, content []byte) error {
		f, err := modfile.Parse(filePath, content, nil)
		if err != nil {
			return fmt.Errorf("failed to parse %s: %w", filePath, err)
		}

		for _, rep := range f.Replace {
			if rep == nil {
				continue
			}
			newTarget := rep.New.Path
			if rep.New.Version != "" {
				newTarget += " " + rep.New.Version
			}
			found = append(found, ReplaceItem{
				File:    filePath,
				OldPath: rep.Old.Path,
				NewPath: newTarget,
			})
		}
		return nil
	}

	if target == "-" {
		if strings.TrimSpace(c.InputContent) == "" {
			return fmt.Errorf("input content is required when reading from stdin (\"-\")")
		}
		if err := checkFile("-", []byte(c.InputContent)); err != nil {
			return err
		}
	} else {
		info, err := os.Stat(target)
		if err != nil {
			return fmt.Errorf("failed to stat %s: %w", target, err)
		}

		if info.IsDir() {
			err = filepath.WalkDir(target, func(path string, d fs.DirEntry, err error) error {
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
					content, err := os.ReadFile(path)
					if err != nil {
						return fmt.Errorf("failed to read %s: %w", path, err)
					}
					if err := checkFile(path, content); err != nil {
						return err
					}
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("failed to walk directory %s: %w", target, err)
			}
		} else {
			baseName := filepath.Base(target)
			if baseName == "go.work" || strings.HasSuffix(target, ".work") {
				workContent, err := os.ReadFile(target)
				if err != nil {
					return fmt.Errorf("failed to read go.work at %s: %w", target, err)
				}
				workFile, err := modfile.ParseWork(target, workContent, nil)
				if err != nil {
					return fmt.Errorf("failed to parse go.work at %s: %w", target, err)
				}

				goworkDir := filepath.Dir(target)
				for _, use := range workFile.Use {
					if use == nil || strings.TrimSpace(use.Path) == "" {
						continue
					}
					usePath := use.Path
					if !filepath.IsAbs(usePath) {
						usePath = filepath.Join(goworkDir, usePath)
					}
					modPath := filepath.Join(usePath, "go.mod")
					modContent, err := os.ReadFile(modPath)
					if err != nil {
						return fmt.Errorf("failed to read %s: %w", modPath, err)
					}
					if err := checkFile(modPath, modContent); err != nil {
						return err
					}
				}
			} else {
				content, err := os.ReadFile(target)
				if err != nil {
					return fmt.Errorf("failed to read %s: %w", target, err)
				}
				if err := checkFile(target, content); err != nil {
					return err
				}
			}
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
		return fmt.Errorf("found %d replace directive(s):\n%s", len(found), c.OutputContent)
	}

	return nil
}
