// Package godevgomod provides operations for analyzing and updating go.mod files.
package godevgomod

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

// DepGetVersion extracts unique versions of module dependencies matching Prefix from a go.mod file content.
type DepGetVersion struct {
	InputContent   string   `json:"input_content"`
	Prefix         string   `json:"prefix"`
	UniqueVersions []string `json:"unique_versions"`
	Versions       []string `json:"versions,omitempty"`
	OutputContent  string   `json:"output_content"`
}

// Execute extracts matching unique versions from InputContent and stores them in UniqueVersions and OutputContent.
func (d *DepGetVersion) Execute(ctx context.Context) error {
	if d == nil {
		return fmt.Errorf("DepGetVersion instance cannot be nil")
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

	uniqueMap := make(map[string]struct{})
	for _, req := range f.Require {
		if req != nil && matchesPrefix(req.Mod.Path) && req.Mod.Version != "" {
			uniqueMap[req.Mod.Version] = struct{}{}
		}
	}

	for _, rep := range f.Replace {
		if rep != nil && rep.New.Version != "" && matchesPrefix(rep.New.Path) {
			uniqueMap[rep.New.Version] = struct{}{}
		}
	}

	var uniqueList []string
	for v := range uniqueMap {
		uniqueList = append(uniqueList, v)
	}
	slices.Sort(uniqueList)

	if uniqueList == nil {
		uniqueList = []string{}
	}

	d.UniqueVersions = uniqueList
	d.Versions = uniqueList
	d.OutputContent = strings.Join(uniqueList, "\n")

	return nil
}
