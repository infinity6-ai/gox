package element_test

import . "github.com/infinity6-ai/gox/flowz/core/element"

import (
	"testing"

	"github.com/stretchr/testify/require"
)

type customSizedItem struct {
	payload []byte
}

func (c customSizedItem) ByteSize() int {
	return len(c.payload) + 16
}

func TestUnitElementSizeOf(t *testing.T) {
	type testScenario struct {
		name     string
		input    any
		expected int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var size int
		switch v := s.input.(type) {
		case []byte:
			size = SizeOf(v)
		case string:
			size = SizeOf(v)
		case customSizedItem:
			size = SizeOf(v)
		case int64:
			size = SizeOf(v)
		}
		require.Equal(t, s.expected, size)
	}

	t.Run("SizeOf_reports_accurate_footprint", func(t *testing.T) {
		check(t, testScenario{
			name:     "custom Sizer implementer",
			input:    customSizedItem{payload: make([]byte, 20)},
			expected: 36,
		})
		check(t, testScenario{
			name:     "byte slice",
			input:    []byte("12345"),
			expected: 5,
		})
		check(t, testScenario{
			name:     "string",
			input:    "abcdef",
			expected: 6,
		})
		check(t, testScenario{
			name:     "int64 primitive",
			input:    int64(1234567),
			expected: 8,
		})
	})
}
