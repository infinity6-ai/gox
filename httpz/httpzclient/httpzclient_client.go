// Package httpzclient provides an HTTP client with filter middleware support,
// base URL resolution, and lifecycle error handling.
package httpzclient

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/infinity6-ai/gox/commonz/deferz"
	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/urlz"
	"github.com/infinity6-ai/gox/httpz/httpzrequest"
)

// DefaultCheckRedirect is the default redirect policy function that stops redirect execution
// and causes the client to return the redirect response directly.
func DefaultCheckRedirect(req *http.Request, via []*http.Request) error {
	return http.ErrUseLastResponse
}

var defaultHttpClient = &http.Client{
	Timeout: 120 * time.Second,
	Transport: &http.Transport{
		MaxIdleConns:        100,
		MaxIdleConnsPerHost: 100,
		IdleConnTimeout:     90 * time.Second,
	},
	CheckRedirect: DefaultCheckRedirect,
}

// Options configures a Client instance.
type Options struct {
	// BaseUrl is the default base URL for relative request paths.
	BaseUrl *urlz.Url
	// CheckRedirect optionally specifies the policy for handling redirects.
	// If nil and FollowRedirects is false, redirects are not followed.
	CheckRedirect func(req *http.Request, via []*http.Request) error
	// FollowRedirects specifies whether the client should follow redirects when CheckRedirect is nil.
	// Defaults to false (redirects are not followed).
	FollowRedirects bool
	// GetClient optionally supplies a custom *http.Client for a given context.
	GetClient func(ctx context.Context) *http.Client
}

func (o *Options) fix() {
}

// Client represents an HTTP client capable of dispatching requests through a chain of filters.
type Client struct {
	// Options holds the configuration options for the client.
	Options Options
	filters []Filter
	client  *http.Client
}

// New creates a new Client configured with the given Options.
func New(ctx context.Context, opts Options) *Client {
	opts.fix()
	ret := &Client{
		Options: opts,
		client:  defaultHttpClient,
	}
	if opts.GetClient != nil {
		ret.client = opts.GetClient(ctx)
		if opts.CheckRedirect != nil {
			clientCopy := *ret.client
			clientCopy.CheckRedirect = opts.CheckRedirect
			ret.client = &clientCopy
		} else if !opts.FollowRedirects && ret.client.CheckRedirect == nil {
			clientCopy := *ret.client
			clientCopy.CheckRedirect = DefaultCheckRedirect
			ret.client = &clientCopy
		}
	} else if opts.CheckRedirect != nil || opts.FollowRedirects {
		clientCopy := *defaultHttpClient
		if opts.CheckRedirect != nil {
			clientCopy.CheckRedirect = opts.CheckRedirect
		} else if opts.FollowRedirects {
			clientCopy.CheckRedirect = nil
		}
		ret.client = &clientCopy
	}
	return ret
}

// AddFilter appends a Filter middleware to the client's request execution chain.
func (c *Client) AddFilter(filter Filter) {
	c.filters = append(c.filters, filter)
}

// MustSuccess executes an HTTP request, ensuring a successful response (status code 200-299),
// and panics if an error occurs or the status code is outside the 2xx range.
func (c *Client) MustSuccess(ctx context.Context, req *httpzrequest.Req) *Resp {
	dfz := deferz.New(ctx)
	defer dfz.Close()
	ret := c.MustDo(ctx, req)
	dfz.AddCloserS(ret.Body)
	ret.MustSuccess()
	dfz.Detach()
	return ret
}

// MustDo executes an HTTP request and panics if any error occurs.
func (c *Client) MustDo(ctx context.Context, req *httpzrequest.Req) *Resp {
	ret, err := c.Do(ctx, req)
	errorz.Check(err)
	return ret
}

// Do executes an HTTP request through the registered filter middleware pipeline.
func (c *Client) Do(ctx context.Context, req *httpzrequest.Req) (*Resp, error) {
	var h Handler = c.send

	var outer, inner []Filter
	if ctxFilters, _ := ctx.Value(filtersKey).(*contextFilters); ctxFilters != nil {
		outer = ctxFilters.outer
		inner = ctxFilters.inner
	}

	totalLen := len(outer) + len(c.filters) + len(inner)
	if totalLen > 0 {
		allFilters := make([]Filter, 0, totalLen)
		allFilters = append(allFilters, outer...)
		allFilters = append(allFilters, c.filters...)
		allFilters = append(allFilters, inner...)

		for i := len(allFilters) - 1; i >= 0; i-- {
			filter := allFilters[i]
			next := h
			h = func(ctx context.Context, req *httpzrequest.Req) (*Resp, error) {
				return filter(ctx, req, next)
			}
		}
	}
	return h(ctx, req)
}

func (c *Client) send(ctx context.Context, req *httpzrequest.Req) (*Resp, error) {
	dfz := deferz.New(ctx)
	defer dfz.Close()

	urlString, err := c.buildURL(req)
	if err != nil {
		return nil, fmt.Errorf("failed to build URL: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.Method, urlString, req.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	for k, v := range req.Headers {
		httpReq.Header[k] = v
	}

	addedGzip := false
	if getHeader(req.Headers, "Accept-Encoding") == "" {
		httpReq.Header.Set("Accept-Encoding", "gzip")
		addedGzip = true
	}

	if req.Headers != nil {
		if host := getHeader(req.Headers, "Host"); host != "" {
			httpReq.Host = host
			for k := range httpReq.Header {
				if strings.EqualFold(k, "Host") {
					delete(httpReq.Header, k)
				}
			}
		}

		if clStr := getHeader(req.Headers, "Content-Length"); clStr != "" {
			cl, err := strconv.ParseInt(clStr, 10, 64)
			if err != nil {
				return nil, fmt.Errorf("failed to parse Content-Length header %q: %w", clStr, err)
			}
			if cl < 0 {
				return nil, fmt.Errorf("invalid negative Content-Length header %q", clStr)
			}
			httpReq.ContentLength = cl
			if cl == 0 {
				if httpReq.Body != nil {
					_ = httpReq.Body.Close()
				}
				httpReq.Body = http.NoBody
			}
		}
	}

	httpResp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("failed to execute request: %w", err)
	}

	if addedGzip && strings.EqualFold(httpResp.Header.Get("Content-Encoding"), "gzip") {
		httpResp.Header.Del("Content-Encoding")
		httpResp.Header.Del("Content-Length")
		httpResp.ContentLength = -1
		httpResp.Uncompressed = true

		gzr, err := gzip.NewReader(httpResp.Body)
		if err != nil {
			_ = httpResp.Body.Close()
			return nil, fmt.Errorf("failed to read gzip response: %w", err)
		}
		httpResp.Body = &gzipReadCloser{
			gzr: gzr,
			rc:  httpResp.Body,
		}
	}

	dfz.AddCloserS(httpResp.Body)
	resp := &Resp{}
	resp.fromHttpResponse(httpResp)

	dfz.Detach()
	return resp, nil
}

type gzipReadCloser struct {
	gzr io.ReadCloser
	rc  io.ReadCloser
}

func (g *gzipReadCloser) Read(p []byte) (int, error) {
	return g.gzr.Read(p)
}

func (g *gzipReadCloser) Close() error {
	err1 := g.gzr.Close()
	err2 := g.rc.Close()
	if err1 != nil {
		return err1
	}
	return err2
}

func getHeader(h http.Header, name string) string {
	if v := h.Get(name); v != "" {
		return v
	}
	for k, v := range h {
		if strings.EqualFold(k, name) && len(v) > 0 {
			return v[0]
		}
	}
	return ""
}

func (c *Client) buildURL(req *httpzrequest.Req) (string, error) {
	u, err := req.ResolveUrl(c.Options.BaseUrl)
	// u, err := url.Parse(c.Options.BaseUrl)
	if err != nil {
		return "", fmt.Errorf("invalid base URL: %w", err)
	}

	if u.Scheme == "" || u.Host == "" {
		return "", fmt.Errorf("invalid base URL: must be an absolute URL: %s", c.Options.BaseUrl)
	}

	query := url.Values{}
	if u.Query != "" {
		nq, err := url.ParseQuery(u.Query)
		if err != nil {
			return "", fmt.Errorf("invalid query in URL: %s", u)
		}
		maps.Copy(query, nq)
	}
	if req.Query != nil {
		maps.Copy(query, req.Query)
	}

	// u.Path = path.Join(u.Path, req.Path.String())
	u.Query = query.Encode()

	return u.String(), nil
}
