package fsz_test

import (
	"testing"

	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"
)

func TestUnitNewProvider(t *testing.T) {
	p := fsz.NewProviderGs(fsz.GsOptions{})
	require.NotNil(t, p)

	pWithOpts := fsz.NewProviderGs(fsz.GsOptions{
		ClientOptions: []option.ClientOption{option.WithoutAuthentication()},
	})
	require.NotNil(t, pWithOpts)
}
