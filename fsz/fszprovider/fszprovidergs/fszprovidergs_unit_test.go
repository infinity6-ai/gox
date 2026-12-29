package fszprovidergs_test

import (
	"context"
	"testing"

	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/fsz/fsz"
	"github.com/infinity6-ai/gox/fsz/fszprovider/fszprovidergs"
	"github.com/stretchr/testify/require"
	"google.golang.org/api/option"
)

func TestUnitNewProvider(t *testing.T) {
	p := fszprovidergs.New(fszprovidergs.Options{})
	require.NotNil(t, p)

	pWithOpts := fszprovidergs.New(fszprovidergs.Options{
		ClientOptions: []option.ClientOption{option.WithoutAuthentication()},
	})
	require.NotNil(t, pWithOpts)
}

func TestUnitRegister(t *testing.T) {
	fszprovidergs.Register(fszprovidergs.Options{})

	ctx := context.Background()
	u := urlz.MustParse("gs://test-bucket/test-path")

	// Calling Stat on gs:// scheme should not return ErrUnknownScheme because provider is registered
	_, err := fsz.Stat(ctx, u)
	if err != nil {
		require.NotErrorIs(t, err, fsz.ErrUnknownScheme)
	}
}
