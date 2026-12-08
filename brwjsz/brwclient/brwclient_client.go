package brwclient

import (
	"context"
	"encoding/json"

	"github.com/infinity6-ai/gox/commonz/urlz"
)

// Command represents an action sent from Go to the browser controller.
type Command struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Fn     string `json:"fn,omitempty"`
	Ref    string `json:"ref,omitempty"`
	Args   []any  `json:"args,omitempty"`
	Value  any    `json:"value,omitempty"`
}

// Reply represents the response payload sent back by the browser controller.
type Reply struct {
	ID     string          `json:"id"`
	Ok     bool            `json:"ok"`
	Result json.RawMessage `json:"result,omitempty"`
	Ref    string          `json:"ref,omitempty"`
	Error  string          `json:"error,omitempty"`
}

// Dispatcher defines the interface for delivering commands to the browser controller.
type Dispatcher interface {
	Dispatch(ctx context.Context, cmd *Command) (*Reply, error)
}

// Client represents a handle to communicate with the browser controller.
type Client struct {
	BaseUrl    *urlz.Url
	Dispatcher Dispatcher
}
