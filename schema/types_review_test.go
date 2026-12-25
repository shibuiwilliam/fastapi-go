package schema

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/racecheck"
)

func TestSetElementKinds(t *testing.T) {
	t.Parallel()
	for _, typ := range []reflect.Type{
		reflect.TypeFor[Set[any]](), reflect.TypeFor[Set[*string]](), reflect.TypeFor[Set[[2]int]](), reflect.TypeFor[Set[struct{ A int }]](),
	} {
		if _, err := Compile(typ); err == nil {
			t.Errorf("Compile(%v) succeeded", typ)
		} else if !strings.Contains(err.Error(), "compare by value") {
			t.Errorf("Compile(%v) = %v", typ, err)
		}
	}
	for _, typ := range []reflect.Type{
		reflect.TypeFor[Set[string]](), reflect.TypeFor[Set[int8]](), reflect.TypeFor[Set[bool]](), reflect.TypeFor[Set[float64]](),
		reflect.TypeFor[Set[UUID]](), reflect.TypeFor[Set[Date]](), reflect.TypeFor[Set[TimeOfDay]](), reflect.TypeFor[Set[Email]](),
		reflect.TypeFor[Set[HTTPURL]](), reflect.TypeFor[Set[AnyURL]](),
	} {
		if _, err := Compile(typ); err != nil {
			t.Errorf("Compile(%v): %v", typ, err)
		}
	}
	// nested in a model, the error names the member
	type M struct {
		S Set[any] `json:"s"`
	}
	if _, err := Compile(reflect.TypeFor[M]()); err == nil || !strings.Contains(err.Error(), "S") {
		t.Errorf("Compile(M) = %v", err)
	}
}

func TestPortZeroOfAnUnknownScheme(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"ldap://h:0/x": "ldap://h:0/x", "ldap://h:389/x": "ldap://h:389/x", "x://h:/": "x://h/",
		"http://h:0/": "http://h:0/", "http://h:80/": "http://h/", "ws://h:80": "ws://h/",
	} {
		got, err := ParseAnyURL(in)
		if err != nil || string(got) != want {
			t.Errorf("ParseAnyURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestInvalidDateAndTimeAreNotWritten(t *testing.T) {
	t.Parallel()
	for _, v := range []any{
		Date{}, Date{2020, 2, 30}, Date{2020, 13, 1}, Date{0, 1, 1}, Date{10000, 1, 1}, Date{2021, 2, 29},
		TimeOfDay{Hour: 24}, TimeOfDay{Minute: 60}, TimeOfDay{Second: -1}, TimeOfDay{Microsecond: 1000000},
		TimeOfDay{HasOffset: true, Offset: 86400},
		struct {
			D Date `json:"d"`
		}{},
	} {
		if got, err := AppendJSON(nil, v); err == nil {
			t.Errorf("AppendJSON(%+v) = %s, want an error", v, got)
		}
		if got, err := AppendJSONable(nil, v); err == nil {
			t.Errorf("AppendJSONable(%+v) = %s, want an error", v, got)
		}
	}
	if got, err := AppendJSON(nil, Date{2020, 2, 29}); err != nil || string(got) != `"2020-02-29"` {
		t.Errorf("a leap day = %s, %v", got, err)
	}
	if got, err := AppendJSON(nil, TimeOfDay{23, 59, 59, 999999, true, -86399}); err != nil || string(got) != `"23:59:59.999999-23:59:59"` {
		t.Errorf("the largest time = %s, %v", got, err)
	}
}

func TestFullWidthDomains(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"http://ＬＯＣＡＬＨＯＳＴ/": "http://localhost/", "http://example。com/": "http://example.com/",
		"http://ｅｘａｍｐｌｅ．ｃｏｍ/": "http://example.com/", "http://exa｡mple.com": "http://exa.mple.com/",
	} {
		got, err := ParseHTTPURL(in)
		if err != nil || string(got) != want {
			t.Errorf("ParseHTTPURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

// refPunycode is RFC 3492 section 6.3 as written, quadratic in the number of distinct
// code points: the reference for the fast encoder.
func refPunycode(label string) string {
	rs := []rune(label)
	var out []byte
	for _, r := range rs {
		if r < 0x80 {
			out = append(out, byte(r))
		}
	}
	b := len(out)
	h := b
	if b > 0 {
		out = append(out, '-')
	}
	n, delta, bias := pcInitialN, 0, pcInitialBias
	for h < len(rs) {
		m := int(^uint(0) >> 1)
		for _, r := range rs {
			if int(r) >= n && int(r) < m {
				m = int(r)
			}
		}
		delta += (m - n) * (h + 1)
		n = m
		for _, r := range rs {
			if int(r) < n {
				delta++
			} else if int(r) == n {
				q := delta
				for k := pcBase; ; k += pcBase {
					t := min(max(k-bias, pcTMin), pcTMax)
					if q < t {
						break
					}
					out = append(out, pcDigit(t+(q-t)%(pcBase-t)))
					q = (q - t) / (pcBase - t)
				}
				out = append(out, pcDigit(q))
				bias = pcAdapt(delta, h+1, h == b)
				delta = 0
				h++
			}
		}
		delta++
		n++
	}
	return string(out)
}

func TestPunycodeMatchesReference(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"é", "bücher", "münchen", "日本語", "a日b本c語d", "ab😀cd😀", "ééééé", "-é-", "aé", "éa", "😀😀a😀b", "\u00e9\u0301x"} {
		if got, ok := punycodeEncode(s); !ok || got != refPunycode(s) {
			t.Errorf("punycodeEncode(%q) = %q, want %q", s, got, refPunycode(s))
		}
		if back, ok := punycodeDecode(refPunycode(s)); !ok || back != s {
			t.Errorf("punycodeDecode(%q) = %q, want %q", refPunycode(s), back, s)
		}
	}
	// random labels over a small alphabet, with repeats
	alphabet := []rune("abc-é日本😀ß0\u0301")
	seed := uint32(1)
	for range 400 {
		var b strings.Builder
		seed = seed*1664525 + 1013904223
		n := int(seed>>24)%20 + 1
		for range n {
			seed = seed*1664525 + 1013904223
			b.WriteRune(alphabet[int(seed>>16)%len(alphabet)])
		}
		s := b.String()
		if got, _ := punycodeEncode(s); got != refPunycode(s) {
			t.Fatalf("punycodeEncode(%q) = %q, want %q", s, got, refPunycode(s))
		}
	}
}

// distinctLabel is n distinct characters outside the surrogate range.
func distinctLabel(n int) string {
	var b strings.Builder
	for r, count := rune(0x4e00), 0; count < n; r++ {
		if r >= 0xd800 && r <= 0xdfff || r >= 0xff00 && r <= 0xffef {
			continue // surrogates, and the full-width forms that map to ASCII
		}
		b.WriteRune(r)
		count++
	}
	return b.String()
}

// notQuadratic runs measure at n and 2n and reports whether the time at 2n stays within
// maxRatio times the time at n (plus a small constant). A linear or n log n algorithm gives
// about 2, a quadratic one 4. A noisy runner can push one round over, so the check passes
// if any of a few rounds is within the limit: a quadratic algorithm fails every round.
func notQuadratic(t *testing.T, n int, maxRatio float64, measure func(n int) time.Duration) (ok bool, small, large time.Duration) {
	t.Helper()
	for range 4 {
		small, large = measure(n), measure(2*n)
		if float64(large) <= float64(small)*maxRatio+float64(5*time.Millisecond) {
			return true, small, large
		}
	}
	return false, small, large
}

func TestPunycodeIsNotQuadratic(t *testing.T) {
	t.Parallel()
	best := func(f func()) time.Duration {
		d := time.Hour
		for range 3 {
			start := time.Now()
			f()
			d = min(d, time.Since(start))
		}
		return d
	}
	const maxRatio = 3.0 // doubling the input: about 2 when it is not quadratic, 4 when it is
	if ok, small, large := notQuadratic(t, 50000, maxRatio, func(n int) time.Duration {
		label := distinctLabel(n)
		return best(func() {
			if _, ok := punycodeEncode(label); !ok {
				t.Error("punycodeEncode failed")
			}
		})
	}); !ok {
		t.Errorf("100000 characters took %v, 50000 took %v: more than %v times", large, small, maxRatio)
	}
	// the same through AnyURL parsing: twice the host, at most about twice the time
	if ok, small, large := notQuadratic(t, 50000, maxRatio, func(n int) time.Duration {
		url := "http://" + distinctLabel(n) + "/"
		return best(func() {
			if _, err := ParseAnyURL(url); err != nil {
				t.Errorf("ParseAnyURL = %v", err)
			}
		})
	}); !ok {
		t.Errorf("AnyURL host of 100000 characters took %v, of 50000 took %v: more than %v times", large, small, maxRatio)
	}
	// a request with 300,000 distinct characters in an AnyURL host
	host := distinctLabel(300000)
	done := make(chan error, 1)
	start := time.Now()
	go func() {
		_, err := ParseAnyURL("http://" + host + "/")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("ParseAnyURL = %v", err)
		}
		// A quadratic algorithm needs minutes here. The two-size comparison above is
		// the precise check; this limit is a backstop that leaves room for a loaded
		// CI runner and the race detector.
		if d := time.Since(start); d > racecheck.Scale(5*time.Second) {
			t.Errorf("300000 distinct characters took %v", d)
		}
	case <-time.After(racecheck.Scale(30 * time.Second)):
		t.Fatal("ParseAnyURL did not finish in time")
	}
}

func TestPunycodeOfLongRepeatedLabel(t *testing.T) {
	t.Parallel()
	label := strings.Repeat("é日", 100000)
	got, ok := punycodeEncode(label)
	if !ok || len(got) == 0 {
		t.Fatalf("punycodeEncode = %d bytes, %v", len(got), ok)
	}
}
