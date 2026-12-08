package httpzserverdisk

import (
	"net/http"
	"strings"

	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/commonz/validation/checker"
)

// Options configures the behavior of the disk static file handler.
type Options struct {
	// Base is the root directory path on disk from which to serve files. Must not be nil.
	Base *pathz.Path
	// Prefix is the URL path prefix to strip before looking up disk files (e.g. "/static" or "/assets").
	Prefix string
	// Index specifies the default file to serve for directory requests. Defaults to "index.html".
	Index string
	// NoIndex disables serving an index file when a directory or empty path is requested.
	NoIndex bool
	// Listing enables generating a directory listing (HTML or JSON) if an index file is not served or present.
	Listing bool
	// Headers are additional HTTP headers added to all static responses (e.g., Cache-Control).
	Headers http.Header
}

// ListingEntry represents a single file or directory item in a listing response.
type ListingEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Size int64  `json:"size"`
	Dir  bool   `json:"dir"`
}

// ListingResponse represents the JSON response structure for directory listings.
type ListingResponse struct {
	Path      string         `json:"path"`
	Recursive bool           `json:"recursive"`
	Entries   []ListingEntry `json:"entries"`
}

func (o *Options) fix() {
	checker.NotNil(o.Base, "Base path cannot be nil")
	if !o.NoIndex && o.Index == "" {
		o.Index = "index.html"
	}
	if o.Index != "" {
		o.Index = strings.TrimPrefix(o.Index, "/")
	}
	if o.Prefix != "" {
		o.Prefix = strings.TrimSuffix(o.Prefix, "/")
		if !strings.HasPrefix(o.Prefix, "/") {
			o.Prefix = "/" + o.Prefix
		}
	}
}
