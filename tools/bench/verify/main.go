// Command verify sends every request of bench/scenarios.tsv to two servers
// and checks that they answer the same: the status, the media type, and the
// body (JSON compared as values, JSON Lines line by line, anything else byte
// for byte). It is the guard that makes the load comparison meaningful: two
// servers that do different work cannot be compared. Development only.
//
//	go run ./tools/bench/verify -a http://127.0.0.1:8001 -b http://127.0.0.1:8002 -scenarios bench/scenarios.tsv
//
// The exit status is 1 if any request differs. A difference only in the JSON
// text (key order, number spelling, whitespace) with equal values is reported
// as a note, and is a failure only with -strict.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"reflect"
	"strings"
	"time"
)

// scenario is one line of scenarios.tsv.
type scenario struct {
	Name, Kind, Method, Path, Body string
	Status                         int
}

// parseScenarios reads the TSV format: '#' lines are comments, fields are
// separated by TAB, an empty body is "-".
func parseScenarios(r io.Reader) ([]scenario, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var out []scenario
	for i, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 6 {
			return nil, fmt.Errorf("line %d: want 6 TAB-separated fields, got %d", i+1, len(f))
		}
		var st int
		if _, err := fmt.Sscanf(f[5], "%d", &st); err != nil {
			return nil, fmt.Errorf("line %d: bad status %q", i+1, f[5])
		}
		body := f[4]
		if body == "-" {
			body = ""
		}
		out = append(out, scenario{Name: f[0], Kind: f[1], Method: f[2], Path: f[3], Body: body, Status: st})
	}
	return out, nil
}

// response is what one server answered.
type response struct {
	Status      int
	ContentType string // media type only (no parameters)
	Charset     string
	Body        []byte
}

func fetch(c *http.Client, base string, sc scenario) (response, error) {
	var rd io.Reader
	if sc.Body != "" {
		rd = strings.NewReader(sc.Body)
	}
	req, err := http.NewRequest(sc.Method, strings.TrimRight(base, "/")+sc.Path, rd)
	if err != nil {
		return response{}, err
	}
	if sc.Body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Do(req)
	if err != nil {
		return response{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{}, err
	}
	mt, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return response{Status: resp.StatusCode, ContentType: mt, Charset: strings.ToLower(params["charset"]), Body: body}, nil
}

// outcome is the verdict for one scenario.
type outcome struct {
	Problems []string // differences that fail the check
	Notes    []string // differences that do not change the values
}

func decodeJSON(b []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("trailing data after the JSON value")
	}
	return v, nil
}

// jsonEqual compares two decoded values; json.Number compares by numeric
// value, so 10 and 10.0 are equal (the note below reports the spelling).
func jsonEqual(a, b any) bool {
	na, aok := a.(json.Number)
	nb, bok := b.(json.Number)
	if aok && bok {
		fa, ea := na.Float64()
		fb, eb := nb.Float64()
		return ea == nil && eb == nil && fa == fb
	}
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			w, ok := y[k]
			if !ok || !jsonEqual(v, w) {
				return false
			}
		}
		return true
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !jsonEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(a, b)
}

func summary(b []byte) string {
	if len(b) <= 120 {
		return string(b)
	}
	return fmt.Sprintf("%s... (%d bytes)", b[:120], len(b))
}

// compare reports how a and b differ for scenario sc. want is the status the
// scenario file expects of both.
func compare(sc scenario, a, b response) outcome {
	var o outcome
	if a.Status != sc.Status || b.Status != sc.Status {
		o.Problems = append(o.Problems, fmt.Sprintf("status: a=%d b=%d, scenario expects %d", a.Status, b.Status, sc.Status))
	}
	if a.ContentType != b.ContentType {
		o.Problems = append(o.Problems, fmt.Sprintf("content type: a=%q b=%q", a.ContentType, b.ContentType))
	}
	if a.Charset != b.Charset {
		o.Problems = append(o.Problems, fmt.Sprintf("charset: a=%q b=%q", a.Charset, b.Charset))
	}
	if bytes.Equal(a.Body, b.Body) {
		return o
	}
	switch a.ContentType {
	case "application/json":
		va, ea := decodeJSON(a.Body)
		vb, eb := decodeJSON(b.Body)
		switch {
		case ea != nil || eb != nil:
			o.Problems = append(o.Problems, fmt.Sprintf("body is not valid JSON (a: %v, b: %v)", ea, eb))
		case !jsonEqual(va, vb):
			o.Problems = append(o.Problems, fmt.Sprintf("JSON values differ:\n    a: %s\n    b: %s", summary(a.Body), summary(b.Body)))
		default:
			o.Notes = append(o.Notes, fmt.Sprintf("same JSON value, different text:\n    a: %s\n    b: %s", summary(a.Body), summary(b.Body)))
		}
	case "application/jsonl":
		la := bytes.Split(bytes.TrimRight(a.Body, "\n"), []byte("\n"))
		lb := bytes.Split(bytes.TrimRight(b.Body, "\n"), []byte("\n"))
		if len(la) != len(lb) {
			o.Problems = append(o.Problems, fmt.Sprintf("JSONL line count: a=%d b=%d", len(la), len(lb)))
			break
		}
		textDiffs := 0
		for i := range la {
			va, ea := decodeJSON(la[i])
			vb, eb := decodeJSON(lb[i])
			switch {
			case ea != nil || eb != nil:
				o.Problems = append(o.Problems, fmt.Sprintf("JSONL line %d is not valid JSON (a: %v, b: %v)", i, ea, eb))
				return o
			case !jsonEqual(va, vb):
				o.Problems = append(o.Problems, fmt.Sprintf("JSONL line %d differs:\n    a: %s\n    b: %s", i, la[i], lb[i]))
				return o
			case !bytes.Equal(la[i], lb[i]):
				textDiffs++
			}
		}
		if textDiffs > 0 {
			o.Notes = append(o.Notes, fmt.Sprintf("JSONL: %d of %d lines have the same value but different text (first: a=%s b=%s)", textDiffs, len(la), la[0], lb[0]))
		}
	default:
		o.Problems = append(o.Problems, fmt.Sprintf("body differs: a=%d bytes sha256=%x, b=%d bytes sha256=%x", len(a.Body), sha256.Sum256(a.Body), len(b.Body), sha256.Sum256(b.Body)))
	}
	return o
}

func main() {
	var (
		a      = flag.String("a", "", "base URL of the first server (e.g. the FastAPI app)")
		b      = flag.String("b", "", "base URL of the second server (e.g. the FastAPI Go app)")
		file   = flag.String("scenarios", "bench/scenarios.tsv", "scenario file")
		strict = flag.Bool("strict", false, "treat a difference in the JSON text alone as a failure")
	)
	flag.Parse()
	if *a == "" || *b == "" {
		fmt.Fprintln(os.Stderr, "verify: -a and -b are required")
		os.Exit(2)
	}
	f, err := os.Open(*file)
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		os.Exit(2)
	}
	scs, err := parseScenarios(f)
	f.Close()
	if err != nil {
		fmt.Fprintln(os.Stderr, "verify:", err)
		os.Exit(2)
	}
	c := &http.Client{Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	failed := 0
	for _, sc := range scs {
		ra, ea := fetch(c, *a, sc)
		rb, eb := fetch(c, *b, sc)
		if ea != nil || eb != nil {
			fmt.Printf("FAIL %-24s request error: a=%v b=%v\n", sc.Name, ea, eb)
			failed++
			continue
		}
		o := compare(sc, ra, rb)
		if *strict {
			o.Problems = append(o.Problems, o.Notes...)
			o.Notes = nil
		}
		status := "ok  "
		if len(o.Problems) > 0 {
			status = "FAIL"
			failed++
		}
		fmt.Printf("%s %-24s %s %s -> %d %s (%d bytes)\n", status, sc.Name, sc.Method, sc.Path, ra.Status, ra.ContentType, len(ra.Body))
		for _, p := range o.Problems {
			fmt.Printf("     problem: %s\n", p)
		}
		for _, n := range o.Notes {
			fmt.Printf("     note: %s\n", n)
		}
	}
	if failed > 0 {
		fmt.Printf("%d of %d requests differ\n", failed, len(scs))
		os.Exit(1)
	}
	fmt.Printf("all %d requests answer the same\n", len(scs))
}
