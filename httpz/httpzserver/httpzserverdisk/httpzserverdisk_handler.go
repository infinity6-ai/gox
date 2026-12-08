package httpzserverdisk

import (
	"context"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/httpz/httpzrequest"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
)

// Handler returns a pattern handler that serves static files from disk.
// It is identical to DiskHandler.
func Handler(opts Options) httpzserver.HandlerPattern {
	return DiskHandler(opts)
}

// DiskHandler returns a pattern handler that serves static files from disk.
func DiskHandler(opts Options) httpzserver.HandlerPattern {
	opts.fix()

	var prefixPath *pathz.Path
	if opts.Prefix != "" {
		prefixPath = pathz.MustParse(opts.Prefix)
	}

	var indexPath *pathz.Path
	if opts.Index != "" {
		indexPath = pathz.MustParse(opts.Index)
	}

	return func(ctx context.Context, resp httpzserver.Resp, req *httpzrequest.Req, params map[string]string) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			sendError(resp, http.StatusMethodNotAllowed, "Method Not Allowed")
			return
		}

		relPath := req.Path
		if prefixPath != nil {
			if !prefixPath.IsBaseOf(req.Path) {
				sendError(resp, http.StatusNotFound, "Not Found")
				return
			}
			var err error
			relPath, err = prefixPath.ExtractRelative(req.Path)
			if err != nil {
				sendError(resp, http.StatusNotFound, "Not Found")
				return
			}
		} else {
			relPath = relPath.ForceCurrent()
		}

		if err := relPath.Validate(pathz.ValidateOptions{
			MaxParents: new(0),
			Wildchar:   false,
		}); err != nil {
			sendError(resp, http.StatusNotFound, "Not Found")
			return
		}

		targetPath, err := opts.Base.Join(relPath)
		if err != nil {
			sendError(resp, http.StatusNotFound, "Not Found")
			return
		}

		info, err := os.Stat(targetPath.String())
		if err != nil {
			sendError(resp, http.StatusNotFound, "Not Found")
			return
		}

		if info.IsDir() {
			explicitListing := opts.Listing && (req.Query.Has("t") || req.Query.Has("r"))
			if !opts.NoIndex && indexPath != nil && !explicitListing {
				if indexTarget, err := targetPath.Join(indexPath); err == nil {
					if idxInfo, err := os.Stat(indexTarget.String()); err == nil && !idxInfo.IsDir() {
						serveFile(resp, req, indexTarget, idxInfo, opts.Headers)
						return
					}
				}
			}

			if opts.Listing {
				serveListing(resp, req, targetPath, opts.Headers)
				return
			}

			sendError(resp, http.StatusNotFound, "Not Found")
			return
		}

		if relPath.HasEndingSlash() {
			sendError(resp, http.StatusNotFound, "Not Found")
			return
		}

		serveFile(resp, req, targetPath, info, opts.Headers)
	}
}

func sendError(resp httpzserver.Resp, status int, msg string) {
	w := resp(status, nil)
	_, err := w.Write([]byte(msg))
	errorz.Check(err)
}

func sendPayload(resp httpzserver.Resp, req *httpzrequest.Req, ctype string, payload []byte, customHeaders http.Header) {
	headers := make(http.Header)
	if customHeaders != nil {
		for k, v := range customHeaders {
			headers[k] = v
		}
	}
	headers.Set("Content-Type", ctype)
	headers.Set("Content-Length", strconv.Itoa(len(payload)))

	w := resp(http.StatusOK, headers)
	if req.Method == http.MethodHead {
		return
	}
	_, err := w.Write(payload)
	errorz.Check(err)
}

func serveFile(resp httpzserver.Resp, req *httpzrequest.Req, targetPath *pathz.Path, fileInfo os.FileInfo, customHeaders http.Header) {
	f, err := os.Open(targetPath.String())
	if err != nil {
		sendError(resp, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	defer f.Close()

	headers := make(http.Header)
	if customHeaders != nil {
		for k, v := range customHeaders {
			headers[k] = v
		}
	}
	if headers.Get("Content-Type") == "" {
		headers.Set("Content-Type", detectContentType(targetPath.String()))
	}
	if fileInfo.Size() >= 0 && headers.Get("Content-Length") == "" {
		headers.Set("Content-Length", strconv.FormatInt(fileInfo.Size(), 10))
	}

	w := resp(http.StatusOK, headers)
	if req.Method == http.MethodHead {
		return
	}
	_, err = io.Copy(w, f)
	errorz.Check(err)
}

func detectContentType(name string) string {
	ext := filepath.Ext(name)
	if ext != "" {
		ct := mime.TypeByExtension(ext)
		if ct != "" {
			return ct
		}
		switch ext {
		case ".js", ".mjs":
			return "text/javascript; charset=utf-8"
		case ".css":
			return "text/css; charset=utf-8"
		case ".json":
			return "application/json"
		case ".wasm":
			return "application/wasm"
		case ".svg":
			return "image/svg+xml"
		}
	}
	return "application/octet-stream"
}
