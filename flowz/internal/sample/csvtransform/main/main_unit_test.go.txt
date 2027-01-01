package main_test

import (
	"bytes"
	"context"
	"testing"
	"time"

	. "github.com/infinity6-ai/gox/flowz/internal/sample/csvtransform/main"
	"github.com/stretchr/testify/require"
)

func TestUnitMainCsvTransform(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	var outBuf bytes.Buffer
	var errBuf bytes.Buffer
	cmd := Prepare(ctx, PrepareOptions{
		Out: &outBuf,
		Err: &errBuf,
	})
	cmd.SetArgs([]string{"--records", "200", "--batch-size", "50", "--latency", "10us"})

	err := cmd.ExecuteContext(ctx)
	require.NoError(t, err)

	out := outBuf.String()
	require.Contains(t, out, "=== Phase 1: Generating")
	require.Contains(t, out, "=== Phase 2: Streaming Read")
	require.Contains(t, out, "ALICE")
	require.Contains(t, out, "=== Pipeline Completed Successfully ===")

	// Verify gauges were rendered to Err
	errOut := errBuf.String()
	require.Contains(t, errOut, "-- Tasks --")
}
