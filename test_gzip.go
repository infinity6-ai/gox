package main

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/infinity6-ai/gox/httpz/httpzclient"
	"github.com/infinity6-ai/gox/httpz/httpzrequest"
	"github.com/infinity6-ai/gox/httpz/httpzserver"
	"github.com/infinity6-ai/gox/httpz/httpzserver/filters/httpzserverfiltergzip"
)

func main() {
	ctx := context.Background()
	s := httpzserver.New(ctx, httpzserver.Options{LocalAddress: "localhost:0"})
	defer s.Close()

	s.AddFilter(httpzserverfiltergzip.GzipFilter)

	s.AddHandler("GET", "/test", func(ctx context.Context, resp httpzserver.Resp, req *httpzrequest.Req, params map[string]string) {
		w := resp(http.StatusOK, http.Header{"Content-Type": []string{"text/plain"}})
		_, _ = w.Write([]byte("hello world this is compressible data!"))
	})
	s.Listen()
	s.Start()

	client := httpzclient.New(ctx, httpzclient.Options{BaseUrl: s.Base()})
	req := httpzrequest.New("GET", "/test")
	// Let's see what happens without setting Accept-Encoding
	r, err := client.Do(ctx, req)
	if err != nil {
		log.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	fmt.Printf("Default request:\nBody: %s\nHeaders: %v\n", b, r.Headers)

	req2 := httpzrequest.New("GET", "/test")
	req2.AddHeader("Accept-Encoding", "gzip")
	r2, err := client.Do(ctx, req2)
	if err != nil {
		log.Fatal(err)
	}
	defer r2.Body.Close()
	b2, _ := io.ReadAll(r2.Body)
	fmt.Printf("Explicit Accept-Encoding gzip request:\nBody len: %d\nHeaders: %v\n", len(b2), r2.Headers)
}
