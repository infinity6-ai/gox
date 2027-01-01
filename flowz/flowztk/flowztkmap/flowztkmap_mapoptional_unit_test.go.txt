package flowztkmap_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkmap"
	"github.com/stretchr/testify/require"
)

func TestUnitMapOptional(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := sliceflowz.NewPipe([]int{1, 2, 3, 4, 5}, 2)
	mapped := flowztkmap.MapOptional(in, func(v int) optionalz.Optional[string] {
		if v%2 == 0 {
			return optionalz.Present(strconv.Itoa(v * 10))
		}
		return optionalz.Empty[string]()
	})

	var splits [5]flowz.Split[string]
	n, err := mapped.ReadSplits(ctx, splits[:])
	require.NoError(t, err)

	var all []string
	for i := 0; i < n; i++ {
		sp := splits[i]
		defer sp.Close()

		require.False(t, sp.ElementTotal().IsPresent())

		buf := make([]string, 10)
		for {
			cn, cerr := sp.Read(ctx, buf, len(buf))
			if cn > 0 {
				all = append(all, buf[:cn]...)
			}
			if cerr != nil {
				break
			}
		}
	}

	require.Equal(t, []string{"20", "40"}, all)
}
