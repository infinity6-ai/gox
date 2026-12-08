package brwclient

import (
	"context"
	"encoding/json"
	"fmt"
	"io"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/idgen"
	"github.com/infinity6-ai/gox/commonz/ioz"
)

// Ref represents a typed reference to a JavaScript object in the browser.
type Ref[T any] string

func (r Ref[T]) String() string {
	return string(r)
}

func (r Ref[T]) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{"$ref": string(r)})
}

func (r *Ref[T]) UnmarshalJSON(data []byte) error {
	var m map[string]string
	if err := json.Unmarshal(data, &m); err == nil && m["$ref"] != "" {
		*r = Ref[T](m["$ref"])
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err == nil {
		*r = Ref[T](s)
		return nil
	}
	return fmt.Errorf("invalid ref json: %s", string(data))
}

// Create generates a unique Ref locally with zero network RPC using the given prefix.
func Create[T any](prefix string) Ref[T] {
	if prefix == "" {
		prefix = "ref"
	}
	return Ref[T](prefix + "_" + idgen.B64())
}

// MustCreate generates a unique Ref locally with zero network RPC using the given prefix.
func MustCreate[T any](prefix string) Ref[T] {
	return Create[T](prefix)
}

// Set binds a value in the browser's reference registry under the given ref.
// It returns an io.Closer that deletes the reference when closed.
func Set[T any](ctx context.Context, c *Client, ref Ref[T], v T) (io.Closer, error) {
	if c == nil || c.Dispatcher == nil {
		return nil, fmt.Errorf("dispatcher is not configured")
	}
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "set",
		Ref:    string(ref),
		Value:  v,
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return nil, fmt.Errorf("error setting ref %s: %w", ref, err)
	}
	if !reply.Ok {
		return nil, fmt.Errorf("error setting ref %s: %s", ref, reply.Error)
	}
	closer := ioz.Closer(func() error {
		return Delete(ctx, c, ref)
	})
	return closer, nil
}

// MustSet binds a value in the browser's reference registry, panicking on failure.
func MustSet[T any](ctx context.Context, c *Client, ref Ref[T], v T) io.Closer {
	closer, err := Set(ctx, c, ref, v)
	errorz.Check(err)
	return closer
}

// Delete deletes the reference from the browser's registry.
func Delete[T any](ctx context.Context, c *Client, ref Ref[T]) error {
	if c == nil || c.Dispatcher == nil {
		return fmt.Errorf("dispatcher is not configured")
	}
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "delete",
		Ref:    string(ref),
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return fmt.Errorf("error deleting ref %s: %w", ref, err)
	}
	if !reply.Ok {
		return fmt.Errorf("error deleting ref %s: %s", ref, reply.Error)
	}
	return nil
}

// MustDelete deletes the reference from the browser's registry, panicking on failure.
func MustDelete[T any](ctx context.Context, c *Client, ref Ref[T]) {
	err := Delete(ctx, c, ref)
	errorz.Check(err)
}

// Get retrieves the current value of a Ref from the browser and decodes it into T.
func Get[T any](ctx context.Context, c *Client, ref Ref[T]) (T, error) {
	var zero T
	if c == nil || c.Dispatcher == nil {
		return zero, fmt.Errorf("dispatcher is not configured")
	}
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "get",
		Ref:    string(ref),
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return zero, fmt.Errorf("error getting ref %s: %w", ref, err)
	}
	if !reply.Ok {
		return zero, fmt.Errorf("javascript error getting ref %s: %s", ref, reply.Error)
	}
	if len(reply.Result) == 0 {
		return zero, nil
	}
	var ret T
	if err := json.Unmarshal(reply.Result, &ret); err != nil {
		return zero, fmt.Errorf("failed to unmarshal get result for ref %s: %w", ref, err)
	}
	return ret, nil
}

// MustGet retrieves the current value of a Ref, panicking on failure.
func MustGet[T any](ctx context.Context, c *Client, ref Ref[T]) T {
	ret, err := Get[T](ctx, c, ref)
	errorz.Check(err)
	return ret
}

// RefDump instructs the browser controller to log active references to console.log
// and returns a summary map of ref ID -> type/description.
// If no refs are specified, all active references are dumped; otherwise only the specified refs are dumped.
func RefDump(ctx context.Context, c *Client, refs ...any) (map[string]string, error) {
	var ids []string
	for _, r := range refs {
		ids = append(ids, fmt.Sprint(r))
	}
	return Call[map[string]string](ctx, c, `(targets) => window.brwjsz.refDump(targets)`, ids)
}

// MustRefDump logs active references in the browser and returns a summary map, panicking on failure.
func MustRefDump(ctx context.Context, c *Client, refs ...any) map[string]string {
	ret, err := RefDump(ctx, c, refs...)
	errorz.Check(err)
	return ret
}
