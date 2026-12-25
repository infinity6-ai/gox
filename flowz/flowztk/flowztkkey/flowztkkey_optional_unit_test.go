package flowztkkey_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/constraintz/optionalz"
	"github.com/infinity6-ai/gox/flowz/adapter/sliceflowz"
	"github.com/infinity6-ai/gox/flowz/flowz"
	"github.com/infinity6-ai/gox/flowz/flowztk/flowztkkey"
	"github.com/stretchr/testify/require"
)

func TestUnitKeyByOptional(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	in := sliceflowz.NewPipe([]int{1, 2, 3, 4, 5}, 2)
	keyed := flowztkkey.KeyByOptional(in, func(v int) optionalz.Optional[string] {
		if v%2 == 0 {
			return optionalz.Present(strconv.Itoa(v))
		}
		return optionalz.Empty[string]()
	})

	var splits [5]flowz.Split[flowztkkey.KV[string, int]]
	n, err := keyed.ReadSplits(ctx, splits[:])
	require.NoError(t, err)

	var all []flowztkkey.KV[string, int]
	for i := 0; i < n; i++ {
		sp := splits[i]
		defer sp.Close()

		buf := make([]flowztkkey.KV[string, int], 10)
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

	require.Equal(t, 2, len(all))
	require.Equal(t, "2", all[0].Key)
	require.Equal(t, 2, all[0].Value)
	require.Equal(t, "4", all[1].Key)
	require.Equal(t, 4, all[1].Value)
}
