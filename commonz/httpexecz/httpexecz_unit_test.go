package httpexecz

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestUnitHttpexeczBuildArgs(t *testing.T) {
	type testScenario struct {
		name          string
		method        string
		url           string
		hasBody       bool
		headers       http.Header
		host          string
		reqClose      bool
		opts          Options
		inPayloadPath string
		tracePath     string
		strategy      Strategy
		wantArgs      []string
		wantSubstr    []string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		req, err := http.NewRequest(s.method, s.url, nil)
		require.NoError(t, err)
		if s.headers != nil {
			req.Header = s.headers
		}
		if s.host != "" {
			req.Host = s.host
		}
		req.Close = s.reqClose

		tr := NewTransport(s.opts)
		args, err := tr.buildArgs(req, s.hasBody, s.inPayloadPath, s.tracePath, s.strategy)
		require.NoError(t, err)

		if len(s.wantArgs) > 0 {
			require.Equal(t, s.wantArgs, args)
		}
		for _, sub := range s.wantSubstr {
			require.Contains(t, args, sub)
		}
	}

	t.Run("Default GET request args", func(t *testing.T) {
		check(t, testScenario{
			method:   "GET",
			url:      "http://example.com/api",
			hasBody:  false,
			wantArgs: []string{"-s", "--raw", "--http1.1", "-i", "http://example.com/api"},
		})
	})

	t.Run("GET with body explicitly adds -X GET to prevent curl default POST", func(t *testing.T) {
		check(t, testScenario{
			method:   "GET",
			url:      "http://example.com/api",
			hasBody:  true,
			wantArgs: []string{"-s", "--raw", "--http1.1", "-i", "-X", "GET", "--data-binary", "@-", "http://example.com/api"},
		})
	})

	t.Run("HEAD request args use -I without -i or -X", func(t *testing.T) {
		check(t, testScenario{
			method:   "HEAD",
			url:      "http://example.com/api",
			hasBody:  false,
			wantArgs: []string{"-s", "--raw", "--http1.1", "-I", "http://example.com/api"},
		})
	})

	t.Run("POST request with body", func(t *testing.T) {
		check(t, testScenario{
			method:   "POST",
			url:      "http://example.com/api",
			hasBody:  true,
			wantArgs: []string{"-s", "--raw", "--http1.1", "-i", "-X", "POST", "--data-binary", "@-", "http://example.com/api"},
		})
	})

	t.Run("POST request without body adds Content-Length: 0", func(t *testing.T) {
		check(t, testScenario{
			method:   "POST",
			url:      "http://example.com/api",
			hasBody:  false,
			wantArgs: []string{"-s", "--raw", "--http1.1", "-i", "-X", "POST", "-H", "Content-Length: 0", "http://example.com/api"},
		})
	})

	t.Run("PUT request without body adds Content-Length: 0", func(t *testing.T) {
		check(t, testScenario{
			method:   "PUT",
			url:      "http://example.com/api",
			hasBody:  false,
			wantArgs: []string{"-s", "--raw", "--http1.1", "-i", "-X", "PUT", "-H", "Content-Length: 0", "http://example.com/api"},
		})
	})

	t.Run("Disk strategy with payload file uses file path in --data-binary", func(t *testing.T) {
		check(t, testScenario{
			method:        "POST",
			url:           "http://example.com/api",
			hasBody:       true,
			strategy:      StrategyDisk,
			inPayloadPath: "/tmp/dump.in.payload",
			wantArgs:      []string{"-s", "--raw", "--http1.1", "-i", "-X", "POST", "--data-binary", "@/tmp/dump.in.payload", "http://example.com/api"},
		})
	})

	t.Run("Empty header value formats as trailing semicolon", func(t *testing.T) {
		check(t, testScenario{
			method:  "GET",
			url:     "http://example.com/api",
			hasBody: false,
			headers: http.Header{
				"X-Empty-Header": []string{""},
			},
			wantSubstr: []string{"-H", "X-Empty-Header;"},
		})
	})

	t.Run("Disable HTTP11 omits flag", func(t *testing.T) {
		check(t, testScenario{
			method:   "GET",
			url:      "http://example.com/api",
			hasBody:  false,
			opts:     Options{DisableHTTP11: true},
			wantArgs: []string{"-s", "--raw", "-i", "http://example.com/api"},
		})
	})

	t.Run("Custom headers and Host", func(t *testing.T) {
		check(t, testScenario{
			method:  "GET",
			url:     "http://example.com/api",
			hasBody: false,
			host:    "custom.host.com",
			headers: http.Header{
				"X-Custom": []string{"value1"},
				"Accept":   []string{"application/json"},
			},
			wantSubstr: []string{
				"-H", "Host: custom.host.com",
				"-H", "Accept: application/json",
				"-H", "X-Custom: value1",
			},
		})
	})

	t.Run("Connection close header added when req.Close is true", func(t *testing.T) {
		check(t, testScenario{
			method:     "GET",
			url:        "http://example.com/api",
			hasBody:    false,
			reqClose:   true,
			wantSubstr: []string{"-H", "Connection: close"},
		})
	})
}

func TestUnitHttpexeczMethods(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Received-Method", r.Method)
		w.Header().Set("X-Received-Header", r.Header.Get("X-Test-Header"))
		if r.Body != nil {
			bodyBytes, err := io.ReadAll(r.Body)
			if err == nil && len(bodyBytes) > 0 {
				w.Header().Set("X-Received-Body-Len", fmt.Sprintf("%d", len(bodyBytes)))
				_, _ = w.Write(bodyBytes)
				return
			}
		}
		_, _ = w.Write([]byte("ok"))
	}))
	defer ts.Close()

	type testScenario struct {
		method       string
		body         string
		header       string
		strategy     Strategy
		wantStatus   int
		wantBody     string
		wantMethod   string
		wantHeader   string
		wantBodyLen  string
		isHeadMethod bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		var bodyReader io.Reader
		if s.body != "" {
			bodyReader = strings.NewReader(s.body)
		}

		req, err := http.NewRequest(s.method, ts.URL, bodyReader)
		require.NoError(t, err)
		if s.header != "" {
			req.Header.Set("X-Test-Header", s.header)
		}

		tr := NewTransport(Options{
			Strategy: s.strategy,
		})
		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, s.wantStatus, resp.StatusCode)
		require.Equal(t, s.wantMethod, resp.Header.Get("X-Received-Method"))
		if s.wantHeader != "" {
			require.Equal(t, s.wantHeader, resp.Header.Get("X-Received-Header"))
		}
		if s.wantBodyLen != "" {
			require.Equal(t, s.wantBodyLen, resp.Header.Get("X-Received-Body-Len"))
		}

		respBody, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		if s.isHeadMethod {
			require.Empty(t, respBody)
		} else {
			require.Equal(t, s.wantBody, string(respBody))
		}
	}

	t.Run("GET method in memory", func(t *testing.T) {
		check(t, testScenario{
			method:     "GET",
			header:     "my-get-token",
			strategy:   StrategyMemory,
			wantStatus: http.StatusOK,
			wantBody:   "ok",
			wantMethod: "GET",
			wantHeader: "my-get-token",
		})
	})

	t.Run("GET method with body preserves GET method and transmits body", func(t *testing.T) {
		check(t, testScenario{
			method:      "GET",
			body:        `{"query":"search term"}`,
			strategy:    StrategyMemory,
			wantStatus:  http.StatusOK,
			wantBody:    `{"query":"search term"}`,
			wantMethod:  "GET",
			wantBodyLen: fmt.Sprintf("%d", len(`{"query":"search term"}`)),
		})
	})

	t.Run("HEAD method", func(t *testing.T) {
		check(t, testScenario{
			method:       "HEAD",
			wantStatus:   http.StatusOK,
			wantMethod:   "HEAD",
			isHeadMethod: true,
		})
	})

	t.Run("POST method with body", func(t *testing.T) {
		check(t, testScenario{
			method:      "POST",
			body:        `{"message":"hello"}`,
			wantStatus:  http.StatusOK,
			wantBody:    `{"message":"hello"}`,
			wantMethod:  "POST",
			wantBodyLen: fmt.Sprintf("%d", len(`{"message":"hello"}`)),
		})
	})

	t.Run("PUT method with body", func(t *testing.T) {
		check(t, testScenario{
			method:      "PUT",
			body:        "updated content",
			wantStatus:  http.StatusOK,
			wantBody:    "updated content",
			wantMethod:  "PUT",
			wantBodyLen: fmt.Sprintf("%d", len("updated content")),
		})
	})

	t.Run("PATCH method with body", func(t *testing.T) {
		check(t, testScenario{
			method:      "PATCH",
			body:        "partial content",
			wantStatus:  http.StatusOK,
			wantBody:    "partial content",
			wantMethod:  "PATCH",
			wantBodyLen: fmt.Sprintf("%d", len("partial content")),
		})
	})

	t.Run("DELETE method without body", func(t *testing.T) {
		check(t, testScenario{
			method:     "DELETE",
			wantStatus: http.StatusOK,
			wantBody:   "ok",
			wantMethod: "DELETE",
		})
	})
}

func TestUnitHttpexeczStatusCodes(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/created":
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte("created"))
		case "/bad-request":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte("bad request error"))
		case "/not-found":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("not found error"))
		case "/internal-error":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("server error"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer ts.Close()

	type testScenario struct {
		path       string
		wantStatus int
		wantBody   string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		req, err := http.NewRequest("GET", ts.URL+s.path, nil)
		require.NoError(t, err)

		tr := NewTransport(Options{})
		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, s.wantStatus, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, s.wantBody, string(body))
	}

	t.Run("201 Created", func(t *testing.T) {
		check(t, testScenario{
			path:       "/created",
			wantStatus: http.StatusCreated,
			wantBody:   "created",
		})
	})

	t.Run("400 Bad Request", func(t *testing.T) {
		check(t, testScenario{
			path:       "/bad-request",
			wantStatus: http.StatusBadRequest,
			wantBody:   "bad request error",
		})
	})

	t.Run("404 Not Found", func(t *testing.T) {
		check(t, testScenario{
			path:       "/not-found",
			wantStatus: http.StatusNotFound,
			wantBody:   "not found error",
		})
	})

	t.Run("500 Internal Server Error", func(t *testing.T) {
		check(t, testScenario{
			path:       "/internal-error",
			wantStatus: http.StatusInternalServerError,
			wantBody:   "server error",
		})
	})
}

func TestUnitHttpexeczRedirects(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/target", http.StatusFound)
			return
		}
		if r.URL.Path == "/target" {
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("redirected content"))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ts.Close()

	type testScenario struct {
		useClient    bool
		stopRedirect bool
		wantStatus   int
		wantBody     string
		wantLocation string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		if s.useClient {
			client := NewClient(Options{})
			if s.stopRedirect {
				client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
					return http.ErrUseLastResponse
				}
			}
			resp, err := client.Get(ts.URL + "/redirect")
			require.NoError(t, err)
			defer resp.Body.Close()

			require.Equal(t, s.wantStatus, resp.StatusCode)
			body, err := io.ReadAll(resp.Body)
			require.NoError(t, err)

			if s.wantBody != "" {
				require.Equal(t, s.wantBody, string(body))
			}
			if s.wantLocation != "" {
				require.Equal(t, s.wantLocation, resp.Header.Get("Location"))
			}
			return
		}

		req, err := http.NewRequest("GET", ts.URL+"/redirect", nil)
		require.NoError(t, err)

		tr := NewTransport(Options{})
		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, s.wantStatus, resp.StatusCode)
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)

		if s.wantBody != "" {
			require.Equal(t, s.wantBody, string(body))
		}
		if s.wantLocation != "" {
			require.Equal(t, s.wantLocation, resp.Header.Get("Location"))
		}
	}

	t.Run("RoundTrip returns 302 Found directly with Location header", func(t *testing.T) {
		check(t, testScenario{
			useClient:    false,
			wantStatus:   http.StatusFound,
			wantLocation: "/target",
		})
	})

	t.Run("Standard http.Client follows redirect to 200 OK via Go redirect handler", func(t *testing.T) {
		check(t, testScenario{
			useClient:  true,
			wantStatus: http.StatusOK,
			wantBody:   "redirected content",
		})
	})

	t.Run("Client with custom CheckRedirect halts redirect and returns 302", func(t *testing.T) {
		check(t, testScenario{
			useClient:    true,
			stopRedirect: true,
			wantStatus:   http.StatusFound,
			wantLocation: "/target",
		})
	})
}

func TestUnitHttpexeczEarlyClose(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		largeBody := strings.Repeat("A", 100000)
		_, _ = w.Write([]byte(largeBody))
	}))
	defer ts.Close()

	type testScenario struct {
		strategy Strategy
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		opts := Options{
			Strategy: s.strategy,
		}
		if s.strategy == StrategyDisk {
			opts.DumpDir = t.TempDir()
		}

		tr := NewTransport(opts)
		req, err := http.NewRequest("GET", ts.URL, nil)
		require.NoError(t, err)

		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)

		// Read only 10 bytes and close early
		buf := make([]byte, 10)
		n, readErr := io.ReadFull(resp.Body, buf)
		require.NoError(t, readErr)
		require.Equal(t, 10, n)

		// Early close must succeed without errors
		closeErr := resp.Body.Close()
		require.NoError(t, closeErr)
	}

	t.Run("Early close in memory strategy succeeds cleanly", func(t *testing.T) {
		check(t, testScenario{strategy: StrategyMemory})
	})

	t.Run("Early close in disk strategy succeeds cleanly", func(t *testing.T) {
		check(t, testScenario{strategy: StrategyDisk})
	})
}

func TestUnitHttpexeczTimeoutAndCancel(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("delayed response"))
	}))
	defer ts.Close()

	type testScenario struct {
		cancelDirectly bool
		clientTimeout  time.Duration
		wantErrTarget  error
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		ctx := context.Background()
		var cancel context.CancelFunc
		if s.cancelDirectly {
			ctx, cancel = context.WithCancel(ctx)
			defer cancel()
		}

		req, err := http.NewRequestWithContext(ctx, "GET", ts.URL, nil)
		require.NoError(t, err)

		tr := NewTransport(Options{
			Timeout: s.clientTimeout,
		})

		if s.cancelDirectly {
			go func() {
				time.Sleep(20 * time.Millisecond)
				cancel()
			}()
		}

		start := time.Now()
		resp, err := tr.RoundTrip(req)
		elapsed := time.Since(start)

		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}

		require.Error(t, err)
		if s.wantErrTarget != nil {
			require.True(t, errors.Is(err, s.wantErrTarget), "expected error to wrap target context error")
		}
		require.True(t, elapsed < 400*time.Millisecond, "request should have aborted before server finished delay")
	}

	t.Run("Request context cancellation aborts process quickly and wraps context.Canceled", func(t *testing.T) {
		check(t, testScenario{
			cancelDirectly: true,
			wantErrTarget:  context.Canceled,
		})
	})

	t.Run("Transport timeout aborts process quickly and wraps context.DeadlineExceeded", func(t *testing.T) {
		check(t, testScenario{
			clientTimeout: 50 * time.Millisecond,
			wantErrTarget: context.DeadlineExceeded,
		})
	})
}

func TestUnitHttpexeczDiskStrategyAndDumpDir(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Echo-Method", r.Method)
		if r.Body != nil {
			b, err := io.ReadAll(r.Body)
			if err == nil && len(b) > 0 {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(b)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("get response ok"))
	}))
	defer ts.Close()

	type testScenario struct {
		method          string
		payload         string
		dumpTrace       bool
		wantInScript    []string
		wantPayloadFile bool
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		dumpDir := t.TempDir()

		tr := NewTransport(Options{
			DumpDir:   dumpDir,
			DumpTrace: s.dumpTrace,
		})

		var bodyReader io.Reader
		if s.payload != "" {
			bodyReader = strings.NewReader(s.payload)
		}

		req, err := http.NewRequest(s.method, ts.URL+"/v1/resource", bodyReader)
		require.NoError(t, err)
		req.Header.Set("Content-Type", "application/json")

		resp, err := tr.RoundTrip(req)
		require.NoError(t, err)
		defer resp.Body.Close()

		respBody, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		if s.payload != "" {
			require.Equal(t, s.payload, string(respBody))
		} else {
			require.Equal(t, "get response ok", string(respBody))
		}

		// Inspect files generated in dump directory
		entries, err := os.ReadDir(dumpDir)
		require.NoError(t, err)

		var shFileName, inPayloadFileName, outPayloadFileName, logFileName string
		for _, e := range entries {
			name := e.Name()
			if strings.HasSuffix(name, ".sh") {
				shFileName = name
			} else if strings.HasSuffix(name, ".in.payload") {
				inPayloadFileName = name
			} else if strings.HasSuffix(name, ".out.payload") {
				outPayloadFileName = name
			} else if strings.HasSuffix(name, ".log") {
				logFileName = name
			}
		}

		require.NotEmpty(t, shFileName, "expected .sh script to be created")
		require.NotEmpty(t, outPayloadFileName, "expected .out.payload to be created")

		// Verify .sh script content and executable permissions
		shPath := filepath.Join(dumpDir, shFileName)
		info, err := os.Stat(shPath)
		require.NoError(t, err)
		require.Equal(t, os.FileMode(0755), info.Mode().Perm())

		shContent, err := os.ReadFile(shPath)
		require.NoError(t, err)
		for _, sub := range s.wantInScript {
			require.Contains(t, string(shContent), sub)
		}

		// Verify .out.payload contains full HTTP response
		outPath := filepath.Join(dumpDir, outPayloadFileName)
		outContent, err := os.ReadFile(outPath)
		require.NoError(t, err)
		require.Contains(t, string(outContent), "HTTP/1.1 200 OK")
		if s.payload != "" {
			require.Contains(t, string(outContent), s.payload)
		} else {
			require.Contains(t, string(outContent), "get response ok")
		}

		// Verify .in.payload file
		if s.wantPayloadFile {
			require.NotEmpty(t, inPayloadFileName, "expected .in.payload file")
			inPath := filepath.Join(dumpDir, inPayloadFileName)
			inContent, err := os.ReadFile(inPath)
			require.NoError(t, err)
			require.Equal(t, s.payload, string(inContent))
		} else {
			require.Empty(t, inPayloadFileName, "did not expect .in.payload for bodyless request")
		}

		// Verify .log wire trace file
		if s.dumpTrace {
			require.NotEmpty(t, logFileName, "expected .log wire trace file")
		}

		// Empirically execute the generated .sh script to ensure 100% reproduction parity
		cmd := exec.Command("bash", shPath)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "generated script execution failed: %s", string(out))
		if s.payload != "" {
			require.Contains(t, string(out), s.payload)
		} else {
			require.Contains(t, string(out), "get response ok")
		}
	}

	t.Run("GET request in disk mode creates .sh and .out.payload", func(t *testing.T) {
		check(t, testScenario{
			method: "GET",
			wantInScript: []string{
				"#!/bin/bash",
				"set -e",
				"curl \\",
				"-s \\",
				"--raw \\",
				"--http1.1 \\",
				"-i \\",
				"-H 'Content-Type: application/json' \\",
				ts.URL + "/v1/resource",
			},
			wantPayloadFile: false,
		})
	})

	t.Run("POST request with body in disk mode creates .sh, .in.payload, and .out.payload", func(t *testing.T) {
		check(t, testScenario{
			method:    "POST",
			payload:   `{"action":"create_user","id":123}`,
			dumpTrace: true,
			wantInScript: []string{
				"#!/bin/bash",
				"set -e",
				"DIR=\"$(cd \"$(dirname \"${BASH_SOURCE[0]}\")\" && pwd)\"",
				"curl \\",
				"-s \\",
				"--raw \\",
				"--http1.1 \\",
				"-i \\",
				"-X POST \\",
				"-H 'Content-Type: application/json' \\",
				"--data-binary @\"$DIR/",
				ts.URL + "/v1/resource",
			},
			wantPayloadFile: true,
		})
	})
}

func TestUnitHttpexeczNewClient(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("client ok"))
	}))
	defer ts.Close()

	type testScenario struct {
		url      string
		wantBody string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		client := NewClient(Options{})
		resp, err := client.Get(s.url)
		require.NoError(t, err)
		defer resp.Body.Close()

		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, s.wantBody, string(body))
	}

	t.Run("NewClient works transparently with standard http.Client", func(t *testing.T) {
		check(t, testScenario{
			url:      ts.URL,
			wantBody: "client ok",
		})
	})
}

func TestUnitHttpexeczBeforeExec(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Injected", r.Header.Get("X-Injected"))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("hook ok"))
	}))
	defer ts.Close()

	type testScenario struct {
		beforeExec   func(cmd string, args []string) (string, []string, error)
		wantErr      string
		wantInjected string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tr := NewTransport(Options{
			BeforeExec: s.beforeExec,
		})
		req, err := http.NewRequest("GET", ts.URL, nil)
		require.NoError(t, err)

		resp, err := tr.RoundTrip(req)
		if s.wantErr != "" {
			require.Error(t, err)
			require.Contains(t, err.Error(), s.wantErr)
			return
		}

		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, s.wantInjected, resp.Header.Get("X-Injected"))
		body, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, "hook ok", string(body))
	}

	t.Run("BeforeExec injects argument successfully", func(t *testing.T) {
		check(t, testScenario{
			beforeExec: func(cmd string, args []string) (string, []string, error) {
				urlArg := args[len(args)-1]
				newArgs := append(args[:len(args)-1], "-H", "X-Injected: from-hook", urlArg)
				return cmd, newArgs, nil
			},
			wantInjected: "from-hook",
		})
	})

	t.Run("BeforeExec error aborts round-trip", func(t *testing.T) {
		check(t, testScenario{
			beforeExec: func(cmd string, args []string) (string, []string, error) {
				return "", nil, fmt.Errorf("blocked by security policy")
			},
			wantErr: "BeforeExec failed: blocked by security policy",
		})
	})
}

func TestUnitHttpexeczHTTP2StatusLine(t *testing.T) {
	type testScenario struct {
		rawResponse string
		wantProto   string
		wantStatus  int
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		r := bufio.NewReader(strings.NewReader(s.rawResponse))
		norm := normalizeHTTP2StatusLine(r)
		resp, err := http.ReadResponse(norm, nil)
		require.NoError(t, err)
		defer resp.Body.Close()

		require.Equal(t, s.wantProto, resp.Proto)
		require.Equal(t, s.wantStatus, resp.StatusCode)
	}

	t.Run("HTTP/2 without minor version is normalized to HTTP/2.0", func(t *testing.T) {
		check(t, testScenario{
			rawResponse: "HTTP/2 200 OK\r\nContent-Length: 2\r\n\r\nok",
			wantProto:   "HTTP/2.0",
			wantStatus:  http.StatusOK,
		})
	})

	t.Run("HTTP/1.1 remains unchanged", func(t *testing.T) {
		check(t, testScenario{
			rawResponse: "HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok",
			wantProto:   "HTTP/1.1",
			wantStatus:  http.StatusOK,
		})
	})
}

func TestUnitHttpexeczErrors(t *testing.T) {
	type testScenario struct {
		name          string
		req           func() *http.Request
		opts          Options
		wantErrSubstr string
	}

	check := func(t *testing.T, s testScenario) {
		t.Helper()
		tr := NewTransport(s.opts)
		resp, err := tr.RoundTrip(s.req())
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		require.Error(t, err)
		require.Contains(t, err.Error(), s.wantErrSubstr)
	}

	t.Run("Nil request URL returns error", func(t *testing.T) {
		check(t, testScenario{
			req: func() *http.Request {
				return &http.Request{}
			},
			wantErrSubstr: "request URL is nil",
		})
	})

	t.Run("Non-existent binary command returns error", func(t *testing.T) {
		check(t, testScenario{
			req: func() *http.Request {
				r, _ := http.NewRequest("GET", "http://localhost:1", nil)
				return r
			},
			opts:          Options{Command: "non_existent_binary_xyz_123"},
			wantErrSubstr: "httpexecz",
		})
	})

	t.Run("Connection refused returns wrapped error with stderr", func(t *testing.T) {
		check(t, testScenario{
			req: func() *http.Request {
				r, _ := http.NewRequest("GET", "http://127.0.0.1:49151/invalid", nil)
				return r
			},
			opts:          Options{Timeout: 2 * time.Second},
			wantErrSubstr: "httpexecz",
		})
	})
}
