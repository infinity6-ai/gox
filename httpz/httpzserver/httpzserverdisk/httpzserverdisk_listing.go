package httpzserverdisk

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/infinity6-ai/gox/commonz/pathz"
	"github.com/infinity6-ai/gox/httpz/httpzrequest"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
)

func parseListingQuery(query url.Values) (string, bool, error) {
	format := strings.ToLower(strings.TrimSpace(query.Get("t")))
	if format == "" {
		format = "html"
	}
	if format != "html" && format != "json" {
		return "", false, fmt.Errorf("invalid format parameter 't', expected 'html' or 'json'")
	}

	recursive := false
	if rStr := strings.TrimSpace(query.Get("r")); rStr != "" {
		var err error
		recursive, err = strconv.ParseBool(rStr)
		if err != nil {
			return "", false, fmt.Errorf("invalid recursive parameter 'r', expected boolean")
		}
	}
	return format, recursive, nil
}

func collectEntries(targetStr string, dirURLPath string, recursive bool) ([]ListingEntry, error) {
	var entries []ListingEntry
	if recursive {
		err := filepath.WalkDir(targetStr, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == targetStr {
				return nil
			}
			rel, err := filepath.Rel(targetStr, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			isDir := d.IsDir()
			urlPath := dirURLPath + relSlash
			if isDir {
				urlPath += "/"
			}
			var size int64
			if !isDir {
				if info, err := d.Info(); err == nil {
					size = info.Size()
				}
			}
			entries = append(entries, ListingEntry{
				Name: relSlash,
				Path: urlPath,
				Size: size,
				Dir:  isDir,
			})
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("failed to walk directory %s: %w", targetStr, err)
		}
	} else {
		dirEntries, err := os.ReadDir(targetStr)
		if err != nil {
			return nil, fmt.Errorf("failed to read directory %s: %w", targetStr, err)
		}
		for _, entry := range dirEntries {
			name := entry.Name()
			isDir := entry.IsDir()
			urlPath := dirURLPath + name
			if isDir {
				urlPath += "/"
			}
			var size int64
			if !isDir {
				if info, err := entry.Info(); err == nil {
					size = info.Size()
				}
			}
			entries = append(entries, ListingEntry{
				Name: name,
				Path: urlPath,
				Size: size,
				Dir:  isDir,
			})
		}
	}
	if entries == nil {
		entries = []ListingEntry{}
	}
	return entries, nil
}

func serveListing(resp httpzserver.Resp, req *httpzrequest.Req, dirTarget *pathz.Path, customHeaders http.Header) {
	format, recursive, err := parseListingQuery(req.Query)
	if err != nil {
		sendError(resp, http.StatusBadRequest, err.Error())
		return
	}

	dirURLPath := req.Path.String()
	if !strings.HasSuffix(dirURLPath, "/") {
		dirURLPath += "/"
	}

	entries, err := collectEntries(dirTarget.String(), dirURLPath, recursive)
	if err != nil {
		sendError(resp, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if format == "json" {
		serveJSONListing(resp, req, dirURLPath, recursive, entries, customHeaders)
	} else {
		serveHTMLListing(resp, req, dirURLPath, recursive, entries, customHeaders)
	}
}

func serveJSONListing(resp httpzserver.Resp, req *httpzrequest.Req, dirURLPath string, recursive bool, entries []ListingEntry, customHeaders http.Header) {
	responseObj := ListingResponse{
		Path:      dirURLPath,
		Recursive: recursive,
		Entries:   entries,
	}

	jsonBytes, err := json.MarshalIndent(responseObj, "", "  ")
	if err != nil {
		sendError(resp, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	sendPayload(resp, req, "application/json; charset=utf-8", jsonBytes, customHeaders)
}

func serveHTMLListing(resp httpzserver.Resp, req *httpzrequest.Req, dirURLPath string, recursive bool, entries []ListingEntry, customHeaders http.Header) {
	var buf bytes.Buffer
	titleSuffix := ""
	if recursive {
		titleSuffix = " (recursive)"
	}
	escapedPath := html.EscapeString(dirURLPath) + titleSuffix

	buf.WriteString("<!DOCTYPE html>\n<html>\n<head>\n")
	buf.WriteString("<meta charset=\"utf-8\">\n")
	buf.WriteString(fmt.Sprintf("<title>Index of %s</title>\n", escapedPath))
	buf.WriteString("<style>\n")
	buf.WriteString("body { font-family: monospace; padding: 20px; }\n")
	buf.WriteString("table { border-collapse: collapse; width: 100%; max-width: 800px; }\n")
	buf.WriteString("th, td { text-align: left; padding: 6px 12px; }\n")
	buf.WriteString("th { border-bottom: 2px solid #ccc; }\n")
	buf.WriteString("tr:hover { background-color: #f5f5f5; }\n")
	buf.WriteString("a { text-decoration: none; color: #0366d6; }\n")
	buf.WriteString("a:hover { text-decoration: underline; }\n")
	buf.WriteString(".size { text-align: right; }\n")
	buf.WriteString("</style>\n</head>\n<body>\n")
	buf.WriteString(fmt.Sprintf("<h1>Index of %s</h1>\n<hr>\n", escapedPath))
	buf.WriteString("<table>\n<thead>\n<tr><th>Name</th><th class=\"size\">Size</th><th>Type</th></tr>\n</thead>\n<tbody>\n")

	if req.Path.PartsLen() > 0 {
		parentURL := req.Path.Dir().String()
		if !strings.HasSuffix(parentURL, "/") {
			parentURL += "/"
		}
		buf.WriteString(fmt.Sprintf("<tr><td><a href=\"%s\">../</a></td><td class=\"size\">-</td><td>Directory</td></tr>\n", html.EscapeString(parentURL)))
	}

	for _, entry := range entries {
		displayName := entry.Name
		sizeStr := "-"
		typeStr := "Directory"
		if entry.Dir {
			displayName += "/"
		} else {
			typeStr = "File"
			sizeStr = formatSize(entry.Size)
		}
		buf.WriteString(fmt.Sprintf(
			"<tr><td><a href=\"%s\">%s</a></td><td class=\"size\">%s</td><td>%s</td></tr>\n",
			html.EscapeString(entry.Path),
			html.EscapeString(displayName),
			html.EscapeString(sizeStr),
			typeStr,
		))
	}

	buf.WriteString("</tbody>\n</table>\n<hr>\n</body>\n</html>\n")

	sendPayload(resp, req, "text/html; charset=utf-8", buf.Bytes(), customHeaders)
}

func formatSize(size int64) string {
	const (
		b  = 1
		kb = 1024 * b
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case size >= gb:
		return fmt.Sprintf("%.1f GB", float64(size)/float64(gb))
	case size >= mb:
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mb))
	case size >= kb:
		return fmt.Sprintf("%.1f KB", float64(size)/float64(kb))
	default:
		return fmt.Sprintf("%d B", size)
	}
}
