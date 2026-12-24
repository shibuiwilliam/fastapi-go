package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBucketRoundTrip(t *testing.T) {
	t.Parallel()
	for _, us := range []uint64{0, 1, 63, 64, 65, 127, 128, 1000, 12345, 1_000_000, 60_000_000} {
		lo, hi := bucketRange(bucket(us))
		if us < lo || us >= hi {
			t.Errorf("%d us is not in its bucket [%d, %d)", us, lo, hi)
		}
		if us >= 64 && float64(hi-lo)/float64(lo) > 1.0/32+1e-9 {
			t.Errorf("bucket [%d, %d) is wider than 1/32 of its start", lo, hi)
		}
	}
	// Buckets are monotonic: a larger value never lands in an earlier bucket.
	prev := 0
	for us := uint64(0); us < 1<<20; us += 7 {
		b := bucket(us)
		if b < prev {
			t.Fatalf("bucket(%d)=%d after %d", us, b, prev)
		}
		prev = b
	}
}

func TestHistogramQuantile(t *testing.T) {
	t.Parallel()
	var h histogram
	for i := 1; i <= 10000; i++ { // 1..10000 us uniformly
		h.record(time.Duration(i) * time.Microsecond)
	}
	for _, tc := range []struct {
		q    float64
		want float64 // ms
	}{{0.5, 5.0}, {0.9, 9.0}, {0.99, 9.9}, {0.999, 9.99}, {1, 10.0}} {
		got := h.quantile(tc.q)
		if math.Abs(got-tc.want)/tc.want > 0.04 {
			t.Errorf("q%v = %v ms, want about %v", tc.q, got, tc.want)
		}
	}
	var empty histogram
	if empty.quantile(0.5) != 0 {
		t.Error("empty histogram must report 0")
	}
	var a, b histogram
	a.record(time.Millisecond)
	b.record(3 * time.Millisecond)
	a.merge(&b)
	if a.n != 2 || a.min != 1000 || a.max != 3000 {
		t.Errorf("merge: n=%d min=%d max=%d", a.n, a.min, a.max)
	}
}

func TestReadReply(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		raw       string
		wantCode  int
		wantBody  int64
		wantClose bool
		wantErr   bool
	}{
		{"content-length", "HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nhello", 200, 5, false, false},
		{"mixed case header", "HTTP/1.1 201 Created\r\ncontent-LENGTH: 2\r\n\r\nhi", 201, 2, false, false},
		{"chunked", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n3;x=y\r\nabc\r\n0\r\n\r\n", 200, 8, false, false},
		{"chunked with trailer", "HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n1\r\na\r\n0\r\nX-T: 1\r\n\r\n", 200, 1, false, false},
		{"no content", "HTTP/1.1 204 No Content\r\n\r\n", 204, 0, false, false},
		{"connection close", "HTTP/1.1 200 OK\r\nConnection: close\r\nContent-Length: 1\r\n\r\nx", 200, 1, true, false},
		{"until eof", "HTTP/1.0 200 OK\r\n\r\nabcdef", 200, 6, true, false},
		{"truncated body", "HTTP/1.1 200 OK\r\nContent-Length: 9\r\n\r\nabc", 200, 3, false, true},
		{"garbage", "NOPE\r\n\r\n", 0, 0, false, true},
		{"bad length", "HTTP/1.1 200 OK\r\nContent-Length: x\r\n\r\n", 0, 0, false, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rp, err := readReply(bufio.NewReader(strings.NewReader(tc.raw)))
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if rp.status != tc.wantCode || rp.bodyBytes != tc.wantBody || rp.closeConn != tc.wantClose {
				t.Errorf("got %+v, want code=%d body=%d close=%v", rp, tc.wantCode, tc.wantBody, tc.wantClose)
			}
		})
	}
}

func TestReadReplyPipelined(t *testing.T) {
	t.Parallel()
	// Two responses on one stream: the first must stop exactly at its body's end.
	br := bufio.NewReader(strings.NewReader("HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\nabcHTTP/1.1 404 Not Found\r\nContent-Length: 0\r\n\r\n"))
	a, err := readReply(br)
	if err != nil || a.status != 200 {
		t.Fatalf("first: %+v %v", a, err)
	}
	b, err := readReply(br)
	if err != nil || b.status != 404 {
		t.Fatalf("second: %+v %v", b, err)
	}
}

func FuzzReadReply(f *testing.F) {
	f.Add("HTTP/1.1 200 OK\r\nContent-Length: 5\r\n\r\nhello")
	f.Add("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n")
	f.Add("HTTP/1.0 200 OK\r\n\r\n")
	f.Fuzz(func(t *testing.T, raw string) {
		_, _ = readReply(bufio.NewReader(strings.NewReader(raw)))
	})
}

func TestNewTarget(t *testing.T) {
	t.Parallel()
	tg, err := newTarget("http://127.0.0.1:8123/items/1?q=a", "POST", `{"a":1}`, "application/json", []string{"X-A: b"})
	if err != nil {
		t.Fatal(err)
	}
	want := "POST /items/1?q=a HTTP/1.1\r\nHost: 127.0.0.1:8123\r\nUser-Agent: fastapi-go-loadgen\r\nAccept: */*\r\nX-A: b\r\nContent-Type: application/json\r\nContent-Length: 7\r\n\r\n{\"a\":1}"
	if string(tg.request) != want || tg.addr != "127.0.0.1:8123" {
		t.Errorf("addr=%q request=%q", tg.addr, tg.request)
	}
	if _, err := newTarget("https://x/", "GET", "", "", nil); err == nil {
		t.Error("https must be rejected")
	}
	tg, _ = newTarget("http://example.test/", "GET", "", "", nil)
	if tg.addr != "example.test:80" {
		t.Errorf("default port: %q", tg.addr)
	}
}

// TestRunPhase drives the generator against a real net/http server: it must
// count every request the server saw, keep connections alive, and report a
// status other than the expected one separately.
func TestRunPhase(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chunked" {
			w.(http.Flusher).Flush() // forces chunked
			fmt.Fprint(w, "chunk")
			return
		}
		if r.URL.Path == "/echo" {
			b, _ := io.ReadAll(r.Body)
			w.WriteHeader(201)
			_, _ = w.Write(b)
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()

	for _, tc := range []struct {
		path, method, body string
		want               int
		wantBad            bool
	}{
		{"/chunked", "GET", "", 200, false},
		{"/echo", "POST", `{"x":1}`, 201, false},
		{"/missing", "GET", "", 200, true},
	} {
		tg, err := newTarget(srv.URL+tc.path, tc.method, tc.body, "application/json", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := probe(tg, tc.want); (err != nil) != tc.wantBad {
			t.Fatalf("%s: probe err = %v", tc.path, err)
		}
		ph := runPhase(tg, 4, 20*time.Millisecond, 150*time.Millisecond, tc.want)
		if ph.errs != 0 {
			t.Errorf("%s: %d errors", tc.path, ph.errs)
		}
		if ph.requests == 0 {
			t.Errorf("%s: no requests", tc.path)
		}
		if (ph.badCode > 0) != tc.wantBad {
			t.Errorf("%s: badCode=%d wantBad=%v", tc.path, ph.badCode, tc.wantBad)
		}
	}
}

func TestResultJSONFields(t *testing.T) {
	t.Parallel()
	b, _ := json.Marshal(result{})
	for _, k := range []string{"rps", "p50_ms", "p90_ms", "p99_ms", "p999_ms", "errors", "non_expected_status", "requests", "connections"} {
		if !strings.Contains(string(b), `"`+k+`"`) {
			t.Errorf("missing field %s (tools/bench/benchreport depends on it)", k)
		}
	}
}

// TestRunPhaseCountsConnectionErrors: a server that closes every connection
// without answering produces read errors, and they are reported by kind.
func TestRunPhaseCountsConnectionErrors(t *testing.T) {
	t.Parallel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	tg, err := newTarget("http://"+ln.Addr().String()+"/", "GET", "", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	ph := runPhase(tg, 2, 10*time.Millisecond, 100*time.Millisecond, 200)
	if ph.errs == 0 || ph.requests != 0 {
		t.Fatalf("errs=%d requests=%d, want errors and no requests", ph.errs, ph.requests)
	}
	var kinds int
	for k := range ph.kinds {
		if strings.HasPrefix(k, "read: ") || strings.HasPrefix(k, "write: ") {
			kinds++
		}
	}
	if kinds == 0 {
		t.Errorf("no read/write error kind in %v", ph.kinds)
	}
}
