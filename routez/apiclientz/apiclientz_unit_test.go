package apiclientz_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/httpz/httpzclient"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
	"github.com/infinity6-ai/gox/httpz/httpzserver/filters/httpzserverfilters"
	"github.com/infinity6-ai/gox/routez/apiclientz"
	"github.com/infinity6-ai/gox/routez/apiz"
	"github.com/infinity6-ai/gox/routez/routez"
	"github.com/infinity6-ai/gox/schemaz/schemaz"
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
func (mockService) Api() apiz.Api     { return mockApi{} }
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

type mockBodyHeaders struct {
	Etag string
}

type mockBodyPayload struct {
	Message string
}

type mockBodyResp struct {
	Headers *mockBodyHeaders
	Payload *mockBodyPayload
}

type mockBodyApi struct {
	apiz.UnimplementedApi
	Resp *mockBodyResp
}

func (mockBodyApi) ApiSpec() apiz.ApiSpec {
	return apiz.ApiSpec{
		Method: "GET",
		Path:   "/test/conditional",
	}
}

func (m *mockBodyApi) ApiDataRefs() *apiz.DataRefs {
	return &apiz.DataRefs{
		RespHeaders: &schemaz.Schema{
			Object: func(read bool) map[string]*schemaz.Schema {
				if read && m.Resp == nil {
					return nil
				}
				if m.Resp == nil {
					m.Resp = &mockBodyResp{}
				}
				if read && m.Resp.Headers == nil {
					return nil
				}
				if m.Resp.Headers == nil {
					m.Resp.Headers = &mockBodyHeaders{}
				}
				return map[string]*schemaz.Schema{
					"etag": {
						UrlValue: schemaz.ParseStr(&m.Resp.Headers.Etag),
					},
				}
			},
		},
		RespBody: &schemaz.Schema{
			Object: func(read bool) map[string]*schemaz.Schema {
				if read && m.Resp == nil {
					return nil
				}
				if m.Resp == nil {
					m.Resp = &mockBodyResp{}
				}
				if read && m.Resp.Payload == nil {
					return nil
				}
				if m.Resp.Payload == nil {
					m.Resp.Payload = &mockBodyPayload{}
				}
				return map[string]*schemaz.Schema{
					"message": {
						UrlValue: schemaz.ParseStr(&m.Resp.Payload.Message),
					},
				}
			},
		},
	}
}

func TestUnitNotModifiedAndNoContentEmptyBody(t *testing.T) {
	ctx := t.Context()

	type testScenario struct {
		name       string
		statusCode int
		etag       string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.etag != "" {
				w.Header().Set("ETag", s.etag)
			}
			w.WriteHeader(s.statusCode)
		}))
		defer srv.Close()

		c := httpzclient.New(ctx, httpzclient.Options{
			BaseUrl: urlz.MustParse(srv.URL),
		})

		api := &mockBodyApi{}
		status, err := apiclientz.Do(ctx, c, api)
		require.NoError(t, err)
		require.Equal(t, s.statusCode, status)
		if s.etag != "" {
			require.NotNil(t, api.Resp)
			require.NotNil(t, api.Resp.Headers)
			require.Equal(t, s.etag, api.Resp.Headers.Etag)
		}
	}

	t.Run("Status 304 Not Modified skips empty body and populates headers", func(t *testing.T) {
		check(t, testScenario{
			name:       "304 Not Modified",
			statusCode: http.StatusNotModified,
			etag:       `"abc-etag-123"`,
		})
	})

	t.Run("Status 204 No Content skips empty body", func(t *testing.T) {
		check(t, testScenario{
			name:       "204 No Content",
			statusCode: http.StatusNoContent,
		})
	})

	t.Run("Status 205 Reset Content skips empty body", func(t *testing.T) {
		check(t, testScenario{
			name:       "205 Reset Content",
			statusCode: http.StatusResetContent,
		})
	})
}

