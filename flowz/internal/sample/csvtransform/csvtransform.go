// Package csvtransform provides an end-to-end sample data pipeline generating raw CSVs,
// streaming them from storage, transforming each line, and persisting compressed CSVs back to disk.
package csvtransform

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszreadtable"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkfsz/flowztkfszwrite"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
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

// DefaultEmployees returns a sample slice of raw employees partitioned into splits.
func DefaultEmployees() []EmployeeRaw {
	return []EmployeeRaw{
		{ID: 1, Name: "Alice", Department: "Engineering", Salary: 100000},
		{ID: 2, Name: "Bob", Department: "Engineering", Salary: 90000},
		{ID: 3, Name: "Charlie", Department: "Marketing", Salary: 80000},
		{ID: 4, Name: "Dave", Department: "Marketing", Salary: 85000},
	}
}

// GenerateSampleData writes raw employee CSV files into the specified directory.
func GenerateSampleData(ctx context.Context, inputDir string) ([]*fsz.FileStat, error) {
	employees := DefaultEmployees()
	rawPipe := sliceflowz.NewPipe(employees, 2) // 2 splits -> 2 CSV files

	genPipe := flowztkfszwrite.New(rawPipe, flowztkfszwrite.Options[EmployeeRaw]{
		Split: func(ctx context.Context, splitIndex int, tap []EmployeeRaw) (*flowztkfszwrite.File[EmployeeRaw], error) {
			filePath := filepath.Join(inputDir, fmt.Sprintf("raw_%05d.csv", splitIndex))
			return &flowztkfszwrite.File[EmployeeRaw]{
				Url: urlz.MustParse("file://" + filePath),
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, genPipe, scheduler.Options{MaxRoutines: 2})
	if err != nil {
		return nil, fmt.Errorf("generate sample data: %w", err)
	}
	return stats, nil
}

// Transform streams CSV records from inputUrl, transforms each line on the fly,
// and writes compressed .csv.gz files to outputUrl.
func Transform(ctx context.Context, inputUrl, outputUrl *urlz.Url) ([]*fsz.FileStat, error) {
	if inputUrl == nil {
		return nil, fmt.Errorf("input url cannot be nil")
	}
	if outputUrl == nil {
		return nil, fmt.Errorf("output url cannot be nil")
	}

	// 1. Stream read table files
	tableReadPipe := flowztkfszreadtable.Read[EmployeeRaw](inputUrl, flowztkfszreadtable.Options[EmployeeRaw]{
		BatchSize: 10,
	})

	// 2. Transform each record
	transformedPipe := flowztkmap.Map(tableReadPipe, func(el flowztkfszreadtable.Element[EmployeeRaw]) EmployeeProcessed {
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
	outputDir := outputUrl.Path.String()
	writeBackPipe := flowztkfszwrite.New(transformedPipe, flowztkfszwrite.Options[EmployeeProcessed]{
		Split: func(ctx context.Context, splitIndex int, tap []EmployeeProcessed) (*flowztkfszwrite.File[EmployeeProcessed], error) {
			filePath := filepath.Join(outputDir, fmt.Sprintf("processed_%05d.csv.gz", splitIndex))
			return &flowztkfszwrite.File[EmployeeProcessed]{
				Url: urlz.MustParse("file://" + filePath),
			}, nil
		},
	})

	stats, err := flowztkcollect.Collect(ctx, writeBackPipe, scheduler.Options{MaxRoutines: 2})
	if err != nil {
		return nil, fmt.Errorf("transform and write back: %w", err)
	}
	return stats, nil
}

// Run executes the complete generate -> read -> transform -> write-back cycle.
func Run(ctx context.Context, inputDir, outputDir string) ([]*fsz.FileStat, error) {
	if _, err := GenerateSampleData(ctx, inputDir); err != nil {
		return nil, err
	}

	inputUrl := urlz.MustParse("file://" + inputDir)
	outputUrl := urlz.MustParse("file://" + outputDir)
	return Transform(ctx, inputUrl, outputUrl)
}
