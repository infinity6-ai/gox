package must_test

import (
	"errors"
	"testing"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/errorz/must"
	"github.com/stretchr/testify/require"
)

func TestUnitMustReturnsValueOnNilError(t *testing.T) {
	val := must.Must("test_value", nil)
	require.Equal(t, "test_value", val)
}

func TestUnitMustPanicsOnError(t *testing.T) {
	err := errors.New("test error")
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		must.Must("test_value", err)
	}()

	require.NotNil(t, recovered)
	se, ok := recovered.(errorz.StructuredError)
	require.True(t, ok)
	require.Equal(t, err, errors.Unwrap(se))
}

func TestUnitCheckReturnsOnNilError(t *testing.T) {
	require.NotPanics(t, func() {
		must.Check(nil)
	})
}

func TestUnitCheckPanicsOnError(t *testing.T) {
	err := errors.New("test error")
	var recovered any
	func() {
		defer func() {
			recovered = recover()
		}()
		must.Check(err)
	}()

	require.NotNil(t, recovered)
	se, ok := recovered.(errorz.StructuredError)
	require.True(t, ok)
	require.Equal(t, err, errors.Unwrap(se))
}
