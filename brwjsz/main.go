//go:generate go run -C ../commonz . staticz generate --out ../brwjsz/internal/stzfiles/stzfiles.blob.go --dir ../brwjsz/stzfiles
package main

import (
	"context"

	"github.com/infinity6-ai/gox/brwjsz/cmdbrwjsz"
)

func main() {
	ctx := context.Background()
	rootCmd := cmdbrwjsz.Prepare(ctx)
	cmdbrwjsz.Execute(ctx, rootCmd)
}
