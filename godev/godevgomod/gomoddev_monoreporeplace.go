// Package godevgomod provides operations for analyzing and updating go.mod files.
package godevgomod

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// MonoRepoReplace manages local filesystem replace directives across all go.mod files in a monorepo.
type MonoRepoReplace struct {
	Dir           string   `json:"dir"`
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

// Execute scans Dir for go.mod files and toggles monorepo replace directives on or off.
func (m *MonoRepoReplace) Execute(ctx context.Context) error {
	if m == nil {
		return fmt.Errorf("MonoRepoReplace instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	cleanDir := strings.TrimSpace(m.Dir)
	if cleanDir == "" {
		return fmt.Errorf("dir is required")
	}

	if (m.On && m.Off) || (!m.On && !m.Off) {
		return fmt.Errorf("must specify either on or off")
	}

	absDir, err := filepath.Abs(cleanDir)
	if err != nil {
		return fmt.Errorf("failed to resolve absolute path for %s: %w", cleanDir, err)
	}

	info, err := os.Stat(absDir)
	if err != nil {
		return fmt.Errorf("failed to stat directory %s: %w", absDir, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("path %s is not a directory", absDir)
	}

	moduleDirMap := make(map[string]string)
	var modFiles []parsedModFile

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

			fileInfo, err := d.Info()
			if err != nil {
				return fmt.Errorf("failed to get file info for %s: %w", path, err)
			}

			content, err := os.ReadFile(path)
			if err != nil {
				return fmt.Errorf("failed to read %s: %w", path, err)
			}

			parsed, err := modfile.Parse(path, content, nil)
			if err != nil {
				return fmt.Errorf("failed to parse %s: %w", path, err)
			}

			modDir := filepath.Dir(path)
			if parsed.Module != nil && parsed.Module.Mod.Path != "" {
				moduleDirMap[parsed.Module.Mod.Path] = modDir
			}

			modFiles = append(modFiles, parsedModFile{
				path:       path,
				dir:        modDir,
				file:       parsed,
				rawContent: content,
				fileMode:   fileInfo.Mode().Perm(),
			})
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to scan directory %s: %w", absDir, err)
	}

	var updatedFiles []string

	for _, mf := range modFiles {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("context canceled: %w", err)
		}

		changed := false

		if m.On {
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
		} else if m.Off {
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

	m.UpdatedFiles = updatedFiles
	m.OutputContent = strings.Join(updatedFiles, "\n")

	return nil
}
