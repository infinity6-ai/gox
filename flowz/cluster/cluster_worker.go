package cluster

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/infinity6-ai/gox/flowz/registry"
)

// WorkerOptions configures the HTTP worker server and handler.
type WorkerOptions struct {
	// ReadTimeout specifies max duration for reading incoming request stream.
	ReadTimeout time.Duration

	// WriteTimeout specifies max duration for writing output response stream.
	WriteTimeout time.Duration
}

// NewWorkerHandler returns an http.Handler that executes tasks registered under flowz/registry
// from incoming chunked HTTP/2 streaming requests.
func NewWorkerHandler(opts WorkerOptions) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		taskName := req.Header.Get("X-Flowz-Task")
		if taskName == "" {
			taskName = strings.TrimPrefix(req.URL.Path, "/")
		}
		if taskName == "" {
			http.Error(w, "missing X-Flowz-Task header or path", http.StatusBadRequest)
			return
		}

		if !registry.HasTask(taskName) {
			http.Error(w, fmt.Sprintf("task %q not found", taskName), http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", "application/octet-stream")
		w.WriteHeader(http.StatusOK)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}

		if err := registry.InvokeStream(taskName, req.Context(), req.Body, w, ReadFrame, WriteFrame); err != nil {
			// Stream failure / client disconnect
			return
		}
	})
}

// StartWorkerServer binds an HTTP server to addr and executes incoming tasks registered in flowz/registry.
func StartWorkerServer(addr string, opts WorkerOptions) error {
	handler := NewWorkerHandler(opts)
	server := &http.Server{
		Addr:         addr,
		Handler:      handler,
		ReadTimeout:  opts.ReadTimeout,
		WriteTimeout: opts.WriteTimeout,
	}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return fmt.Errorf("cluster worker server failed: %w", err)
	}
	return nil
}
