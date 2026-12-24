// Command loadgen is a small closed-loop HTTP/1.1 load generator for the
// FastAPI Go versus FastAPI comparison (development only, standard library
// only). It is what scripts/bench-compare uses when neither wrk nor oha is
// installed.
//
// It opens -c keep-alive TCP connections. Each connection sends one request at
// a time (the request bytes are built once) for the warm-up and then for -d,
// and the program prints the request rate, the latency percentiles (p50, p90,
// p99, p99.9), and the error counts as one JSON object on stdout.
//
// The client speaks HTTP/1.1 directly on a net.Conn instead of using
// net/http, so that the load generator costs a few microseconds per request
// and does not become the bottleneck when the server under test is fast. It
// understands Content-Length and chunked bodies and discards them. It does not
// follow redirects, decompress, or validate the body (use tools/bench/verify
// for that).
//
// Closed-loop means the offered load follows the server, so latency under
// overload is understated (coordinated omission): read the percentiles as "at
// this concurrency", not as a latency under a fixed arrival rate.
//
//	go run ./tools/bench/loadgen -url http://127.0.0.1:8000/ -c 64 -d 10s
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"math/bits"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// result is the JSON object printed on stdout. The field names are the
// contract with tools/bench/benchreport.
type result struct {
	Name     string  `json:"name"`
	URL      string  `json:"url"`
	Method   string  `json:"method"`
	Conns    int     `json:"connections"`
	Seconds  float64 `json:"seconds"`
	Requests int     `json:"requests"`
	Errors   int     `json:"errors"`
	NonOK    int     `json:"non_expected_status"`
	RPS      float64 `json:"rps"`
	MeanMs   float64 `json:"mean_ms"`
	MinMs    float64 `json:"min_ms"`
	P50Ms    float64 `json:"p50_ms"`
	P90Ms    float64 `json:"p90_ms"`
	P99Ms    float64 `json:"p99_ms"`
	P999Ms   float64 `json:"p999_ms"`
	MaxMs    float64 `json:"max_ms"`
	// BytesPerRequest is the mean size of a response body (headers excluded).
	BytesPerRequest float64 `json:"body_bytes_per_request"`
	// ErrorKinds counts the connection and protocol errors by message (the
	// text with digits and addresses removed), so that "errors": 7901 says what
	// went wrong.
	ErrorKinds map[string]int `json:"error_kinds,omitempty"`
	// SetupRetries counts connection attempts that failed while the connections
	// were being opened before the run (a burst can overflow the accept queue).
	SetupRetries int `json:"setup_retries"`
}

// errKind reduces an error to a short label that groups equal causes: the
// "read tcp 127.0.0.1:5->127.0.0.1:6:" prefix of a net.OpError is dropped.
func errKind(err error) string {
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return msg
}

// histogram records latencies in microseconds with a log-linear layout: exact
// below 64 us, then 32 sub-buckets per power of two (a relative error of at
// most about 1.6%). It is not safe for concurrent use; each connection owns one.
const numBuckets = 64 + 40*32

type histogram struct {
	counts [numBuckets]uint64
	n      uint64
	sum    uint64 // microseconds
	min    uint64
	max    uint64
}

func bucket(us uint64) int {
	if us < 64 {
		return int(us)
	}
	e := bits.Len64(us) - 6
	idx := 64 + (e-1)*32 + int(us>>uint(e)) - 32
	if idx >= numBuckets {
		return numBuckets - 1
	}
	return idx
}

// bucketRange returns the half-open range [lo, hi) of microseconds of bucket idx.
func bucketRange(idx int) (lo, hi uint64) {
	if idx < 64 {
		return uint64(idx), uint64(idx) + 1
	}
	k := idx - 64
	e := uint(k/32 + 1)
	m := uint64(k%32 + 32)
	return m << e, (m + 1) << e
}

func (h *histogram) record(d time.Duration) {
	us := uint64(max(d.Microseconds(), 0))
	h.counts[bucket(us)]++
	h.sum += us
	if h.n == 0 || us < h.min {
		h.min = us
	}
	h.max = max(h.max, us)
	h.n++
}

func (h *histogram) merge(o *histogram) {
	for i, c := range o.counts {
		h.counts[i] += c
	}
	if o.n > 0 && (h.n == 0 || o.min < h.min) {
		h.min = o.min
	}
	h.max = max(h.max, o.max)
	h.n += o.n
	h.sum += o.sum
}

// quantile returns the latency in milliseconds at quantile q (0..1): the
// midpoint of the bucket that holds the q-th request, clamped to [min, max].
func (h *histogram) quantile(q float64) float64 {
	if h.n == 0 {
		return 0
	}
	rank := uint64(math.Ceil(q * float64(h.n)))
	rank = min(max(rank, 1), h.n)
	var seen uint64
	for i, c := range h.counts {
		seen += c
		if seen >= rank {
			lo, hi := bucketRange(i)
			mid := (float64(lo) + float64(hi)) / 2
			mid = min(max(mid, float64(h.min)), float64(h.max))
			return mid / 1000
		}
	}
	return float64(h.max) / 1000
}

// target is the parsed request template.
type target struct {
	addr    string // host:port
	request []byte
}

func newTarget(rawURL, method, body, contentType string, headers []string) (*target, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" {
		return nil, fmt.Errorf("unsupported scheme %q: only http is supported", u.Scheme)
	}
	host := u.Host
	addr := host
	if u.Port() == "" {
		addr = net.JoinHostPort(u.Hostname(), "80")
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: %s\r\nUser-Agent: fastapi-go-loadgen\r\nAccept: */*\r\n", method, u.RequestURI(), host)
	for _, h := range headers {
		b.WriteString(h)
		b.WriteString("\r\n")
	}
	if body != "" {
		fmt.Fprintf(&b, "Content-Type: %s\r\nContent-Length: %d\r\n", contentType, len(body))
	}
	b.WriteString("\r\n")
	b.WriteString(body)
	return &target{addr: addr, request: b.Bytes()}, nil
}

// reply is what the client learned from one response.
type reply struct {
	status    int
	bodyBytes int64
	closeConn bool
}

var (
	errMalformed = errors.New("malformed HTTP response")
	hdrCL        = []byte("content-length")
	hdrTE        = []byte("transfer-encoding")
	hdrConn      = []byte("connection")
)

// readReply reads one response from br and discards its body.
func readReply(br *bufio.Reader) (reply, error) {
	var rp reply
	line, err := br.ReadSlice('\n')
	if err != nil {
		return rp, err
	}
	// "HTTP/1.1 200 OK"
	if len(line) < 12 || !bytes.HasPrefix(line, []byte("HTTP/1.")) || line[8] != ' ' {
		return rp, errMalformed
	}
	st, err := strconv.Atoi(string(line[9:12]))
	if err != nil {
		return rp, errMalformed
	}
	rp.status = st
	if line[7] == '0' {
		rp.closeConn = true
	}
	contentLength := int64(-1)
	chunked := false
	for {
		line, err = br.ReadSlice('\n')
		if err != nil {
			return rp, err
		}
		line = bytes.TrimRight(line, "\r\n")
		if len(line) == 0 {
			break
		}
		name, value, ok := bytes.Cut(line, []byte(":"))
		if !ok {
			return rp, errMalformed
		}
		value = bytes.TrimSpace(value)
		switch {
		case bytes.EqualFold(name, hdrCL):
			n, err := strconv.ParseInt(string(value), 10, 64)
			if err != nil || n < 0 {
				return rp, errMalformed
			}
			contentLength = n
		case bytes.EqualFold(name, hdrTE):
			chunked = bytes.EqualFold(value, []byte("chunked"))
		case bytes.EqualFold(name, hdrConn):
			if bytes.EqualFold(value, []byte("close")) {
				rp.closeConn = true
			}
		}
	}
	if st/100 == 1 || st == 204 || st == 304 {
		return rp, nil
	}
	switch {
	case chunked:
		for {
			line, err = br.ReadSlice('\n')
			if err != nil {
				return rp, err
			}
			size, _, _ := bytes.Cut(bytes.TrimSpace(line), []byte(";"))
			n, err := strconv.ParseInt(string(size), 16, 64)
			if err != nil || n < 0 {
				return rp, errMalformed
			}
			if n == 0 {
				// trailers, then the blank line
				for {
					line, err = br.ReadSlice('\n')
					if err != nil {
						return rp, err
					}
					if len(bytes.TrimRight(line, "\r\n")) == 0 {
						return rp, nil
					}
				}
			}
			if _, err = br.Discard(int(n) + 2); err != nil { // chunk data and its CRLF
				return rp, err
			}
			rp.bodyBytes += n
		}
	case contentLength >= 0:
		n, err := io.CopyN(io.Discard, br, contentLength)
		rp.bodyBytes = n
		return rp, err
	default: // no framing: the body ends when the server closes the connection
		n, err := io.Copy(io.Discard, br)
		rp.bodyBytes = n
		rp.closeConn = true
		return rp, err
	}
}

// phase is what the connections saw during the measured time.
type phase struct {
	hist     histogram
	errs     int
	kinds    map[string]int
	badCode  int
	bodySum  int64
	requests uint64
	elapsed  time.Duration
	// setupRetries counts the connection attempts that failed before the run
	// started (not part of errs).
	setupRetries int
}

// dialRetry opens one connection. Failures are retried, because a burst of
// connections can overflow a server's accept queue (macOS caps the listen
// backlog at 128 by default): those retries belong to the setup, not to the run.
func dialRetry(addr string, retries *int) (net.Conn, *bufio.Reader) {
	for attempt := 0; ; attempt++ {
		nc, err := net.DialTimeout("tcp", addr, 5*time.Second)
		if err == nil {
			if tc, ok := nc.(*net.TCPConn); ok {
				_ = tc.SetNoDelay(true)
			}
			return nc, bufio.NewReaderSize(nc, 64<<10)
		}
		*retries++
		if attempt >= 200 {
			return nil, nil // give up: the run counts a dial error and tries again
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// runPhase opens conns connections to tg (staggered, and all established
// before the clock starts), generates traffic for warmup without recording it,
// then records for d on the same connections. A connection that fails is
// reopened and the failure is counted in the result.
func runPhase(tg *target, conns int, warmup, d time.Duration, want int) *phase {
	var (
		mu        sync.Mutex
		wg, ready sync.WaitGroup
		total     = &phase{}
		start     = make(chan struct{})
		stop      atomic.Bool
		recording atomic.Bool
	)
	for i := range conns {
		ready.Add(1)
		wg.Go(func() {
			var (
				h       histogram
				errs    int
				kinds   = map[string]int{}
				bad     int
				bodySum int64
				retries int
				c       net.Conn
				br      *bufio.Reader
			)
			closeConn := func() {
				if c != nil {
					c.Close()
					c, br = nil, nil
				}
			}
			open := func() bool {
				c, br = dialRetry(tg.addr, &retries)
				if c == nil {
					return false
				}
				// One deadline for the connection's life: refreshing it per
				// request costs a timer operation each time. A server that
				// stops answering ends the connection (counted as an error)
				// instead of hanging the run.
				_ = c.SetDeadline(time.Now().Add(warmup + d + 30*time.Second))
				return true
			}
			time.Sleep(time.Duration(i) * 300 * time.Microsecond) // stagger the connect burst
			open()
			ready.Done()
			<-start
			for !stop.Load() {
				if c == nil && !open() {
					errs++
					kinds["dial: gave up"]++
					continue
				}
				rec := recording.Load()
				t0 := time.Now()
				if _, err := c.Write(tg.request); err != nil {
					if rec {
						errs++
						kinds["write: "+errKind(err)]++
					}
					closeConn()
					continue
				}
				rp, err := readReply(br)
				el := time.Since(t0)
				if err != nil {
					if rec {
						errs++
						kinds["read: "+errKind(err)]++
					}
					closeConn()
					continue
				}
				if rec {
					if rp.status != want {
						bad++
					}
					h.record(el)
					bodySum += rp.bodyBytes
				}
				if rp.closeConn {
					closeConn()
				}
			}
			closeConn()
			mu.Lock()
			total.hist.merge(&h)
			total.errs += errs
			total.badCode += bad
			total.bodySum += bodySum
			total.setupRetries += retries
			if total.kinds == nil {
				total.kinds = map[string]int{}
			}
			for k, n := range kinds {
				total.kinds[k] += n
			}
			mu.Unlock()
		})
	}
	ready.Wait()
	close(start)
	time.Sleep(warmup)
	t0 := time.Now()
	recording.Store(true)
	time.Sleep(d)
	recording.Store(false)
	total.elapsed = time.Since(t0)
	stop.Store(true)
	wg.Wait()
	total.requests = total.hist.n
	return total
}

// probe sends one request and checks the status, so that a wrong URL fails
// loudly instead of printing zeros.
func probe(tg *target, want int) error {
	c, err := net.DialTimeout("tcp", tg.addr, 5*time.Second)
	if err != nil {
		return err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := c.Write(tg.request); err != nil {
		return err
	}
	rp, err := readReply(bufio.NewReader(c))
	if err != nil {
		return err
	}
	if rp.status != want {
		return fmt.Errorf("probe request returned %d, want %d", rp.status, want)
	}
	return nil
}

type stringList []string

func (s *stringList) String() string     { return fmt.Sprint(*s) }
func (s *stringList) Set(v string) error { *s = append(*s, v); return nil }

func main() {
	var (
		rawURL  = flag.String("url", "http://127.0.0.1:8000/", "target URL (http only)")
		method  = flag.String("method", "GET", "HTTP method")
		body    = flag.String("body", "", "request body")
		ctype   = flag.String("content-type", "application/json", "Content-Type of the body")
		conns   = flag.Int("c", 64, "concurrent connections")
		dur     = flag.Duration("d", 10*time.Second, "measurement duration")
		warmup  = flag.Duration("warmup", 2*time.Second, "warm-up before measuring (not counted)")
		want    = flag.Int("status", 200, "expected status; other statuses are counted in non_expected_status")
		name    = flag.String("name", "", "label copied into the output")
		headers stringList
	)
	flag.Var(&headers, "H", "extra request header \"Name: value\" (repeatable)")
	flag.Parse()

	tg, err := newTarget(*rawURL, *method, *body, *ctype, headers)
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadgen:", err)
		os.Exit(2)
	}
	if err := probe(tg, *want); err != nil {
		fmt.Fprintln(os.Stderr, "loadgen: probe request failed:", err)
		os.Exit(1)
	}
	ph := runPhase(tg, *conns, *warmup, *dur, *want)
	elapsed := ph.elapsed

	r := result{
		Name: *name, URL: *rawURL, Method: *method, Conns: *conns, Seconds: elapsed.Seconds(),
		Requests: int(ph.requests), Errors: ph.errs, NonOK: ph.badCode, ErrorKinds: ph.kinds, SetupRetries: ph.setupRetries,
		RPS:   float64(ph.requests) / elapsed.Seconds(),
		P50Ms: ph.hist.quantile(0.50), P90Ms: ph.hist.quantile(0.90),
		P99Ms: ph.hist.quantile(0.99), P999Ms: ph.hist.quantile(0.999),
		MinMs: float64(ph.hist.min) / 1000, MaxMs: float64(ph.hist.max) / 1000,
	}
	if ph.requests > 0 {
		r.MeanMs = float64(ph.hist.sum) / float64(ph.requests) / 1000
		r.BytesPerRequest = float64(ph.bodySum) / float64(ph.requests)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(r)
}
