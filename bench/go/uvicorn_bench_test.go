package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// BenchmarkUvicornRequests drives scenarios over loopback TCP through the uvicorn
// server layer (the guard writer, timeouts, headers), one keep-alive connection:
// what bench-compare measures with its load generator, without the generator.
// Use -count and compare runs of the same machine state only.
//
//	go test ./bench/go -run '^$' -bench UvicornRequests -benchmem -count=5
func BenchmarkUvicornRequests(b *testing.B) {
	app := newTestApp(b)
	srv := uvicorn.NewServer(app, uvicorn.Config{Host: "127.0.0.1", EphemeralPort: true, LogLevel: "warning", NoAccessLog: true})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx) }()
	b.Cleanup(func() { cancel(); <-done })
	if err := srv.WaitStarted(ctx); err != nil {
		b.Skip("server did not start:", err)
	}
	base := "http://" + srv.Addr().String()
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 1, DisableCompression: true}}
	b.Cleanup(client.CloseIdleConnections)
	for _, tc := range cases {
		if tc.name == "validate" || tc.name == "di" {
			continue
		}
		b.Run(tc.name, func(b *testing.B) {
			do := func() {
				var body io.Reader
				if tc.body != "" {
					body = strings.NewReader(tc.body)
				}
				req, err := http.NewRequest(tc.method, base+tc.target, body)
				if err != nil {
					b.Fatal(err)
				}
				if tc.body != "" {
					req.Header.Set("Content-Type", "application/json")
				}
				resp, err := client.Do(req)
				if err != nil {
					b.Fatal(err)
				}
				n, _ := io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				if resp.StatusCode != tc.status || n == 0 {
					b.Fatalf("status %d, %d bytes", resp.StatusCode, n)
				}
			}
			do()
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				do()
			}
		})
	}
}
