package vprocs

import (
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/must"
	"github.com/infinity6-ai/execllel/procs"
	_ "github.com/infinity6-ai/execllel/shs/shsgit"
	_ "github.com/infinity6-ai/execllel/shs/shsos"
)

var (
	// CleanProc is the virtual proc for recursively cleaning all "target" directories.
	CleanProc = procs.New("clean.llel", must.Catch(func() {
		var args []string
		if len(os.Args) > 1 {
			args = os.Args[1:]
		}
		Clean(".", args...)
	}))
)

// Register ensures virtual procs are initialized and registered.
func Register() {
	_ = CleanProc
}

// Clean recursively removes any directory named "target".
// If compNames are provided, only target directories under those components are cleaned.
// If no compNames are provided (or "all" is passed), all target directories under repoDir are cleaned.
func Clean(repoDir string, compNames ...string) {
	if repoDir == "" {
		repoDir = "."
	}

	cleanDir := func(base string) {
		if _, err := os.Stat(base); err != nil {
			return
		}
		_ = filepath.Walk(base, func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				if info.Name() == ".git" {
					return filepath.SkipDir
				}
				if info.Name() == "target" {
					must.Must(os.RemoveAll(path))
					return filepath.SkipDir
				}
			}
			return nil
		})
	}

	isAll := len(compNames) == 0 || (len(compNames) == 1 && (compNames[0] == "all" || compNames[0] == ""))
	if isAll {
		cleanDir(repoDir)
	} else {
		for _, name := range compNames {
			cleanDir(filepath.Join(repoDir, name))
		}
	}
}
