package logzhttp

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/infinity6-ai/gox/commonz/logz"
	"github.com/infinity6-ai/gox/commonz/logz/tracerz"
)

type tlogger logz.Type

var logger = logz.Create(tlogger(true))

// Options configures the logzhttp Transport.
type Options struct {
	// Logger specifies a custom logz.Logger. If nil, the default package logger is used.
	Logger logz.Logger

	// Op specifies the operation name for log entries. Defaults to "http.client".
	Op string

	// LogErrorOnStatus specifies whether responses with status code >= 400 are logged at ERROR level.
	// Defaults to false (logged at INFO level unless a transport/network error occurs).
	LogErrorOnStatus bool

	// DisableTracing specifies whether to disable OpenTelemetry trace span and header injection.
	DisableTracing bool

	// Params optionally augments or modifies the logged parameters map.
	Params func(req *http.Request, resp *http.Response, duration time.Duration) map[string]any
}

func (o *Options) fix() {
	if o.Logger == nil {
		o.Logger = logger
	}
	if o.Op == "" {
		o.Op = "http.client"
	}
}

// Transport implements http.RoundTripper with structured logging and OpenTelemetry tracing.
type Transport struct {
	Base http.RoundTripper
	opts Options
}

// NewTransport wraps a base http.RoundTripper with logging and tracing.
// If base is nil, it falls back to http.DefaultTransport.
func NewTransport(base http.RoundTripper, opts ...Options) *Transport {
	var opt Options
	if len(opts) > 0 {
		opt = opts[0]
	}
	opt.fix()

	if base == nil {
		base = http.DefaultTransport
	}

	return &Transport{
		Base: base,
		opts: opt,
	}
}

// NewClient returns an *http.Client configured with logzhttp Transport.
// If base is nil, it falls back to http.DefaultTransport.
func NewClient(base http.RoundTripper, opts ...Options) *http.Client {
	return &http.Client{
		Transport: NewTransport(base, opts...),
	}
}

// RoundTrip executes a single HTTP transaction while capturing metrics, tracing, and structured logs.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req == nil {
		return nil, fmt.Errorf("logzhttp: request is nil")
	}
	if req.URL == nil {
		return nil, fmt.Errorf("logzhttp: request URL is nil")
	}

	ctx := req.Context()
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	urlStr := req.URL.String()
	host := req.URL.Host
	if req.Host != "" {
		host = req.Host
	}

	var spanCloser io.Closer
	if !t.opts.DisableTracing {
		var spanCtx context.Context
		spanCtx, spanCloser = tracerz.Span(ctx, "http.client", method, host, req.URL.Path)
		defer spanCloser.Close()

		tracerz.AttrString(spanCtx, "http.method", method)
		tracerz.AttrString(spanCtx, "http.url", urlStr)
		if host != "" {
			tracerz.AttrString(spanCtx, "http.host", host)
		}

		req = req.Clone(spanCtx)
		tracerz.Inject(spanCtx, req.Header)
		ctx = spanCtx
	}

	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	if base == t {
		panic("logzhttp: Transport cannot wrap itself as Base")
	}

	start := time.Now()
	resp, roundTripErr := base.RoundTrip(req)
	duration := time.Since(start)

	params := map[string]any{
		"http.method":      method,
		"http.url":         urlStr,
		"http.host":        host,
		"http.duration":    duration.String(),
		"http.duration_ms": duration.Milliseconds(),
	}

	if req.ContentLength > 0 {
		params["http.req.content_length"] = req.ContentLength
	}

	reqId := req.Header.Get("X-Request-Id")
	if reqId == "" {
		reqId = req.Header.Get("X-Correlation-Id")
	}
	if reqId != "" {
		params["http.req_id"] = reqId
		if !t.opts.DisableTracing {
			tracerz.AttrString(ctx, "req.id", reqId)
		}
	}

	if resp != nil {
		params["http.status_code"] = resp.StatusCode
		if resp.ContentLength >= 0 {
			params["http.resp.content_length"] = resp.ContentLength
		}
		if !t.opts.DisableTracing {
			tracerz.AttrInt(ctx, "http.status_code", resp.StatusCode)
			if resp.StatusCode >= 400 {
				tracerz.Error(ctx, fmt.Sprintf("HTTP %d", resp.StatusCode))
			} else {
				tracerz.Ok(ctx, fmt.Sprintf("%d", resp.StatusCode))
			}
		}
	}

	if t.opts.Params != nil {
		extra := t.opts.Params(req, resp, duration)
		for k, v := range extra {
			params[k] = v
		}
	}

	if roundTripErr != nil {
		if !t.opts.DisableTracing {
			tracerz.Error(ctx, roundTripErr.Error())
		}
		t.opts.Logger.Error(ctx, t.opts.Op, params, roundTripErr)
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, fmt.Errorf("logzhttp: request execution failed: %w", roundTripErr)
	}

	if t.opts.LogErrorOnStatus && resp != nil && resp.StatusCode >= 400 {
		t.opts.Logger.Error(ctx, t.opts.Op, params, fmt.Errorf("HTTP %d", resp.StatusCode))
	} else {
		t.opts.Logger.Info(ctx, t.opts.Op, params)
	}

	return resp, nil
}
