package logzhttp

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/infinity6-ai/gox/commonz/logz"
	"github.com/infinity6-ai/gox/commonz/logz/logzspec"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestUnitLogzhttpConstructors(t *testing.T) {
	type testScenario struct {
		base         http.RoundTripper
		wantBaseType string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tr := NewTransport(s.base)
		require.NotNil(t, tr)
		require.NotNil(t, tr.Base)

		client := NewClient(s.base)
		require.NotNil(t, client)
		require.IsType(t, &Transport{}, client.Transport)
	}

	t.Run("NewTransport with nil base defaults to http.DefaultTransport", func(t *testing.T) {
		check(t, testScenario{
			base: nil,
		})
	})

	t.Run("NewTransport with custom base wraps provided transport", func(t *testing.T) {
		custom := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return nil, nil
		})
		check(t, testScenario{
			base: custom,
		})
	})

	t.Run("Self-wrapping transport panics during RoundTrip", func(t *testing.T) {
		tr := &Transport{}
		tr.Base = tr
		req, err := http.NewRequest("GET", "http://example.com", nil)
		require.NoError(t, err)

		require.Panics(t, func() {
			_, _ = tr.RoundTrip(req)
		})
	})
}

func TestUnitLogzhttpRoundTrip(t *testing.T) {
	type testScenario struct {
		method         string
		reqBody        string
		reqHeaders     http.Header
		serverStatus   int
		serverBody     string
		opts           Options
		wantErrSubstr  string
		wantLogLevel   logzspec.Level
		wantOp         string
		wantParamKeys  []string
		wantParamMatch map[string]string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(s.serverStatus)
			_, _ = w.Write([]byte(s.serverBody))
		}))
		defer server.Close()

		testLogger := logz.Create(tlogger(true))
		collector := testLogger.(logz.Collector).Collector()

		s.opts.Logger = testLogger
		tr := NewTransport(http.DefaultTransport, s.opts)

		var bodyReader io.Reader
		if s.reqBody != "" {
			bodyReader = strings.NewReader(s.reqBody)
		}

		req, err := http.NewRequest(s.method, server.URL, bodyReader)
		require.NoError(t, err)

		if s.reqHeaders != nil {
			for k, values := range s.reqHeaders {
				for _, v := range values {
					req.Header.Add(k, v)
				}
			}
		}

		resp, err := tr.RoundTrip(req)
		if s.wantErrSubstr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErrSubstr)
			return
		}

		require.NoError(t, err)
		require.NotNil(t, resp)
		_ = resp.Body.Close()

		entries := collector()
		require.Len(t, entries, 1, "expected exactly one log entry")

		entry := entries[0]
		require.Equal(t, s.wantLogLevel, entry.Level)
		require.Equal(t, s.wantOp, entry.Operation)

		for _, k := range s.wantParamKeys {
			require.Contains(t, entry.Params, k)
		}

		for k, expectedVal := range s.wantParamMatch {
			require.Equal(t, expectedVal, entry.Params[k])
		}
	}

	t.Run("Standard GET 200 OK request logs at INFO with expected attributes", func(t *testing.T) {
		check(t, testScenario{
			method:       http.MethodGet,
			serverStatus: http.StatusOK,
			serverBody:   "hello world",
			wantLogLevel: logzspec.INFO,
			wantOp:       "http.client",
			wantParamKeys: []string{
				"http.method",
				"http.url",
				"http.host",
				"http.duration",
				"http.duration_ms",
				"http.status_code",
			},
			wantParamMatch: map[string]string{
				"http.method":      `"GET"`,
				"http.status_code": "200",
			},
		})
	})

	t.Run("POST request with body logs req content length and X-Request-Id", func(t *testing.T) {
		check(t, testScenario{
			method:       http.MethodPost,
			reqBody:      "request payload data",
			serverStatus: http.StatusCreated,
			serverBody:   `{"status":"created"}`,
			reqHeaders: http.Header{
				"X-Request-Id": []string{"req-xyz-123"},
			},
			wantLogLevel: logzspec.INFO,
			wantOp:       "http.client",
			wantParamKeys: []string{
				"http.req.content_length",
				"http.req_id",
			},
			wantParamMatch: map[string]string{
				"http.method":      `"POST"`,
				"http.status_code": "201",
				"http.req_id":      `"req-xyz-123"`,
			},
		})
	})

	t.Run("Custom Op and custom Params hook populate extra metadata", func(t *testing.T) {
		check(t, testScenario{
			method:       http.MethodGet,
			serverStatus: http.StatusOK,
			serverBody:   "ok",
			opts: Options{
				Op: "custom.http.call",
				Params: func(req *http.Request, resp *http.Response, duration time.Duration) map[string]any {
					return map[string]any{
						"custom.tag": "audit-test",
					}
				},
			},
			wantLogLevel: logzspec.INFO,
			wantOp:       "custom.http.call",
			wantParamMatch: map[string]string{
				"custom.tag": `"audit-test"`,
			},
		})
	})

	t.Run("404 Not Found with default options logs at INFO level", func(t *testing.T) {
		check(t, testScenario{
			method:       http.MethodGet,
			serverStatus: http.StatusNotFound,
			serverBody:   "not found",
			wantLogLevel: logzspec.INFO,
			wantOp:       "http.client",
			wantParamMatch: map[string]string{
				"http.status_code": "404",
			},
		})
	})

	t.Run("500 Server Error with LogErrorOnStatus logs at ERROR level", func(t *testing.T) {
		check(t, testScenario{
			method:       http.MethodGet,
			serverStatus: http.StatusInternalServerError,
			serverBody:   "internal error",
			opts: Options{
				LogErrorOnStatus: true,
			},
			wantLogLevel: logzspec.ERROR,
			wantOp:       "http.client",
			wantParamMatch: map[string]string{
				"http.status_code": "500",
			},
		})
	})
}

func TestUnitLogzhttpErrors(t *testing.T) {
	type testScenario struct {
		req           *http.Request
		base          http.RoundTripper
		wantErrSubstr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		testLogger := logz.Create(tlogger(true))
		collector := testLogger.(logz.Collector).Collector()

		tr := NewTransport(s.base, Options{
			Logger: testLogger,
		})

		resp, err := tr.RoundTrip(s.req)
		require.Error(t, err)
		require.Nil(t, resp)
		require.Contains(t, err.Error(), s.wantErrSubstr)

		if s.req != nil && s.req.URL != nil {
			entries := collector()
			require.Len(t, entries, 1)
			require.Equal(t, logzspec.ERROR, entries[0].Level)
		}
	}

	t.Run("Nil request returns error", func(t *testing.T) {
		check(t, testScenario{
			req:           nil,
			wantErrSubstr: "logzhttp: request is nil",
		})
	})

	t.Run("Nil request URL returns error", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://example.com", nil)
		req.URL = nil
		check(t, testScenario{
			req:           req,
			wantErrSubstr: "logzhttp: request URL is nil",
		})
	})

	t.Run("Downstream transport failure logs ERROR and wraps error", func(t *testing.T) {
		failingTransport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
			return nil, errors.New("connection reset by peer")
		})

		req, err := http.NewRequest("GET", "http://example.com/test", nil)
		require.NoError(t, err)

		check(t, testScenario{
			req:           req,
			base:          failingTransport,
			wantErrSubstr: "logzhttp: request execution failed: connection reset by peer",
		})
	})
}

func TestUnitLogzhttpTracing(t *testing.T) {
	type testScenario struct {
		disableTracing bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var receivedHeader http.Header
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			receivedHeader = r.Header.Clone()
			w.WriteHeader(http.StatusOK)
		}))
		defer server.Close()

		tr := NewTransport(http.DefaultTransport, Options{
			DisableTracing: s.disableTracing,
		})

		req, err := http.NewRequest("GET", server.URL, nil)
		require.NoError(t, err)

		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		_ = resp.Body.Close()

		require.NotNil(t, receivedHeader)
	}

	t.Run("Tracing enabled executes cleanly", func(t *testing.T) {
		check(t, testScenario{
			disableTracing: false,
		})
	})

	t.Run("Tracing disabled executes cleanly", func(t *testing.T) {
		check(t, testScenario{
			disableTracing: true,
		})
	})
}

func TestUnitLogzhttpGlobalReplacement(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("global client response"))
	}))
	defer server.Close()

	testLogger := logz.Create(tlogger(true))
	collector := testLogger.(logz.Collector).Collector()

	originalTransport := http.DefaultTransport
	defer func() {
		http.DefaultTransport = originalTransport
	}()

	http.DefaultTransport = NewTransport(originalTransport, Options{
		Logger: testLogger,
		Op:     "global.http.get",
	})

	resp, err := http.Get(server.URL)
	require.NoError(t, err)
	require.NotNil(t, resp)
	_ = resp.Body.Close()

	entries := collector()
	require.Len(t, entries, 1)
	require.Equal(t, "global.http.get", entries[0].Operation)
	require.Equal(t, "200", entries[0].Params["http.status_code"])
}
