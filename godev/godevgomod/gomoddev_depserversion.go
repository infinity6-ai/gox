package godevgomod

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strings"

	"golang.org/x/mod/modfile"
)

// DepSetVersion updates the required versions of module dependencies matching Prefix in a go.mod file.
type DepSetVersion struct {
	Gomod         string
	Prefix        string
	TargetVersion string
}

// NewDepSetVersion constructs a new DepSetVersion instance.
func NewDepSetVersion(gomod, prefix, targetVersion string) *DepSetVersion {
	return &DepSetVersion{
		Gomod:         gomod,
		Prefix:        prefix,
		TargetVersion: targetVersion,
	}
}

// Execute performs the version update on the specified go.mod file.
func (d *DepSetVersion) Execute(ctx context.Context) error {
	if d == nil {
		return fmt.Errorf("DepSetVersion instance cannot be nil")
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	prefix := strings.TrimSpace(d.Prefix)
	if prefix == "" {
		return fmt.Errorf("prefix is required")
	}

	targetVersion := strings.TrimSpace(d.TargetVersion)
	if targetVersion == "" {
		return fmt.Errorf("target version is required")
	}

	if len(targetVersion) > 0 && targetVersion[0] >= '0' && targetVersion[0] <= '9' {
		targetVersion = "v" + targetVersion
	}

	gomodPath := strings.TrimSpace(d.Gomod)
	if gomodPath == "" {
		gomodPath = "go.mod"
	}

	content, err := os.ReadFile(gomodPath)
	if err != nil {
		return fmt.Errorf("failed to read go.mod file at %s: %w", gomodPath, err)
	}

	if err := ctx.Err(); err != nil {
		return fmt.Errorf("context canceled: %w", err)
	}

	f, err := modfile.Parse(gomodPath, content, nil)
	if err != nil {
		return fmt.Errorf("failed to parse go.mod file at %s: %w", gomodPath, err)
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
		}
	}

	for _, p := range matchedPaths {
		if err := f.AddRequire(p, targetVersion); err != nil {
			return fmt.Errorf("failed to set require version for %s: %w", p, err)
		}
	}

	for _, rep := range f.Replace {
		if rep != nil && rep.New.Version != "" && matchesPrefix(rep.New.Path) {
			if err := f.AddReplace(rep.Old.Path, rep.Old.Version, rep.New.Path, targetVersion); err != nil {
				return fmt.Errorf("failed to set replace version for %s: %w", rep.Old.Path, err)
			}
		}
	}

	formatted, err := f.Format()
	if err != nil {
		return fmt.Errorf("failed to format go.mod file at %s: %w", gomodPath, err)
	}

	if bytes.Equal(content, formatted) {
		return nil
	}

	info, err := os.Stat(gomodPath)
	if err != nil {
		return fmt.Errorf("failed to stat go.mod file at %s: %w", gomodPath, err)
	}

	if err := os.WriteFile(gomodPath, formatted, info.Mode().Perm()); err != nil {
		return fmt.Errorf("failed to write updated go.mod file at %s: %w", gomodPath, err)
	}

	return nil
}
