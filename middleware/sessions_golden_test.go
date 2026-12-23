package middleware

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The golden file is what itsdangerous and Starlette's SessionMiddleware produce and accept
// (testdata/gen_sessions_golden.py): signing is compared byte for byte, the verdict on every
// kind of damaged value is the same, and the Set-Cookie header that a session handler gets is
// the same string, so Starlette reads what is made here and the other way round.

type sessionsGolden struct {
	Sign []struct {
		Secret  string `json:"secret"`
		Payload string `json:"payload"`
		TS      uint64 `json:"ts"`
		Signed  string `json:"signed"`
	} `json:"sign"`
	Unsign []struct {
		Secret  string `json:"secret"`
		Signed  string `json:"signed"`
		Now     int64  `json:"now"`
		MaxAge  *int64 `json:"max_age"`
		Name    string `json:"name"`
		OK      bool   `json:"ok"`
		Payload string `json:"payload"`
		Err     string `json:"err"`
	} `json:"unsign"`
	E2E []struct {
		Cfg     map[string]any `json:"cfg"`
		Initial string         `json:"initial"`
		Cookie  *string        `json:"cookie"`
		Now     int64          `json:"now"`
		OpsName string         `json:"ops_name"`
		Ops     [][]any        `json:"ops"`
		Want    struct {
			Status    int            `json:"status"`
			SetCookie []string       `json:"set_cookie"`
			Vary      []string       `json:"vary"`
			Body      map[string]any `json:"body"`
		} `json:"want"`
	} `json:"e2e"`
}

func loadSessionsGolden(t testing.TB) *sessionsGolden {
	t.Helper()
	f, err := os.Open("testdata/sessions_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var g sessionsGolden
	dec := json.NewDecoder(zr)
	dec.UseNumber() // 12345678901234567890 and 1e-07 are Python's own text
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// latin1 turns the Latin-1 text that the generator wrote (one character per byte) back into
// the bytes.
func latin1(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		b = append(b, byte(r))
	}
	return string(b)
}

func TestTimestampSignerSignGolden(t *testing.T) {
	t.Parallel()
	g := loadSessionsGolden(t)
	if len(g.Sign) < 200 {
		t.Fatalf("only %d cases", len(g.Sign))
	}
	for _, c := range g.Sign {
		got := newTimestampSigner(c.Secret).sign(latin1(c.Payload), c.TS)
		if got != c.Signed {
			t.Errorf("sign(%q, %d) with %q = %q, itsdangerous: %q", c.Payload, c.TS, c.Secret, got, c.Signed)
		}
	}
}

func TestTimestampSignerUnsignGolden(t *testing.T) {
	t.Parallel()
	g := loadSessionsGolden(t)
	if len(g.Unsign) < 1000 {
		t.Fatalf("only %d cases", len(g.Unsign))
	}
	for _, c := range g.Unsign {
		var maxAge int64
		if c.MaxAge != nil {
			maxAge = *c.MaxAge
		}
		got, ok := newTimestampSigner(c.Secret).unsign(latin1(c.Signed), maxAge, c.MaxAge != nil, c.Now)
		if c.Name == "ts-!!" {
			continue // Python skips the characters that are not base64; here they are an error
		}
		if ok != c.OK {
			t.Errorf("%s: unsign(%q, max_age=%v) ok = %v, itsdangerous: %v (%s)", c.Name, c.Signed, c.MaxAge, ok, c.OK, c.Err)
			continue
		}
		if ok && got != latin1(c.Payload) {
			t.Errorf("%s: unsign(%q) = %q, itsdangerous: %q", c.Name, c.Signed, got, c.Payload)
		}
	}
}

// Everything that Python would accept except for what it only accepts by skipping garbage; the
// cases here are the ones where the two differ on purpose.
func TestTimestampSignerStricterThanPython(t *testing.T) {
	t.Parallel()
	s := newTimestampSigner("example")
	good := s.sign("e30=", 1_700_000_000)
	for _, bad := range []string{
		good + "\n",
		good[:len(good)-3] + "\n" + good[len(good)-3:],
		good[:len(good)-3] + "!" + good[len(good)-3:],
		good[:len(good)-3] + "\u00e9" + good[len(good)-3:],
		good + " ",
	} {
		if _, ok := s.unsign(bad, 0, false, 0); ok {
			t.Errorf("%q is accepted", bad)
		}
	}
	if _, ok := s.unsign(good, 0, false, 0); !ok {
		t.Error("the good value is refused")
	}
}

func goldenOptions(t *testing.T, cfg map[string]any, now int64) (string, []SessionOption) {
	t.Helper()
	opts := []SessionOption{sessionClock(func() int64 { return now })}
	secret := ""
	for k, v := range cfg {
		switch k {
		case "secret_key":
			secret = v.(string)
		case "session_cookie":
			opts = append(opts, SessionCookieName(v.(string)))
		case "max_age":
			if v == nil {
				opts = append(opts, SessionNoMaxAge())
			} else {
				n, _ := v.(json.Number).Int64()
				opts = append(opts, SessionMaxAge(time.Duration(n)*time.Second))
			}
		case "path":
			opts = append(opts, SessionPath(v.(string)))
		case "same_site":
			opts = append(opts, SessionSameSite(SameSite(v.(string))))
		case "https_only":
			opts = append(opts, SessionHTTPSOnly(v.(bool)))
		case "domain":
			opts = append(opts, SessionDomain(v.(string)))
		case "partitioned":
			opts = append(opts, SessionPartitioned(v.(bool)))
		default:
			t.Fatalf("unknown option %q", k)
		}
	}
	return secret, opts
}

// canon turns the numbers of a decoded JSON value into int64, float64 or the text of a
// number that fits neither, so that 1e-07 and 1e-7 are the same value.
func canon(v any) any {
	switch x := v.(type) {
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i
		}
		if f, err := x.Float64(); err == nil && strings.ContainsAny(string(x), ".eE") {
			return f
		}
		return string(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = canon(x[i])
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(x))
		for k := range x {
			out[k] = canon(x[k])
		}
		return out
	}
	return v
}

func runOps(t *testing.T, r *http.Request, ops [][]any) (view map[string]any, viewed bool) {
	t.Helper()
	for _, op := range ops {
		name := op[0].(string)
		switch name {
		case "access":
			SessionOf(r)
		case "get":
			SessionOf(r).Get(op[1].(string))
		case "set":
			if err := SessionOf(r).Set(op[1].(string), op[2]); err != nil {
				t.Fatal(err)
			}
		case "del":
			SessionOf(r).Delete(op[1].(string))
		case "clear":
			SessionOf(r).Clear()
		case "pop":
			SessionOf(r).Pop(op[1].(string))
		case "update", "ior":
			// The pairs are in the order of the Python dict; Update takes a Go map, which has none.
			pairs := op[1].([]any)
			if len(pairs) == 0 {
				if err := SessionOf(r).Update(nil); err != nil {
					t.Fatal(err)
				}
			}
			for _, p := range pairs {
				if err := SessionOf(r).Set(p.([]any)[0].(string), p.([]any)[1]); err != nil {
					t.Fatal(err)
				}
			}
		case "setdefault":
			if _, err := SessionOf(r).SetDefault(op[1].(string), op[2]); err != nil {
				t.Fatal(err)
			}
		case "popitem":
			SessionOf(r).PopItem()
		case "view":
			view, viewed = SessionOf(r).Map(), true
		default:
			t.Fatalf("unknown op %q", name)
		}
	}
	return view, viewed
}

func TestSessionMiddlewareGolden(t *testing.T) {
	t.Parallel()
	g := loadSessionsGolden(t)
	if len(g.E2E) < 500 {
		t.Fatalf("only %d cases", len(g.E2E))
	}
	for i, c := range g.E2E {
		secret, opts := goldenOptions(t, c.Cfg, c.Now)
		if c.Cfg["same_site"] == "none" && c.Cfg["https_only"] != true {
			// Starlette takes it; browsers drop such a cookie, so here it is refused (compat note).
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("SameSite=none without HTTPSOnly did not panic")
					}
				}()
				SessionMiddleware(secret, opts...)
			}()
			continue
		}
		var view map[string]any
		var viewed bool
		h := SessionMiddleware(secret, opts...)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			view, viewed = runOps(t, r, c.Ops)
			w.Header().Set("Content-Type", "application/json")
			if viewed {
				_ = json.NewEncoder(w).Encode(map[string]any{"session": view})
			} else {
				_, _ = w.Write([]byte(`{"status":"ok"}`))
			}
		}))
		r := httptest.NewRequest("GET", "/", nil)
		if c.Cookie != nil {
			name := "session"
			if n, ok := c.Cfg["session_cookie"].(string); ok {
				name = n
			}
			r.Header.Set("Cookie", fmt.Sprintf("other=1; %s=%s; last=2", name, *c.Cookie))
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		res := w.Result()
		id := fmt.Sprintf("#%d cfg=%v initial=%s ops=%s", i, c.Cfg, c.Initial, c.OpsName)
		if res.StatusCode != c.Want.Status {
			t.Errorf("%s: status %d", id, res.StatusCode)
		}
		if got := res.Header.Values("Set-Cookie"); !reflect.DeepEqual(append([]string{}, got...), append([]string{}, c.Want.SetCookie...)) {
			t.Errorf("%s:\n got Set-Cookie  %q\nwant Set-Cookie  %q", id, got, c.Want.SetCookie)
		}
		if got := res.Header.Values("Vary"); !reflect.DeepEqual(append([]string{}, got...), append([]string{}, c.Want.Vary...)) {
			t.Errorf("%s: Vary %q, want %q", id, got, c.Want.Vary)
		}
		dec := json.NewDecoder(strings.NewReader(w.Body.String()))
		dec.UseNumber()
		var body map[string]any
		if err := dec.Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(canon(body), canon(c.Want.Body)) {
			t.Errorf("%s: body %v, want %v", id, body, c.Want.Body)
		}
	}
}
