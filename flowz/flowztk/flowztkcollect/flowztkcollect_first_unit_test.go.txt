package flowztkcollect_test

import (
	"context"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkcollect"
	"github.com/stretchr/testify/require"
)

func TestUnitFirst(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	t.Run("returns first item", func(t *testing.T) {
		in := sliceflowz.NewPipe([]int{42, 100}, 2)
		opt, err := flowztkcollect.First(ctx, in)
		require.NoError(t, err)
		require.True(t, opt.IsPresent())
		require.Equal(t, 42, opt.Must())
	})

	t.Run("returns empty on empty pipe", func(t *testing.T) {
		in := sliceflowz.NewPipe([]int{}, 2)
		opt, err := flowztkcollect.First(ctx, in)
		require.NoError(t, err)
		require.False(t, opt.IsPresent())
	})
}
