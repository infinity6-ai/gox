// Package csvtransform provides an end-to-end sample data pipeline generating raw CSVs,
// streaming them from storage, transforming each line, and persisting compressed CSVs back to disk.
package csvtransform

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszwrite"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkreconfig"
	"github.com/infinity6-ai/gox/flowz/metric"
	"github.com/infinity6-ai/gox/flowz/monitor/monitorconsole"
	"github.com/infinity6-ai/gox/flowz/observer"
	"github.com/infinity6-ai/gox/flowz/scheduler"
	"github.com/infinity6-ai/gox/fsz/fsz"
)

// EmployeeRaw represents an input employee record.
type EmployeeRaw struct {
	ID         int    `json:"id" csv:"id"`
	Name       string `json:"name" csv:"name"`
	Department string `json:"department" csv:"department"`
	Salary     int    `json:"salary" csv:"salary"`
}

// EmployeeProcessed represents a transformed employee record with calculated bonus.
type EmployeeProcessed struct {
	ID         int    `json:"id" csv:"id"`
	Name       string `json:"name" csv:"name"`
	Department string `json:"department" csv:"department"`
	Salary     int    `json:"salary" csv:"salary"`
	Bonus      int    `json:"bonus" csv:"bonus"`
}

// Options configures the CsvTransform sample execution.
type Options struct {
	// RecordCount specifies the number of raw records to generate. Defaults to 5,000 if <= 0.
	RecordCount int

	// BatchSize specifies the number of records per split file. Defaults to 250 if <= 0.
	BatchSize int

	// Latency adds a simulated per-record computation delay in the transform stage. Defaults to 300µs.
	Latency time.Duration

	// Monitor enables live in-place telemetry saturation gauges on MonitorWriter. Defaults to true.
	Monitor bool

	// MonitorWriter specifies destination for live gauge rendering. Defaults to os.Stderr if nil.
	MonitorWriter io.Writer

	// MonitorInPlace enables ANSI in-place cursor rewinds. Defaults to true.
	MonitorInPlace bool

	// MaxRoutines limits scheduler worker concurrency. Defaults to 4 if <= 0.
	MaxRoutines int
}

// GenerateEmployees creates count synthetic employee records.
func GenerateEmployees(count int) []EmployeeRaw {
	if count <= 0 {
		count = 5000
	}
	departments := []string{"Engineering", "Marketing", "Sales", "Finance", "Legal", "Operations"}
	firstNames := []string{"Alice", "Bob", "Charlie", "Dave", "Eve", "Frank", "Grace", "Heidi", "Ivan", "Judy"}

	items := make([]EmployeeRaw, count)
	for i := 0; i < count; i++ {
		dept := departments[i%len(departments)]
		name := fmt.Sprintf("%s_%d", firstNames[i%len(firstNames)], i+1)
		salary := 60000 + (i%50)*1000
		items[i] = EmployeeRaw{
			ID:         i + 1,
			Name:       name,
			Department: dept,
			Salary:     salary,
		}
	}
	return items
}

// GenerateSampleData writes raw employee CSV files into the specified directory.
func GenerateSampleData(ctx context.Context, inputDir string, opts Options) ([]*fsz.FileStat, error) {
	recordCount := opts.RecordCount
	if recordCount <= 0 {
		recordCount = 5000
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 250
	}
	maxRoutines := opts.MaxRoutines
	if maxRoutines <= 0 {
		maxRoutines = 4
	}

	employees := GenerateEmployees(recordCount)
	rawPipe := sliceflowz.NewPipe(employees, batchSize)

	genPipe := flowztkfszwrite.New(rawPipe, flowztkfszwrite.Options[EmployeeRaw]{
		Name: "csv_generator",
		Split: func(ctx context.Context, splitIndex int, tap []EmployeeRaw) (*flowztkfszwrite.File[EmployeeRaw], error) {
			filePath := filepath.Join(inputDir, fmt.Sprintf("raw_%05d.csv", splitIndex))
			return &flowztkfszwrite.File[EmployeeRaw]{
				Url: urlz.MustParse("file://" + filePath),
			}, nil
		},
	})

	var obs observer.Observer
	if opts.Monitor {
		obs = monitorconsole.New(monitorconsole.Options{
			Writer:        opts.MonitorWriter,
			InPlace:       opts.MonitorInPlace,
			ForceTerminal: opts.MonitorInPlace,
		})
	}

	stats, err := flowztkcollect.Collect(ctx, genPipe, scheduler.Options{
		MaxRoutines: maxRoutines,
		Observer:    obs,
	})
	if err != nil {
		return nil, fmt.Errorf("generate sample data: %w", err)
	}
	return stats, nil
}

// Transform streams CSV records from inputUrl, transforms each line on the fly with simulated latency,
// and writes compressed .csv.gz files to outputUrl with live console telemetry gauges.
func Transform(ctx context.Context, inputUrl, outputUrl *urlz.Url, opts Options) ([]*fsz.FileStat, error) {
	if inputUrl == nil {
		return nil, fmt.Errorf("input url cannot be nil")
	}
	if outputUrl == nil {
		return nil, fmt.Errorf("output url cannot be nil")
	}

	maxRoutines := opts.MaxRoutines
	if maxRoutines <= 0 {
		maxRoutines = 4
	}
	latency := opts.Latency
	if latency <= 0 {
		latency = 300 * time.Microsecond
	}
	batchSize := opts.BatchSize
	if batchSize <= 0 {
		batchSize = 250
	}

	// 1. Stream read table files
	tableReadPipe := flowztkfszreadtable.Read[EmployeeRaw](inputUrl, flowztkfszreadtable.Options[EmployeeRaw]{
		Name:      "csv_reader",
		BatchSize: batchSize,
	})

	// 2. Transform each record with latency
	transformedPipe := flowztkmap.Map(tableReadPipe, func(el flowztkfszreadtable.Element[EmployeeRaw]) EmployeeProcessed {
		if latency > 0 {
			time.Sleep(latency)
		}
		emp := el.Element
		return EmployeeProcessed{
			ID:         emp.ID,
			Name:       strings.ToUpper(emp.Name),
			Department: strings.ToUpper(emp.Department),
			Salary:     emp.Salary,
			Bonus:      emp.Salary / 10,
		}
	})

	// 3. Write back to outputUrl as compressed CSV (.csv.gz)
	reconfigPipe := flowztkreconfig.Reconfig(transformedPipe, flowztkreconfig.Options{
		Metrics: func(snap metric.TelemetrySnapshot) metric.TelemetrySnapshot {
			tot := int64(opts.RecordCount)
			snap.TotalElements = &tot
			return snap
		},
	})

	outputDir := outputUrl.Path.String()
	writeBackPipe := flowztkfszwrite.New(reconfigPipe, flowztkfszwrite.Options[EmployeeProcessed]{
		Name: "csv_gzip_writer",
		Split: func(ctx context.Context, splitIndex int, tap []EmployeeProcessed) (*flowztkfszwrite.File[EmployeeProcessed], error) {
			filePath := filepath.Join(outputDir, fmt.Sprintf("processed_%05d.csv.gz", splitIndex))
			return &flowztkfszwrite.File[EmployeeProcessed]{
				Url: urlz.MustParse("file://" + filePath),
			}, nil
		},
	})

	var obs observer.Observer
	if opts.Monitor {
		obs = monitorconsole.New(monitorconsole.Options{
			Writer:        opts.MonitorWriter,
			InPlace:       opts.MonitorInPlace,
			ForceTerminal: opts.MonitorInPlace,
		})
	}

	stats, err := flowztkcollect.Collect(ctx, writeBackPipe, scheduler.Options{
		MaxRoutines: maxRoutines,
		Observer:    obs,
	})
	if err != nil {
		return nil, fmt.Errorf("transform and write back: %w", err)
	}
	return stats, nil
}

// Run executes the complete generate -> read -> transform -> write-back cycle.
func Run(ctx context.Context, inputDir, outputDir string, opts Options) ([]*fsz.FileStat, error) {
	if _, err := GenerateSampleData(ctx, inputDir, opts); err != nil {
		return nil, err
	}

	inputUrl := urlz.MustParse("file://" + inputDir)
	outputUrl := urlz.MustParse("file://" + outputDir)
	return Transform(ctx, inputUrl, outputUrl, opts)
}
