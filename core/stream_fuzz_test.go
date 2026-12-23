package core

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"
	"unicode/utf8"
)

// FuzzStreamLine checks the line of an untyped JSON Lines item (json.dumps's format):
// it is one line, plain ASCII, valid JSON, and it reads back as the item, with NaN and
// the infinities as null and invalid UTF-8 as U+FFFD.
func FuzzStreamLine(f *testing.F) {
	f.Add("plain", 1.5)
	f.Add("Café ☕ 😀  ", 1e-5)
	f.Add("quote \" back \\ nl \n tab \t del \x7f ctl \x01", math.NaN())
	f.Add("\xff\xfe invalid \xed\xa0\x80", math.Inf(-1))
	f.Add("", 1e16)
	p := &routePlan{label: "GET /fuzz", stream: &streamPlan{}}
	f.Fuzz(func(t *testing.T, s string, x float64) {
		type item struct {
			S string    `json:"s"`
			F float64   `json:"f"`
			L []float64 `json:"l"`
			M map[string]string
		}
		in := item{S: s, F: x, L: []float64{x, 1}, M: map[string]string{s: s}}
		line, err := p.jsonlLine(in)
		if err != nil {
			t.Fatalf("jsonlLine(%+v): %v", in, err)
		}
		if line[len(line)-1] != '\n' || bytes.IndexByte(line, '\n') != len(line)-1 {
			t.Fatalf("not one line: %q", line)
		}
		for _, c := range line {
			if c >= utf8.RuneSelf {
				t.Fatalf("non-ASCII byte in %q", line)
			}
		}
		var got struct {
			S string     `json:"s"`
			F *float64   `json:"f"`
			L []*float64 `json:"l"`
			M map[string]string
		}
		if err := json.Unmarshal(line, &got); err != nil {
			t.Fatalf("not JSON: %v\n%q", err, line)
		}
		want := string([]rune(s)) // every invalid byte becomes U+FFFD
		if got.S != want || got.M[want] != want {
			t.Fatalf("string = %q (map %q), want %q", got.S, got.M, want)
		}
		if math.IsNaN(x) || math.IsInf(x, 0) {
			if got.F != nil || got.L[0] != nil {
				t.Fatalf("non-finite float %v is not null: %q", x, line)
			}
		} else if got.F == nil || *got.F != x {
			t.Fatalf("float = %v, want %v", got.F, x)
		}
	})
}
