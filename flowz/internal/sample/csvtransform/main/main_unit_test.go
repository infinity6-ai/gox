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
	cmd := Prepare(ctx, PrepareOptions{
		Out: &outBuf,
	})

	err := cmd.ExecuteContext(ctx)
	require.NoError(t, err)

	out := outBuf.String()
	require.Contains(t, out, "=== 1. Generating Raw CSV Files")
	require.Contains(t, out, "raw_00000.csv")
	require.Contains(t, out, "=== 2. Transforming & Writing Back Compressed")
	require.Contains(t, out, "ALICE")
	require.Contains(t, out, "=== Sample Completed Successfully ===")
}
