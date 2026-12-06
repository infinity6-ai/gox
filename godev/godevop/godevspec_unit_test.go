package godevop_test

import (
	"context"
	"errors"
	"testing"

	"github.com/infinity6-ai/gox/godev/godevop"
	"github.com/stretchr/testify/require"
)

type dummyOp struct {
	err    error
	called bool
}

func (d *dummyOp) Execute(ctx context.Context) error {
	d.called = true
	return d.err
}

func TestUnitGodevop_Execute(t *testing.T) {
	ctx := context.Background()

	t.Run("Execute success returns operation and nil error", func(t *testing.T) {
		op := &dummyOp{}
		res, err := godevop.Execute(ctx, op)
		require.NoError(t, err)
		require.Equal(t, op, res)
		require.True(t, res.called)
	})

	t.Run("Execute error returns operation and error", func(t *testing.T) {
		expectedErr := errors.New("operation failure")
		op := &dummyOp{err: expectedErr}
		res, err := godevop.Execute(ctx, op)
		require.Error(t, err)
		require.Equal(t, expectedErr, err)
		require.Equal(t, op, res)
		require.True(t, res.called)
	})
}

func TestUnitGodevop_MustExecute(t *testing.T) {
	ctx := context.Background()

	t.Run("MustExecute success returns operation", func(t *testing.T) {
		op := &dummyOp{}
		res := godevop.MustExecute(ctx, op)
		require.Equal(t, op, res)
		require.True(t, res.called)
	})

	t.Run("MustExecute error panics", func(t *testing.T) {
		op := &dummyOp{err: errors.New("boom")}
		require.Panics(t, func() {
			godevop.MustExecute(ctx, op)
		})
	})
}
