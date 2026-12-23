// Package httpzserverfilterhead answers HEAD requests with the GET route of the same path,
// sending its status and headers without the body, as HTTP requires (RFC 9110 9.3.2).
// Without it, a path registered only for GET answers HEAD with 404.
package httpzserverfilterhead

import (
	"context"
	"io"
	"net/http"

	"github.com/infinity6-ai/gox/httpz/httpzrequest"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
)

// HeaderMethodWas is set on the request to "HEAD" when the filter turned a HEAD request into a
// GET, so a handler can tell (for example, to skip expensive work whose body is discarded).
const HeaderMethodWas = "X-I6-Method-Was"

// Filter runs a HEAD request as a GET: the GET handler sets the status and headers (ETag,
// Content-Type, ...) as usual, and everything it writes to the body is discarded.
// Other methods pass through unchanged. A route registered for HEAD itself is no longer reached.
func Filter(ctx context.Context, resp httpzserver.Resp, req *httpzrequest.Req, next httpzserver.Handler) {
	if req.Headers == nil {
		req.Headers = make(http.Header)
	}
	req.Headers.Del(HeaderMethodWas)
	if req.Method != http.MethodHead {
		next(ctx, resp, req)
		return
	}
	req.Method = http.MethodGet
	req.Headers.Set(HeaderMethodWas, http.MethodHead)
	next(ctx, func(status int, headers http.Header) io.Writer {
		resp(status, headers)
		return io.Discard
	}, req)
}
