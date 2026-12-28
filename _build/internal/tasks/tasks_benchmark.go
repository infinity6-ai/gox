package tasks

import (
	"os"
	"path/filepath"

	"github.com/infinity6-ai/execllel/execllel"
	"github.com/infinity6-ai/execllel/must"
)

// BenchmarkUpdate ensures benchmark datasets are generated and compiles the Docker benchmark image.
func BenchmarkUpdate(r *execllel.Runner, repoDir, comp string) {
	if repoDir == "" {
		repoDir = "."
	}

	dataDir := filepath.Join(repoDir, comp, "internal", "benchmark", "data")
	defaultDataset := filepath.Join(dataDir, "dataset.txt")

	// 1. Ensure default dataset exists; generate 100MB text dataset if missing
	if _, err := os.Stat(defaultDataset); os.IsNotExist(err) {
		datagenPkg := "./" + comp + "/internal/benchmark/datagen"
		r.Push(r.Command("id:bench-datagen:"+comp, "go", "run", datagenPkg, "--size-mb", "100", "--format", "text", "--out-dir", dataDir).WithDir(repoDir)).MustWait()
	}

	// 2. Build multi-stage benchmark Docker image
	dockerfile := filepath.Join(comp, "Dockerfile.benchmark")
	tag := comp + "-benchmark:latest"
	r.Push(r.Command("id:bench-build:"+comp, "docker", "build", "-t", tag, "-f", dockerfile, repoDir).WithDir(repoDir)).MustWait()
}

// BenchmarkRun executes containerized benchmarks under strict cgroup hardware envelopes.
func BenchmarkRun(r *execllel.Runner, repoDir, comp string, args []string) {
	if repoDir == "" {
		repoDir = "."
	}

	tag := comp + "-benchmark:latest"
	absDataDir, err := filepath.Abs(filepath.Join(repoDir, comp, "internal", "benchmark", "data"))
	must.Must(err)

	// Ensure data directory exists
	defaultDataset := filepath.Join(absDataDir, "dataset.txt")
	if _, err := os.Stat(defaultDataset); os.IsNotExist(err) {
		datagenPkg := "./" + comp + "/internal/benchmark/datagen"
		r.Push(r.Command("id:bench-datagen:"+comp, "go", "run", datagenPkg, "--size-mb", "100", "--format", "text", "--out-dir", absDataDir).WithDir(repoDir)).MustWait()
	}

	scenario := "scenario1_wordcount"
	if len(args) > 0 && args[0] != "" {
		scenario = args[0]
	}

	// 1. Run flowz container
	r.Push(r.Command("id:bench-flowz:"+comp,
		"docker", "run", "--rm",
		"--cpus=4.0",
		"--memory=4g",
		"--memory-swap=4g",
		"-v", absDataDir+":/data:ro",
		tag, scenario, "flowz", "/data/dataset.txt",
	).WithDir(repoDir)).MustWait()

	// 2. Run PySpark container
	r.Push(r.Command("id:bench-pyspark:"+comp,
		"docker", "run", "--rm",
		"--cpus=4.0",
		"--memory=4g",
		"--memory-swap=4g",
		"-v", absDataDir+":/data:ro",
		tag, scenario, "pyspark", "/data/dataset.txt",
	).WithDir(repoDir)).MustWait()
}
