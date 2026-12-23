// Command loadgen is a small closed-loop HTTP load generator for the
// FastAPI Go versus FastAPI comparison (development only, stdlib only).
//
// It is the fallback for machines without wrk, hey or oha. It opens -c
// keep-alive connections, each sending one request at a time for -d, and prints
// the request rate and latency percentiles as one JSON object on stdout.
//
// Closed-loop means the offered load adapts to the server, so latency under
// overload is understated (coordinated omission). Use it to compare peak
// throughput, and use wrk2 or oha with a fixed rate for tail-latency claims.
//
//	go run ./tools/bench/loadgen -url http://127.0.0.1:8000/health -c 64 -d 10s
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"sync"
	"time"
)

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
	P50Ms    float64 `json:"p50_ms"`
	P90Ms    float64 `json:"p90_ms"`
	P99Ms    float64 `json:"p99_ms"`
	MaxMs    float64 `json:"max_ms"`
}

func main() {
	var (
		url    = flag.String("url", "http://127.0.0.1:8000/health", "target URL")
		method = flag.String("method", "GET", "HTTP method")
		body   = flag.String("body", "", "request body (sent with Content-Type: application/json)")
		conns  = flag.Int("c", 64, "concurrent connections")
		dur    = flag.Duration("d", 10*time.Second, "measurement duration")
		warmup = flag.Duration("warmup", 2*time.Second, "warm-up before measuring (not counted)")
		want   = flag.Int("status", 200, "expected status; other statuses are counted in non_expected_status")
		name   = flag.String("name", "", "label copied into the output")
	)
	flag.Parse()

	tr := &http.Transport{MaxIdleConnsPerHost: *conns, MaxConnsPerHost: *conns, DisableCompression: true}
	client := &http.Client{Transport: tr}

	do := func() (int, error) {
		var rd io.Reader
		if *body != "" {
			rd = bytes.NewReader([]byte(*body))
		}
		req, err := http.NewRequest(*method, *url, rd)
		if err != nil {
			return 0, err
		}
		if *body != "" {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		_, _ = io.Copy(io.Discard, resp.Body) // drain so the connection is reused
		resp.Body.Close()
		return resp.StatusCode, nil
	}

	// Probe once so a wrong URL fails loudly instead of printing zeros.
	if st, err := do(); err != nil {
		fmt.Fprintln(os.Stderr, "loadgen: probe request failed:", err)
		os.Exit(1)
	} else if st != *want {
		fmt.Fprintf(os.Stderr, "loadgen: probe request returned %d, want %d\n", st, *want)
		os.Exit(1)
	}

	run := func(d time.Duration, record bool) (lat []time.Duration, errs, bad int) {
		var (
			mu   sync.Mutex
			wg   sync.WaitGroup
			stop = time.Now().Add(d)
		)
		for range *conns {
			wg.Go(func() {
				var mine []time.Duration
				var e, n int
				for time.Now().Before(stop) {
					t0 := time.Now()
					st, err := do()
					el := time.Since(t0)
					switch {
					case err != nil:
						e++
					case st != *want:
						n++
					}
					if record && err == nil {
						mine = append(mine, el)
					}
				}
				mu.Lock()
				lat = append(lat, mine...)
				errs += e
				bad += n
				mu.Unlock()
			})
		}
		wg.Wait()
		return
	}

	if *warmup > 0 {
		run(*warmup, false)
	}
	start := time.Now()
	lat, errs, bad := run(*dur, true)
	elapsed := time.Since(start)

	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	pct := func(p float64) float64 {
		if len(lat) == 0 {
			return 0
		}
		return float64(lat[min(len(lat)-1, int(p*float64(len(lat))))]) / float64(time.Millisecond)
	}
	var sum time.Duration
	for _, l := range lat {
		sum += l
	}
	r := result{
		Name: *name, URL: *url, Method: *method, Conns: *conns, Seconds: elapsed.Seconds(),
		Requests: len(lat), Errors: errs, NonOK: bad,
		RPS:   float64(len(lat)) / elapsed.Seconds(),
		P50Ms: pct(0.50), P90Ms: pct(0.90), P99Ms: pct(0.99), MaxMs: pct(1),
	}
	if len(lat) > 0 {
		r.MeanMs = float64(sum) / float64(len(lat)) / float64(time.Millisecond)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(r)
}
