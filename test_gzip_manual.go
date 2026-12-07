package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"compress/gzip"
)

func main() {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			w.Header().Set("Content-Encoding", "gzip")
			gw := gzip.NewWriter(w)
			defer gw.Close()
			gw.Write([]byte("hello world"))
		} else {
			w.Write([]byte("hello world"))
		}
	}))
	defer ts.Close()

	req, _ := http.NewRequest("GET", ts.URL, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	
	resp, _ := http.DefaultClient.Do(req)
	fmt.Println("Content-Encoding:", resp.Header.Get("Content-Encoding"))
	fmt.Println("Uncompressed:", resp.Uncompressed)
}
