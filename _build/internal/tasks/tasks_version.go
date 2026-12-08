package tasks

import (
	"fmt"
	"path/filepath"

	"github.com/infinity6-ai/execllel/must"
	"github.com/infinity6-ai/gox/_build/internal/versioninc"
)

// VersionInc increments the patch version number directly in versionz/version/version.go and prints the new version.
func VersionInc(repoDir string) string {
	if repoDir == "" {
		repoDir = "."
	}
	filePath := filepath.Join(repoDir, "versionz", "version", "version.go")
	newVer := must.Must1(versioninc.IncrementFile(filePath))
	fmt.Println(newVer)
	return newVer
}
