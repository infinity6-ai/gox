package clusterframe_test

import . "github.com/infinity6-ai/gox/flowz/internal/clusterframe"

import (
	"bytes"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUnitClusterFrame(t *testing.T) {
	type testScenario struct {
		name     string
		payloads [][]byte
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var buf bytes.Buffer

		for _, p := range s.payloads {
			err := WriteFrame(&buf, p)
			require.NoError(t, err)
		}

		var readBack [][]byte
		for {
			data, err := ReadFrame(&buf)
			if err == io.EOF {
				break
			}
			require.NoError(t, err)
			readBack = append(readBack, data)
		}

		require.Equal(t, s.payloads, readBack)
	}

	t.Run("Scenario_Varied_Byte_Frames", func(t *testing.T) {
		check(t, testScenario{
			name: "writes and reads varied byte frames",
			payloads: [][]byte{
				[]byte("hello"),
				[]byte(""),
				[]byte("streaming framing"),
				bytes.Repeat([]byte{0x42}, 512),
			},
		})
	})
}
