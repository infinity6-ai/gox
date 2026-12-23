package httpzserverfilterhead_test

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/infinity6-ai/gox/httpz/httpzrequest"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
	"github.com/infinity6-ai/gox/httpz/httpzserver/filters/httpzserverfilterhead"
	"github.com/stretchr/testify/require"
)

func TestUnitHeadFilter(t *testing.T) {
	type testScenario struct {
		method         string
		path           string
		wantStatus     int
		wantEtag       string
		wantBody       string
		wantHandlerRan bool
		wantMethodSeen string
		wantMethodWas  string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := t.Context()
		srv := httpzserver.New(ctx, httpzserver.Options{LocalAddress: "localhost:0"})
		defer srv.Close()
		srv.Listen()

		srv.AddFilter(httpzserverfilterhead.Filter)

		handlerRan := false
		var methodSeen, methodWas string
		srv.AddHandler(http.MethodGet, "/file", func(ctx context.Context, resp httpzserver.Resp, req *httpzrequest.Req, params map[string]string) {
			handlerRan = true
			methodSeen = req.Method
			methodWas = req.Headers.Get(httpzserverfilterhead.HeaderMethodWas)
			w := resp(http.StatusOK, http.Header{"Etag": {`"v1"`}, "Content-Type": {"application/x-sqlite3"}})
			_, err := w.Write([]byte("file-content"))
			require.NoError(t, err)
		})
		srv.AddHandler(http.MethodPost, "/file", func(ctx context.Context, resp httpzserver.Resp, req *httpzrequest.Req, params map[string]string) {
			handlerRan = true
			methodSeen = req.Method
			methodWas = req.Headers.Get(httpzserverfilterhead.HeaderMethodWas)
			_, _ = resp(http.StatusCreated, nil).Write([]byte("created"))
		})

		srv.Start()

		req, err := http.NewRequest(s.method, srv.Base().MustJoinPathString(s.path).String(), nil)
		require.NoError(t, err)
		req.Header.Set(httpzserverfilterhead.HeaderMethodWas, "spoofed")
		httpResp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer httpResp.Body.Close()
		body, err := io.ReadAll(httpResp.Body)
		require.NoError(t, err)

		require.Equal(t, s.wantStatus, httpResp.StatusCode)
		require.Equal(t, s.wantEtag, httpResp.Header.Get("Etag"))
		require.Equal(t, s.wantBody, string(body))
		require.Equal(t, s.wantHandlerRan, handlerRan)
		require.Equal(t, s.wantMethodSeen, methodSeen)
		require.Equal(t, s.wantMethodWas, methodWas)
	}

	t.Run("HEAD on a GET route answers with the GET status and headers, without body", func(t *testing.T) {
		check(t, testScenario{
			method:         http.MethodHead,
			path:           "/file",
			wantStatus:     http.StatusOK,
			wantEtag:       `"v1"`,
			wantBody:       "",
			wantHandlerRan: true,
			wantMethodSeen: http.MethodGet,
			wantMethodWas:  http.MethodHead,
		})
	})

	t.Run("GET passes through unchanged", func(t *testing.T) {
		check(t, testScenario{
			method:         http.MethodGet,
			path:           "/file",
			wantStatus:     http.StatusOK,
			wantEtag:       `"v1"`,
			wantBody:       "file-content",
			wantHandlerRan: true,
			wantMethodSeen: http.MethodGet,
			wantMethodWas:  "",
		})
	})

	t.Run("POST passes through unchanged and a spoofed method header is removed", func(t *testing.T) {
		check(t, testScenario{
			method:         http.MethodPost,
			path:           "/file",
			wantStatus:     http.StatusCreated,
			wantBody:       "created",
			wantHandlerRan: true,
			wantMethodSeen: http.MethodPost,
			wantMethodWas:  "",
		})
	})

	t.Run("HEAD on a path without a GET route is still 404", func(t *testing.T) {
		check(t, testScenario{
			method:         http.MethodHead,
			path:           "/missing",
			wantStatus:     http.StatusNotFound,
			wantBody:       "",
			wantHandlerRan: false,
		})
	})
}
