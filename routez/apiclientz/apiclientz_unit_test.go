package apiclientz_test

import (
	"context"
	"errors"
	"testing"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/httpz/httpzclient"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
	"github.com/infinity6-ai/gox/httpz/httpzserver/filters/httpzserverfilters"
	"github.com/infinity6-ai/gox/routez/apiclientz"
	"github.com/infinity6-ai/gox/routez/apiz"
	"github.com/infinity6-ai/gox/routez/routez"
	"github.com/stretchr/testify/require"
)

type mockApi struct {
	apiz.UnimplementedApi
}

func (mockApi) ApiSpec() apiz.ApiSpec {
	return apiz.ApiSpec{
		Method: "GET",
		Path:   "/test/error",
	}
}

func (mockApi) ApiDataRefs() *apiz.DataRefs {
	return &apiz.DataRefs{}
}

type mockService struct{}

func (mockService) New() apiz.Service { return mockService{} }
func (mockService) Api() apiz.Api       { return mockApi{} }
func (mockService) Handler(ctx context.Context) *apiz.Resp {
	panic(errorz.Detail(400, "ValidationFailed", "my-payload", true, errors.New("my cause")))
}

func TestUnitErrorzHandling(t *testing.T) {
	ctx := t.Context()
	s := httpzserver.New(ctx, httpzserver.Options{})
	defer s.Close()
	httpzserverfilters.Config(s, "test", "v1")
	s.Listen()
	s.Start()

	routez.Register(s, mockService{})

	c := httpzclient.New(ctx, httpzclient.Options{
		BaseUrl: s.Base(),
	})

	status, err := apiclientz.Do(ctx, c, mockApi{})
	require.Error(t, err)
	require.Equal(t, 400, status)

	var se errorz.StructuredError
	require.True(t, errors.As(err, &se))
	require.Equal(t, 400, se.Code())
	require.Equal(t, "ValidationFailed", se.Name())
	require.Equal(t, "my-payload", se.Payload())
	require.Equal(t, true, se.Business())
	require.Equal(t, "my cause", se.Unwrap().Error())
}
