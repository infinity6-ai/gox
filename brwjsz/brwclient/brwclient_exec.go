package brwclient

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/infinity6-ai/gox/commonz/errorz"
	"github.com/infinity6-ai/gox/commonz/idgen"
)

// CodeRunnerWrapper is the JavaScript wrapper that evaluates expressions or function calls with args and awaits Promises.
const CodeRunnerWrapper = `async (code, args) => {
	window.args = args;
	let target;
	try {
		target = (0, eval)('(' + code + ')');
	} catch (_) {
		target = (0, eval)(code);
	}
	if (typeof target === 'function') {
		let res = target.apply(window, args);
		if (res && typeof res.then === 'function') {
			res = await res;
		}
		return res;
	}
	if (target && typeof target.then === 'function') {
		target = await target;
	}
	return target;
}`

// Proc executes a procedure or JavaScript expression on the browser without expecting a return value.
func Proc(ctx context.Context, c *Client, fn string, args ...any) error {
	if c == nil || c.Dispatcher == nil {
		return fmt.Errorf("dispatcher is not configured")
	}
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "proc",
		Fn:     fn,
		Args:   args,
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return fmt.Errorf("error executing proc: %w", err)
	}
	if !reply.Ok {
		return fmt.Errorf("javascript error in proc: %s", reply.Error)
	}
	return nil
}

// MustProc executes a procedure on the browser, panicking on failure.
func MustProc(ctx context.Context, c *Client, fn string, args ...any) {
	err := Proc(ctx, c, fn, args...)
	errorz.Check(err)
}

// Func executes a function or callable expression, stores the result in the reference registry,
// and returns a typed Ref[T] handle to it.
func Func[T any](ctx context.Context, c *Client, fn string, args ...any) (Ref[T], error) {
	return FuncWithPrefix[T](ctx, c, "fn", fn, args...)
}

// FuncWithPrefix executes a function, stores the result in the reference registry with the given prefix,
// and returns a typed Ref[T] handle to it.
func FuncWithPrefix[T any](ctx context.Context, c *Client, prefix string, fn string, args ...any) (Ref[T], error) {
	var zero Ref[T]
	if c == nil || c.Dispatcher == nil {
		return zero, fmt.Errorf("dispatcher is not configured")
	}
	ref := Create[T](prefix)
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "func",
		Fn:     fn,
		Ref:    string(ref),
		Args:   args,
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return zero, fmt.Errorf("error executing func: %w", err)
	}
	if !reply.Ok {
		return zero, fmt.Errorf("javascript error in func: %s", reply.Error)
	}
	return ref, nil
}

// MustFunc executes a function on the browser and returns a typed Ref handle, panicking on failure.
func MustFunc[T any](ctx context.Context, c *Client, fn string, args ...any) Ref[T] {
	ret, err := Func[T](ctx, c, fn, args...)
	errorz.Check(err)
	return ret
}

// MustFuncWithPrefix executes a function with a custom reference prefix, panicking on failure.
func MustFuncWithPrefix[T any](ctx context.Context, c *Client, prefix string, fn string, args ...any) Ref[T] {
	ret, err := FuncWithPrefix[T](ctx, c, prefix, fn, args...)
	errorz.Check(err)
	return ret
}

// Call executes a function with arguments, awaits any returned Promise, and decodes the JSON result into T.
func Call[T any](ctx context.Context, c *Client, fn string, args ...any) (T, error) {
	var zero T
	if c == nil || c.Dispatcher == nil {
		return zero, fmt.Errorf("dispatcher is not configured")
	}
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "call",
		Fn:     fn,
		Args:   args,
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return zero, fmt.Errorf("error calling function: %w", err)
	}
	if !reply.Ok {
		return zero, fmt.Errorf("javascript error in call: %s", reply.Error)
	}
	if len(reply.Result) == 0 {
		return zero, nil
	}
	var ret T
	if err := json.Unmarshal(reply.Result, &ret); err != nil {
		return zero, fmt.Errorf("failed to unmarshal call result: %w", err)
	}
	return ret, nil
}

// MustCall executes a function on the browser, panicking on failure.
func MustCall[T any](ctx context.Context, c *Client, fn string, args ...any) T {
	ret, err := Call[T](ctx, c, fn, args...)
	errorz.Check(err)
	return ret
}

// Exec executes code or a callable function with arguments on the browser,
// awaiting any returned Promise, and decoding the JSON result into any.
func Exec(ctx context.Context, c *Client, code string, args ...any) (any, error) {
	return Call[any](ctx, c, CodeRunnerWrapper, code, args)
}

// MustExec executes code or a function on the browser, panicking on failure.
func MustExec(ctx context.Context, c *Client, code string, args ...any) any {
	ret, err := Exec(ctx, c, code, args...)
	errorz.Check(err)
	return ret
}

// Eval evaluates a JavaScript expression on the browser and decodes the JSON result into T.
func Eval[T any](ctx context.Context, c *Client, expr string) (T, error) {
	var zero T
	if c == nil || c.Dispatcher == nil {
		return zero, fmt.Errorf("dispatcher is not configured")
	}
	cmd := &Command{
		ID:     idgen.B64(),
		Action: "eval",
		Fn:     expr,
	}
	reply, err := c.Dispatcher.Dispatch(ctx, cmd)
	if err != nil {
		return zero, fmt.Errorf("error evaluating: %w", err)
	}
	if !reply.Ok {
		return zero, fmt.Errorf("javascript error evaluating: %s", reply.Error)
	}
	if len(reply.Result) == 0 {
		return zero, nil
	}
	var ret T
	if err := json.Unmarshal(reply.Result, &ret); err != nil {
		return zero, fmt.Errorf("failed to unmarshal eval result: %w", err)
	}
	return ret, nil
}

// MustEval evaluates a JavaScript expression on the browser, panicking on failure.
func MustEval[T any](ctx context.Context, c *Client, expr string) T {
	ret, err := Eval[T](ctx, c, expr)
	errorz.Check(err)
	return ret
}
