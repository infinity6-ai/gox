// Package godevgowork provides operations for inspecting and managing go.work workspaces.
package godevgowork

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// GomodReplaces manages local filesystem replace directives across all go.mod files referenced in a go.work file.
type GomodReplaces struct {
	Gowork        string   `json:"gowork"`
	On            bool     `json:"on"`
	Off           bool     `json:"off"`
	UpdatedFiles  []string `json:"updated_files"`
	OutputContent string   `json:"output_content"`
}

type parsedModFile struct {
	path       string
	dir        string
	file       *modfile.File
	rawContent []byte
	fileMode   os.FileMode
}

// Execute parses the specified go.work file and toggles relative replace directives on or off in each referenced go.mod.
func (g *GomodReplaces) Execute(ctx context.Context) error {
	if g == nil {
		return fmt.Errorf("GomodReplaces instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	if (g.On && g.Off) || (!g.On && !g.Off) {
		return fmt.Errorf("must specify either on or off")
	}

	goworkPath := strings.TrimSpace(g.Gowork)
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

	moduleDirMap := make(map[string]string)
	var modFiles []parsedModFile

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

		info, err := os.Stat(modPath)
		if err != nil {
			return fmt.Errorf("failed to stat go.mod at %s: %w", modPath, err)
		}

		modContent, err := os.ReadFile(modPath)
		if err != nil {
			return fmt.Errorf("failed to read go.mod at %s: %w", modPath, err)
		}

		parsed, err := modfile.Parse(modPath, modContent, nil)
		if err != nil {
			return fmt.Errorf("failed to parse go.mod at %s: %w", modPath, err)
		}

		if parsed.Module != nil && parsed.Module.Mod.Path != "" {
			moduleDirMap[parsed.Module.Mod.Path] = useDiskPath
		}

		modFiles = append(modFiles, parsedModFile{
			path:       modPath,
			dir:        useDiskPath,
			file:       parsed,
			rawContent: modContent,
			fileMode:   info.Mode().Perm(),
		})
	}

	var updatedFiles []string

	for _, mf := range modFiles {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context canceled: %w", err)
		}

		changed := false

		if g.On {
			for _, req := range mf.file.Require {
				if req == nil || req.Mod.Path == "" {
					continue
				}
				targetDir, isMonorepoMod := moduleDirMap[req.Mod.Path]
				if !isMonorepoMod || targetDir == mf.dir {
					continue
				}

				relPath, err := filepath.Rel(mf.dir, targetDir)
				if err != nil {
					return fmt.Errorf("failed to calculate relative path from %s to %s: %w", mf.dir, targetDir, err)
				}
				relPath = filepath.ToSlash(relPath)
				if !strings.HasPrefix(relPath, ".") {
					relPath = "./" + relPath
				}

				alreadyHas := false
				for _, rep := range mf.file.Replace {
					if rep != nil && rep.Old.Path == req.Mod.Path && rep.New.Path == relPath && rep.New.Version == "" {
						alreadyHas = true
						break
					}
				}
				if !alreadyHas {
					logger.Info(ctx, "add replace", map[string]any{"file": mf.path, "module": req.Mod.Path, "target": relPath})
					if err := mf.file.AddReplace(req.Mod.Path, "", relPath, ""); err != nil {
						return fmt.Errorf("failed to add replace directive in %s: %w", mf.path, err)
					}
					changed = true
				}
			}
		} else if g.Off {
			for _, rep := range mf.file.Replace {
				if rep == nil {
					continue
				}
				if _, isMonorepoMod := moduleDirMap[rep.Old.Path]; isMonorepoMod {
					logger.Info(ctx, "drop replace", map[string]any{"file": mf.path, "module": rep.Old.Path})
					if err := mf.file.DropReplace(rep.Old.Path, rep.Old.Version); err != nil {
						return fmt.Errorf("failed to drop replace directive in %s: %w", mf.path, err)
					}
					changed = true
				}
			}
		}

		if !changed {
			continue
		}

		formatted, err := mf.file.Format()
		if err != nil {
			return fmt.Errorf("failed to format %s: %w", mf.path, err)
		}

		if !bytes.Equal(mf.rawContent, formatted) {
			if err := os.WriteFile(mf.path, formatted, mf.fileMode); err != nil {
				return fmt.Errorf("failed to write %s: %w", mf.path, err)
			}
			updatedFiles = append(updatedFiles, mf.path)
		}
	}

	slices.Sort(updatedFiles)
	if updatedFiles == nil {
		updatedFiles = []string{}
	}

	g.UpdatedFiles = updatedFiles
	g.OutputContent = strings.Join(updatedFiles, "\n")

	return nil
}
