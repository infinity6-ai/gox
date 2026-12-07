package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/pipellel/pipellelcmd"
)

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// FindRootDir searches upward from the current working directory for gox root (containing comp.sh and go.mod).
func FindRootDir() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("failed to get current working directory: %w", err)
	}

	for {
		compSh := filepath.Join(dir, "comp.sh")
		goMod := filepath.Join(dir, "go.mod")
		if fileExists(compSh) && fileExists(goMod) {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return "", fmt.Errorf("could not locate gox root directory containing comp.sh and go.mod")
}

func main() {
	rootDir, err := FindRootDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}

	comps, err := DiscoverComponents(rootDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Warning: dynamic component discovery failed: %v (using default component graph)\n", err)
		comps = KnownComponents
	}

	hub, err := BuildHub(rootDir, comps)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error building pipeline hub: %v\n", err)
		os.Exit(1)
	}

	cmd := pipellelcmd.New(hub, pipellelcmd.Options{
		Use:   "buildllel",
		Short: "Concurrent build runner for gox using pipellel",
	})
	pipellelcmd.Execute(cmd)
}
