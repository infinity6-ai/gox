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

type sampleUser struct {
	ID   int
	Name string
}

func TestUnitElementCodecs(t *testing.T) {
	type testScenario struct {
		name string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		// 1. BytesCodec
		bytesCodec := DefaultCodec[[]byte]()
		inputBytes := []byte("hello world")
		encodedBytes, err := bytesCodec.Encode(inputBytes, nil)
		require.NoError(t, err)
		decodedBytes, err := bytesCodec.Decode(encodedBytes)
		require.NoError(t, err)
		require.Equal(t, inputBytes, decodedBytes)
		require.Equal(t, 11, bytesCodec.Size(inputBytes))

		// 2. StringCodec
		stringCodec := DefaultCodec[string]()
		inputStr := "flowz stream"
		encodedStr, err := stringCodec.Encode(inputStr, nil)
		require.NoError(t, err)
		decodedStr, err := stringCodec.Decode(encodedStr)
		require.NoError(t, err)
		require.Equal(t, inputStr, decodedStr)
		require.Equal(t, 12, stringCodec.Size(inputStr))

		// 3. GobCodec with struct
		userCodec := DefaultCodec[sampleUser]()
		inputUser := sampleUser{ID: 42, Name: "Alice"}
		encodedUser, err := userCodec.Encode(inputUser, nil)
		require.NoError(t, err)
		require.NotEmpty(t, encodedUser)
		decodedUser, err := userCodec.Decode(encodedUser)
		require.NoError(t, err)
		require.Equal(t, inputUser, decodedUser)

		// 4. GobCodec invalid payload decode error
		_, decodeErr := userCodec.Decode([]byte("corrupt-gob-stream"))
		require.Error(t, decodeErr)
	}

	t.Run("round_trip_serialization_across_all_codecs", func(t *testing.T) {
		check(t, testScenario{
			name: "All codecs round trip",
		})
	})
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
