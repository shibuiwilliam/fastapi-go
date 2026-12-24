package main

import (
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
)

// countConn counts the Write calls (one write system call each) of a connection.
type countConn struct {
	net.Conn
	writes *atomic.Int64
}

func (c countConn) Write(p []byte) (int, error) {
	c.writes.Add(1)
	return c.Conn.Write(p)
}

type countListener struct {
	net.Listener
	writes *atomic.Int64
}

func (l countListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return countConn{c, l.writes}, nil
}

// BenchmarkServerRequests drives each scenario over a real loopback TCP
// connection against net/http (no uvicorn layer), one keep-alive connection,
// and reports the number of Write calls of the server per request: for jsonl
// that is the number of write system calls of a 1000-line stream.
//
//	go test ./bench/go -run '^$' -bench ServerRequests -benchmem -count=5
func BenchmarkServerRequests(b *testing.B) {
	app := newTestApp(b)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		b.Skip("no loopback:", err)
	}
	var writes atomic.Int64
	srv := &http.Server{Handler: app}
	go func() { _ = srv.Serve(countListener{ln, &writes}) }()
	b.Cleanup(func() { _ = srv.Close() })
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: 1}}
	b.Cleanup(client.CloseIdleConnections)
	for _, name := range []string{"hello", "jsonl", "static"} {
		var target string
		for _, tc := range cases {
			if tc.name == name {
				target = tc.target
			}
		}
		b.Run(name, func(b *testing.B) {
			url := "http://" + ln.Addr().String() + target
			get := func() {
				resp, err := client.Get(url)
				if err != nil {
					b.Fatal(err)
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
			get() // open the connection
			writes.Store(0)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				get()
			}
			b.StopTimer()
			b.ReportMetric(float64(writes.Load())/float64(b.N), "writes/op")
		})
	}
}
