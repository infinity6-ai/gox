package tasks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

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

// BenchmarkRun executes containerized benchmarks under strict cgroup hardware envelopes and renders a final comparison.
func BenchmarkRun(r *execllel.Runner, repoDir, comp string, args []string) {
	if repoDir == "" {
		repoDir = "."
	}

	tag := comp + "-benchmark:latest"
	absDataDir, err := filepath.Abs(filepath.Join(repoDir, comp, "internal", "benchmark", "data"))
	must.Must(err)

	resultsDir := filepath.Join(repoDir, comp, "internal", "benchmark", "results")
	must.Must(os.MkdirAll(resultsDir, 0755))
	absResultsDir, err := filepath.Abs(resultsDir)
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
		"-v", absResultsDir+":/bench/metrics",
		tag, scenario, "flowz", "/data/dataset.txt",
	).WithDir(repoDir)).MustWait()

	// 2. Run PySpark container
	r.Push(r.Command("id:bench-pyspark:"+comp,
		"docker", "run", "--rm",
		"--cpus=4.0",
		"--memory=4g",
		"--memory-swap=4g",
		"-v", absDataDir+":/data:ro",
		"-v", absResultsDir+":/bench/metrics",
		tag, scenario, "pyspark", "/data/dataset.txt",
	).WithDir(repoDir)).MustWait()

	// 3. Render final comparison banner
	renderFinalComparison(absResultsDir, scenario)
}

type scenarioEngineMetrics struct {
	ComputeDurationMS  int64  `json:"compute_duration_ms"`
	ComputeDurationStr string `json:"compute_duration_str"`
	ItemsCount         int    `json:"items_count"`
}

func readMetricsJSON(path string) scenarioEngineMetrics {
	var m scenarioEngineMetrics
	raw, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	_ = json.Unmarshal(raw, &m)
	return m
}

func readNumberFile(path string) int64 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	val, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0
	}
	return val
}

func renderFinalComparison(resultsDir, scenario string) {
	flowzJSON := filepath.Join(resultsDir, scenario+"_flowz.json")
	pysparkJSON := filepath.Join(resultsDir, scenario+"_pyspark.json")
	flowzMetrics := readMetricsJSON(flowzJSON)
	pysparkMetrics := readMetricsJSON(pysparkJSON)

	flowzWallMS := readNumberFile(filepath.Join(resultsDir, scenario+"_flowz_wall_ms.txt"))
	pysparkWallMS := readNumberFile(filepath.Join(resultsDir, scenario+"_pyspark_wall_ms.txt"))

	flowzPeakMB := readNumberFile(filepath.Join(resultsDir, scenario+"_flowz_peak_mb.txt"))
	pysparkPeakMB := readNumberFile(filepath.Join(resultsDir, scenario+"_pyspark_peak_mb.txt"))

	// Verify output parity
	flowzTSV, _ := os.ReadFile(filepath.Join(resultsDir, scenario+"_flowz.tsv"))
	pysparkTSV, _ := os.ReadFile(filepath.Join(resultsDir, scenario+"_pyspark.tsv"))
	outputParity := "N/A"
	if len(flowzTSV) > 0 && len(pysparkTSV) > 0 {
		if bytes.Equal(flowzTSV, pysparkTSV) {
			outputParity = "Verified 100% Identical"
		} else {
			outputParity = "Mismatch Detected"
		}
	}

	// Calculate speedup ratios
	computeAdvantage := "N/A"
	if flowzMetrics.ComputeDurationMS > 0 && pysparkMetrics.ComputeDurationMS > 0 {
		ratio := float64(pysparkMetrics.ComputeDurationMS) / float64(flowzMetrics.ComputeDurationMS)
		computeAdvantage = fmt.Sprintf("flowz is %.1fx faster", ratio)
	}

	wallAdvantage := "N/A"
	if flowzWallMS > 0 && pysparkWallMS > 0 {
		ratio := float64(pysparkWallMS) / float64(flowzWallMS)
		wallAdvantage = fmt.Sprintf("flowz is %.1fx faster", ratio)
	}

	memAdvantage := "N/A"
	if flowzPeakMB > 0 && pysparkPeakMB > 0 {
		ratio := float64(pysparkPeakMB) / float64(flowzPeakMB)
		memAdvantage = fmt.Sprintf("flowz uses %.1fx less RAM", ratio)
	}

	flowzComputeStr := fmt.Sprintf("%.2f s", float64(flowzMetrics.ComputeDurationMS)/1000)
	pysparkComputeStr := fmt.Sprintf("%.2f s", float64(pysparkMetrics.ComputeDurationMS)/1000)
	flowzWallStr := fmt.Sprintf("%.2f s", float64(flowzWallMS)/1000)
	pysparkWallStr := fmt.Sprintf("%.2f s", float64(pysparkWallMS)/1000)
	flowzMemStr := fmt.Sprintf("%d MB", flowzPeakMB)
	pysparkMemStr := fmt.Sprintf("%d MB", pysparkPeakMB)

	fmt.Println()
	fmt.Println("====================================================================================================")
	fmt.Println("                                   FINAL BENCHMARK COMPARISON                                       ")
	fmt.Println("====================================================================================================")
	fmt.Printf("Scenario: %s | Hardware Constraints: 4.0 CPUs, 4.0 GB RAM (Swap Disabled)\n", scenario)
	fmt.Println("----------------------------------------------------------------------------------------------------")
	fmt.Printf("%-28s %-22s %-26s %-20s\n", "Metric", "flowz (Go)", "PySpark (3.5.1 / Java 17)", "Advantage")
	fmt.Println("----------------------------------------------------------------------------------------------------")
	fmt.Printf("%-28s %-22s %-26s %-20s\n", "In-Pipeline Compute Time", flowzComputeStr, pysparkComputeStr, computeAdvantage)
	fmt.Printf("%-28s %-22s %-26s %-20s\n", "Container Wall-Clock", flowzWallStr, pysparkWallStr, wallAdvantage)
	fmt.Printf("%-28s %-22s %-26s %-20s\n", "cgroups v2 Peak Memory", flowzMemStr, pysparkMemStr, memAdvantage)
	fmt.Printf("%-28s %-22s %-26s %-20s\n", "Output Parity", "Top-100 Match", "Top-100 Match", outputParity)
	fmt.Println("====================================================================================================")
	fmt.Println()
}
