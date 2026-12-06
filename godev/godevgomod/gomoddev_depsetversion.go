package godevgomod

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/mod/modfile"
)

// DepSetVersion updates the required versions of module dependencies matching Prefix in a go.mod file content.
type DepSetVersion struct {
	InputContent  string `json:"input_content"`
	Prefix        string `json:"prefix"`
	TargetVersion string `json:"target_version"`
	OutputContent string `json:"output_content"`
}

// Execute performs the version update on the provided InputContent and stores the result in OutputContent.
func (d *DepSetVersion) Execute(ctx context.Context) error {
	if d == nil {
		return fmt.Errorf("DepSetVersion instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	if strings.TrimSpace(d.InputContent) == "" {
		return fmt.Errorf("input content is required")
	}

	prefix := strings.TrimSpace(d.Prefix)
	if prefix == "" {
		return fmt.Errorf("prefix is required")
	}

	targetVersion := strings.TrimSpace(d.TargetVersion)
	if targetVersion == "" {
		return fmt.Errorf("target version is required")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	f, err := modfile.Parse("go.mod", []byte(d.InputContent), nil)
	if err != nil {
		return fmt.Errorf("failed to parse input go.mod content: %w", err)
	}

	prefixClean := strings.TrimSuffix(prefix, "/")
	prefixWithSlash := prefixClean + "/"
	matchesPrefix := func(path string) bool {
		return path == prefixClean || strings.HasPrefix(path, prefixWithSlash)
	}

	var matchedPaths []string
	for _, req := range f.Require {
		if req != nil && matchesPrefix(req.Mod.Path) {
			matchedPaths = append(matchedPaths, req.Mod.Path)
			if req.Mod.Version != targetVersion {
				logger.Info(ctx, "update require version", map[string]any{
					"module": req.Mod.Path,
					"old":    req.Mod.Version,
					"new":    targetVersion,
				})
			}
		}
	}

	for _, p := range matchedPaths {
		if err := f.AddRequire(p, targetVersion); err != nil {
			return fmt.Errorf("failed to set require version for %s: %w", p, err)
		}
	}

	for _, rep := range f.Replace {
		if rep != nil && rep.New.Version != "" && matchesPrefix(rep.New.Path) {
			if rep.New.Version != targetVersion {
				logger.Info(ctx, "update replace version", map[string]any{
					"module": rep.New.Path,
					"old":    rep.New.Version,
					"new":    targetVersion,
				})
			}
			if err := f.AddReplace(rep.Old.Path, rep.Old.Version, rep.New.Path, targetVersion); err != nil {
				return fmt.Errorf("failed to set replace version for %s: %w", rep.Old.Path, err)
			}
		}
	}

	formatted, err := f.Format()
	if err != nil {
		return fmt.Errorf("failed to format go.mod content: %w", err)
	}

	d.OutputContent = string(formatted)
	return nil
}
