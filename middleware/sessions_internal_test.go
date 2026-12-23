package middleware

import (
	"encoding/base64"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// loadedSession is a Session that holds entries and has not been used (Starlette: Session({...})).
func loadedSession(kv ...any) *Session {
	s := &Session{loaded: true}
	for i := 0; i < len(kv); i += 2 {
		s.entries = append(s.entries, sessionEntry{kv[i].(string), kv[i+1]})
	}
	return s
}

// test_session_tracks_modification.
func TestSessionTracksModification(t *testing.T) {
	t.Parallel()
	type flags struct{ modified, accessed bool }
	for name, tt := range map[string]struct {
		do   func(s *Session)
		want flags
	}{
		"set":                 {func(s *Session) { _ = s.Set("c", "3") }, flags{true, true}},
		"del":                 {func(s *Session) { s.Delete("a") }, flags{true, true}},
		"clear":               {func(s *Session) { s.Clear() }, flags{true, true}},
		"pop existing":        {func(s *Session) { s.Pop("a") }, flags{true, true}},
		"pop missing":         {func(s *Session) { s.Pop("missing") }, flags{false, false}},
		"setdefault missing":  {func(s *Session) { _, _ = s.SetDefault("b", "2") }, flags{true, true}},
		"setdefault existing": {func(s *Session) { _, _ = s.SetDefault("a", "2") }, flags{false, false}},
		"update":              {func(s *Session) { _ = s.Update(map[string]any{"a": "1"}) }, flags{true, true}},
		"update empty":        {func(s *Session) { _ = s.Update(nil) }, flags{true, true}},
		"popitem":             {func(s *Session) { s.PopItem() }, flags{true, true}},
		"reads":               {func(s *Session) { s.Get("a"); s.Len(); s.Keys(); s.Map() }, flags{false, false}},
		"failed set":          {func(s *Session) { _ = s.Set("a", make(chan int)) }, flags{false, false}},
	} {
		s := loadedSession("a", "1")
		tt.do(s)
		if got := (flags{s.Modified(), s.Accessed()}); got != tt.want {
			t.Errorf("%s: modified/accessed = %v, want %v", name, got, tt.want)
		}
	}
	if s := loadedSession(); func() bool { _, _, ok := s.PopItem(); return ok }() || s.Modified() {
		t.Error("popitem of an empty session changed it")
	}
}

func TestNormalizeSessionValue(t *testing.T) {
	t.Parallel()
	big1, _ := new(big.Int).SetString("123456789012345678901234567890", 10)
	for _, tt := range []struct {
		in, want any
	}{
		{nil, nil}, {true, true}, {"s", "s"}, {3, int64(3)}, {int8(-3), int64(-3)}, {uint(5), int64(5)},
		{uint64(math.MaxUint64), new(big.Int).SetUint64(math.MaxUint64)}, {1.5, 1.5}, {float32(0.5), 0.5},
		{json.Number("12"), int64(12)}, {json.Number("1.5"), 1.5}, {json.Number("123456789012345678901234567890"), big1},
		{[]string{"a"}, []any{"a"}}, {map[string]int{"a": 1}, map[string]any{"a": int64(1)}},
		{[]any{1, []any{2.5}}, []any{int64(1), []any{2.5}}},
		{struct {
			A int `json:"a"`
		}{1}, map[string]any{"a": int64(1)}},
	} {
		got, err := normalizeSessionValue(tt.in, 0)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("normalize(%#v) = %#v, %v; want %#v", tt.in, got, err, tt.want)
		}
	}
	loop := map[string]any{}
	loop["me"] = loop
	for _, bad := range []any{math.NaN(), math.Inf(1), make(chan int), loop, json.Number("nope"), json.Number("1e999"), []any{json.Number("-1e999")}} {
		if _, err := normalizeSessionValue(bad, 0); err == nil {
			t.Errorf("normalize(%T %v) did not fail", bad, bad)
		}
	}
}

// A cookie that is signed but whose payload is not a session: the empty one, not an error.
func TestSessionIgnoresSignedGarbage(t *testing.T) {
	t.Parallel()
	signer := newTimestampSigner("secret")
	for name, payload := range map[string]string{
		"not base64": "***", "not json": base64.StdEncoding.EncodeToString([]byte("{")),
		"array": base64.StdEncoding.EncodeToString([]byte("[1]")), "string": base64.StdEncoding.EncodeToString([]byte(`"x"`)),
		"null": base64.StdEncoding.EncodeToString([]byte("null")), "nan": base64.StdEncoding.EncodeToString([]byte(`{"a": NaN}`)),
		"infinity": base64.StdEncoding.EncodeToString([]byte(`{"a": [1e999]}`)),
		"bad utf8": base64.StdEncoding.EncodeToString([]byte("{\"a\": \"\xff\"}")), "empty": "",
		"deep": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("[", 20000))),
	} {
		var n = -1
		h := SessionMiddleware("secret", sessionClock(func() int64 { return 1000 }))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			n = SessionOf(r).Len()
		}))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Cookie", "session="+signer.sign(payload, 1000))
		h.ServeHTTP(httptest.NewRecorder(), r)
		if n != 0 {
			t.Errorf("%s: %d keys", name, n)
		}
	}
	// An unpadded base64 payload is accepted as well.
	var got any
	h := SessionMiddleware("secret", sessionClock(func() int64 { return 1000 }))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, _ = SessionOf(r).Get("a")
	}))
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Cookie", "session="+signer.sign(base64.RawStdEncoding.EncodeToString([]byte(`{"a": 1}`)), 1000))
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got != int64(1) {
		t.Errorf("got %v", got)
	}
}

// The age is judged at the clock of the middleware: expired, valid and from the future.
func TestSessionAgeLimits(t *testing.T) {
	t.Parallel()
	signer := newTimestampSigner("secret")
	payload := base64.StdEncoding.EncodeToString([]byte(`{"a": 1}`))
	for _, tt := range []struct {
		name   string
		signed int64
		now    int64
		opts   []SessionOption
		valid  bool
	}{
		{"fresh", 1000, 1000, nil, true},
		{"one second old", 999, 1000, nil, true},
		{"at the limit", 2_000_000 - 14*24*3600, 2_000_000, nil, true},
		{"just expired", 2_000_000 - 14*24*3600 - 1, 2_000_000, nil, false},
		{"from the future", 1001, 1000, nil, false},
		{"future with no max age", 1001, 1000, []SessionOption{SessionNoMaxAge()}, true},
		{"very old with no max age", 0, 1 << 40, []SessionOption{SessionNoMaxAge()}, true},
		{"max age 0, same second", 1000, 1000, []SessionOption{SessionMaxAge(0)}, true},
		{"max age 0, next second", 1000, 1001, []SessionOption{SessionMaxAge(0)}, false},
		{"max age -1", 1000, 1000, []SessionOption{SessionMaxAge(-1e9)}, false},
	} {
		var n int
		opts := append([]SessionOption{sessionClock(func() int64 { return tt.now })}, tt.opts...)
		h := SessionMiddleware("secret", opts...)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { n = SessionOf(r).Len() }))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Cookie", "session="+signer.sign(payload, uint64(tt.signed)))
		h.ServeHTTP(httptest.NewRecorder(), r)
		if (n == 1) != tt.valid {
			t.Errorf("%s: valid = %v, want %v", tt.name, n == 1, tt.valid)
		}
	}
}

func TestAppendPyJSON(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		in   any
		want string
	}{
		{nil, `null`}, {true, `true`}, {"a\"b\\c\n\r\t\b\f\x01\x7f", `"a\"b\\c\n\r\t\b\f\u0001\u007f"`},
		{"\u00e9\u4e2d\U0001F600", "\"\\u00e9\\u4e2d\\ud83d\\ude00\""}, {int64(-5), `-5`}, {1.5, `1.5`}, {2.0, `2.0`}, {1e-7, `1e-07`},
		{1e16, `1e+16`}, {[]any{int64(1), "a", nil}, `[1, "a", null]`}, {[]any{}, `[]`}, {map[string]any{}, `{}`},
		{map[string]any{"b": int64(1), "a": []any{}}, `{"a": [], "b": 1}`},
		{new(big.Int).SetUint64(math.MaxUint64), `18446744073709551615`},
	} {
		got, err := appendPyJSON(nil, tt.in)
		if err != nil || string(got) != tt.want {
			t.Errorf("appendPyJSON(%#v) = %s, %v; want %s", tt.in, got, err, tt.want)
		}
	}
	if _, err := appendPyJSON(nil, math.NaN()); err == nil {
		t.Error("NaN")
	}
	if _, err := appendPyJSON(nil, make(chan int)); err == nil {
		t.Error("chan")
	}
}

func FuzzTimestampSigner(f *testing.F) {
	s := newTimestampSigner("fuzz-secret")
	for _, v := range []string{"", "a", "e30=", "a.b.c", "..", "x"} {
		f.Add(v, uint64(0), s.sign(v, 5))
		f.Add(v, uint64(1<<63), "garbage")
	}
	f.Add("v", uint64(7), "v.B.sig")
	f.Fuzz(func(t *testing.T, value string, ts uint64, signed string) {
		// Whatever is signed is read back, with or without a limit that it meets.
		got, ok := s.unsign(s.sign(value, ts), 0, false, 0)
		if !ok || got != value {
			t.Fatalf("round trip of %q at %d: %q %v", value, ts, got, ok)
		}
		if ts <= math.MaxInt64 {
			if got, ok = s.unsign(s.sign(value, ts), 10, true, int64(ts)+10); !ok || got != value {
				t.Fatalf("round trip with a limit: %q %v", got, ok)
			}
			if _, ok = s.unsign(s.sign(value, ts), 10, true, int64(ts)+11); ok {
				t.Fatal("an expired value was accepted")
			}
		}
		// Anything else does not panic, and only a value signed with the key is ever accepted.
		if v, ok := s.unsign(signed, 100, true, 1000); ok && s.sign(v, 0) == "" {
			t.Fatal("unreachable")
		}
		if _, ok := newTimestampSigner("another-secret").unsign(s.sign(value, ts), 0, false, 0); ok {
			t.Fatal("a value signed with another secret was accepted")
		}
	})
}

// FuzzSessionCookie: any Cookie header is the empty session or a valid one; nothing panics, and
// a session is written back only if it was changed.
func FuzzSessionCookie(f *testing.F) {
	s := newTimestampSigner("fuzz-secret")
	good := s.sign(base64.StdEncoding.EncodeToString([]byte(`{"a": 1}`)), 1000)
	for _, v := range []string{"session=" + good, "session=", "session=x.y.z", "a=b; session=" + good + "; c", "session=" + good + "; session=junk", `session="` + good + `"`, ";;;", "=", "session"} {
		f.Add(v)
	}
	h := SessionMiddleware("fuzz-secret", sessionClock(func() int64 { return 1000 }))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s := SessionOf(r)
		_ = s.Len()
		_ = s.Map()
	}))
	f.Fuzz(func(t *testing.T, cookie string) {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header["Cookie"] = []string{cookie}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if len(w.Header().Values("Set-Cookie")) != 0 {
			t.Fatalf("a session that was only read sent %q", w.Header().Values("Set-Cookie"))
		}
	})
}

// FuzzSessionValues: a value that Set takes is written in a way that parses back to the same value.
func FuzzSessionValues(f *testing.F) {
	f.Add(`{"a": [1, 2.5, "xé😀", null, true, {"b": {}}]}`)
	f.Add(`"\u0000\u001f\u007f"`)
	f.Add(`12345678901234567890`)
	f.Add(`-0.0`)
	f.Fuzz(func(t *testing.T, text string) {
		var v any
		dec := json.NewDecoder(strings.NewReader(text))
		dec.UseNumber()
		if dec.Decode(&v) != nil {
			return
		}
		s := &Session{loaded: true}
		if err := s.Set("k", v); err != nil {
			return
		}
		want, _ := s.Get("k")
		out, err := appendPyJSON(nil, want)
		if err != nil {
			t.Fatalf("a stored value cannot be written: %v", err)
		}
		var back any
		d := json.NewDecoder(strings.NewReader(string(out)))
		d.UseNumber()
		if err := d.Decode(&back); err != nil {
			t.Fatalf("%s is not JSON: %v", out, err)
		}
		again := &Session{loaded: true}
		if err := again.Set("k", back); err != nil {
			t.Fatal(err)
		}
		got, _ := again.Get("k")
		if !reflect.DeepEqual(canonValue(got), canonValue(want)) {
			t.Fatalf("%v became %v through %s", want, got, out)
		}
	})
}

// canonValue makes big integers comparable.
func canonValue(v any) any {
	switch x := v.(type) {
	case *big.Int:
		return x.String()
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = canonValue(x[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k := range x {
			out[k] = canonValue(x[k])
		}
		return out
	}
	return v
}

// FuzzSessionSignedPayload: whatever a validly signed cookie holds, the session is read, changed
// and written back without a panic, and what is written is read back (the commit of a value that
// came from a cookie cannot fail).
func FuzzSessionSignedPayload(f *testing.F) {
	for _, v := range []string{`{}`, `{"a": 1}`, `{"a": [1e999]}`, `{"a": 1e400}`, `{"a": "\ud800"}`, `[1]`, `{"a": {"b": {"c": [null, true, 1.5, 12345678901234567890]}}}`, "{\"a\": \"\xff\"}", `{"a": NaN}`, ``} {
		f.Add(v, true)
		f.Add(v, false)
	}
	signer := newTimestampSigner("fuzz-secret")
	clock := sessionClock(func() int64 { return 1000 })
	f.Fuzz(func(t *testing.T, payload string, std bool) {
		enc := base64.StdEncoding
		if !std {
			enc = base64.RawStdEncoding
		}
		var seen *Session
		h := SessionMiddleware("fuzz-secret", clock)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = SessionOf(r)
			_ = seen.Len()
			_ = seen.Set("added", "x")
		}))
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Cookie", "session="+signer.sign(enc.EncodeToString([]byte(payload)), 1000))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r) // the commit panics if a value cannot be written
		cookies := w.Header().Values("Set-Cookie")
		if len(cookies) != 1 {
			t.Fatalf("Set-Cookie %q", cookies)
		}
		// What was written is a session again, with the key that was added.
		value := strings.SplitN(strings.SplitN(cookies[0], ";", 2)[0], "=", 2)[1]
		r2 := httptest.NewRequest("GET", "/", nil)
		r2.Header.Set("Cookie", "session="+value)
		var got any
		SessionMiddleware("fuzz-secret", clock)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got, _ = SessionOf(r).Get("added")
		})).ServeHTTP(httptest.NewRecorder(), r2)
		if got != "x" {
			t.Fatalf("read back %v from %q", got, cookies[0])
		}
	})
}
