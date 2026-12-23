package security_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The tests of the security foundation (P6-01): get_authorization_scheme_param, the
// 401 error of a scheme (make_not_authenticated_error) and the contract between a
// scheme and fastapi.ProvideSecurity. The expectations come from fastapi/security/
// (base.py, utils.py, http.py, api_key.py) of FastAPI 0.168.4; golden_test.go
// compares the same behaviour with what the real FastAPI answered.

func req(headers ...string) *fastapi.Request {
	r := httptest.NewRequest(http.MethodGet, "/?api_key=q1&api_key=q2", nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Add(headers[i], headers[i+1])
	}
	return fastapi.NewRequest(r)
}

func TestGetAuthorizationSchemeParam(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, scheme, param string }{
		{"", "", ""},
		{" ", "", ""},
		{"  ", "", ""},
		{"Bearer", "Bearer", ""},
		{"Bearer ", "Bearer", ""},
		{"Bearer  ", "Bearer", ""},
		{"Bearer token", "Bearer", "token"},
		{"bearer token", "bearer", "token"},
		{"BEARER token", "BEARER", "token"},
		{"Bearer   token  ", "Bearer", "token"},
		{"Bearer a b c", "Bearer", "a b c"},
		{" Bearer token", "", "Bearer token"},
		{"Bearer\ttoken", "Bearer\ttoken", ""},
		{"Bearer \ttoken\t", "Bearer", "token"},
		{"Bearer  token ", "Bearer", "token"},
		{"Bearer \x1ctoken\x1f", "Bearer", "token"},
		{"Bearer \u200btoken", "Bearer", "\u200btoken"}, // U+200B is not white space
		{"日本語 パラメータ", "日本語", "パラメータ"},
	} {
		scheme, param := security.GetAuthorizationSchemeParam(tc.in)
		if scheme != tc.scheme || param != tc.param {
			t.Errorf("GetAuthorizationSchemeParam(%q) = (%q, %q), want (%q, %q)", tc.in, scheme, param, tc.scheme, tc.param)
		}
	}
}

func TestNotAuthenticatedError(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		err       *fastapi.HTTPException
		challenge string
	}{
		{"HTTPBearer", security.DefaultHTTPBearer{}.MakeNotAuthenticatedError(), "Bearer"},
		{"APIKeyHeader", security.APIKeyHeader[string]{Name: "X-API-Key"}.MakeNotAuthenticatedError(), "APIKey"},
	} {
		if tc.err.StatusCode != http.StatusUnauthorized || tc.err.Detail != "Not authenticated" {
			t.Errorf("%s: %d %v, want 401 Not authenticated", tc.name, tc.err.StatusCode, tc.err.Detail)
		}
		if got := tc.err.Headers["WWW-Authenticate"]; got != tc.challenge {
			t.Errorf("%s: WWW-Authenticate = %q, want %q", tc.name, got, tc.challenge)
		}
	}
}

// The Go analogue of overriding make_not_authenticated_error in a subclass
// (docs/en/docs/how-to/authentication-error-status-code.md).
func TestNotAuthenticatedErrorOverride(t *testing.T) {
	t.Parallel()
	forbidden := func() *fastapi.HTTPException {
		return fastapi.NewHTTPException(http.StatusForbidden, "Not authenticated")
	}
	b := security.DefaultHTTPBearer{NotAuthenticatedError: forbidden}
	_, err := b.Authenticate(context.Background(), req())
	var he *fastapi.HTTPException
	if !errors.As(err, &he) || he.StatusCode != http.StatusForbidden {
		t.Fatalf("HTTPBearer error = %v, want 403", err)
	}
	k := security.APIKeyHeader[string]{Name: "X-API-Key", NotAuthenticatedError: forbidden}
	_, err = k.Authenticate(context.Background(), req())
	if !errors.As(err, &he) || he.StatusCode != http.StatusForbidden {
		t.Fatalf("APIKeyHeader error = %v, want 403", err)
	}
	// Every call builds a new exception: a handler may change its headers.
	e1, e2 := security.DefaultHTTPBearer{}.MakeNotAuthenticatedError(), security.DefaultHTTPBearer{}.MakeNotAuthenticatedError()
	e1.Headers["WWW-Authenticate"] = "changed"
	if e2.Headers["WWW-Authenticate"] != "Bearer" {
		t.Fatal("the default errors share their headers")
	}
}

func TestSchemeNameAndMetadata(t *testing.T) {
	t.Parallel()
	var _ security.Base = security.DefaultHTTPBearer{}
	var _ security.Base = security.APIKeyHeader[string]{}

	if got := (security.DefaultHTTPBearer{}).SecuritySchemeName(); got != "HTTPBearer" {
		t.Errorf("default name = %q", got)
	}
	if got := (security.DefaultHTTPBearer{SchemeName: "Mine"}).SecuritySchemeName(); got != "Mine" {
		t.Errorf("name = %q", got)
	}
	if got := (security.APIKeyHeader[string]{}).SecuritySchemeName(); got != "APIKeyHeader" {
		t.Errorf("default name = %q", got)
	}

	m, ok := security.DefaultHTTPBearer{BearerFormat: "JWT", Description: "d"}.OpenAPISecurityScheme().(*openapi.HTTPBearer)
	if !ok || m.BearerFormat != "JWT" || m.Description != "d" {
		t.Errorf("HTTPBearer model = %#v", m)
	}
	k, ok := security.APIKeyHeader[string]{Name: "X-Key", Description: "k"}.OpenAPISecurityScheme().(*openapi.APIKey)
	if !ok || k.In != openapi.APIKeyInHeader || k.Name != "X-Key" || k.Description != "k" {
		t.Errorf("APIKeyHeader model = %#v", k)
	}
	// A fresh model per call: the OpenAPI generator may not share state through it.
	a, b := security.DefaultHTTPBearer{}.OpenAPISecurityScheme(), security.DefaultHTTPBearer{}.OpenAPISecurityScheme()
	if a == b {
		t.Error("OpenAPISecurityScheme returned the same model twice")
	}
}

func TestHTTPBearerAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		s      security.DefaultHTTPBearer
		auth   []string // Authorization header values, in order
		want   *security.HTTPAuthorizationCredentials
		failed bool
	}{
		{"valid", security.DefaultHTTPBearer{}, []string{"Bearer tok"}, ptrTo(security.NewHTTPAuthorizationCredentials("Bearer", "tok")), false},
		{"scheme case is kept", security.DefaultHTTPBearer{}, []string{"bEaReR tok"}, ptrTo(security.NewHTTPAuthorizationCredentials("bEaReR", "tok")), false},
		{"first header wins", security.DefaultHTTPBearer{}, []string{"Bearer one", "Bearer two"}, ptrTo(security.NewHTTPAuthorizationCredentials("Bearer", "one")), false},
		{"missing", security.DefaultHTTPBearer{}, nil, nil, true},
		{"empty", security.DefaultHTTPBearer{}, []string{""}, nil, true},
		{"no credentials", security.DefaultHTTPBearer{}, []string{"Bearer"}, nil, true},
		{"wrong scheme", security.DefaultHTTPBearer{}, []string{"Basic abc"}, nil, true},
		{"missing, no error", security.DefaultHTTPBearer{DisableAutoError: true}, nil, nil, false},
		{"wrong scheme, no error", security.DefaultHTTPBearer{DisableAutoError: true}, []string{"Basic abc"}, nil, false},
	} {
		var hdr []string
		for _, v := range tc.auth {
			hdr = append(hdr, "Authorization", v)
		}
		got, err := tc.s.Authenticate(ctx, req(hdr...))
		if tc.failed {
			var he *fastapi.HTTPException
			if !errors.As(err, &he) || he.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s: err = %v, want a 401", tc.name, err)
			}
			if got != nil {
				t.Errorf("%s: got %+v with an error", tc.name, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: err = %v", tc.name, err)
		}
		if (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

type apiKey string

func TestAPIKeyHeaderAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := security.APIKeyHeader[apiKey]{Name: "X-API-Key"}
	got, err := s.Authenticate(ctx, req("x-api-key", "abc"))
	if err != nil || got != "abc" {
		t.Errorf("= %q, %v", got, err)
	}
	// The value is not trimmed, and the first header wins (Starlette: headers.get).
	got, _ = s.Authenticate(ctx, req("X-Api-Key", " a b ", "X-API-Key", "other"))
	if got != " a b " {
		t.Errorf("= %q", got)
	}
	for _, h := range [][]string{nil, {"X-API-Key", ""}, {"Authorization", "Bearer abc"}} {
		_, err = s.Authenticate(ctx, req(h...))
		var he *fastapi.HTTPException
		if !errors.As(err, &he) || he.StatusCode != http.StatusUnauthorized || he.Headers["WWW-Authenticate"] != "APIKey" {
			t.Errorf("headers %v: err = %v", h, err)
		}
	}
	opt := security.APIKeyHeader[apiKey]{Name: "X-API-Key", DisableAutoError: true}
	got, err = opt.Authenticate(ctx, req("X-API-Key", ""))
	if err != nil || got != "" {
		t.Errorf("optional = %q, %v", got, err)
	}
}

// A nil connection must not panic: the solver passes the request, but a scheme may be
// called by user code with whatever it has.
func TestAuthenticateWithoutConnection(t *testing.T) {
	t.Parallel()
	if _, err := (security.DefaultHTTPBearer{}).Authenticate(context.Background(), nil); err == nil {
		t.Error("HTTPBearer with no connection: want the not-authenticated error")
	}
	if got, err := (security.APIKeyHeader[string]{Name: "k", DisableAutoError: true}).Authenticate(context.Background(), nil); err != nil || got != "" {
		t.Errorf("APIKeyHeader with no connection = %q, %v", got, err)
	}
}

// The contract with fastapi.ProvideSecurity: a scheme registers, Build accepts it,
// and the models marshal in FastAPI's member order.
func TestSchemeRegisters(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{BearerFormat: "JWT", Description: "d"})
	fastapi.ProvideSecurity(app, security.APIKeyHeader[apiKey]{Name: "X-API-Key"})
	fastapi.Get(app, "/me", func(_ context.Context, in struct {
		Creds *security.HTTPAuthorizationCredentials `security:""`
		Key   apiKey                                 `security:""`
	}) (struct {
		Scheme string `json:"scheme"`
		Key    string `json:"key"`
	}, error) {
		return struct {
			Scheme string `json:"scheme"`
			Key    string `json:"key"`
		}{in.Creds.Scheme, string(in.Key)}, nil
	}, fastapi.Name("me"))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/me", nil)
	r.Header.Set("Authorization", "Bearer t")
	r.Header.Set("X-API-Key", "k")
	app.ServeHTTP(rec, r)
	if rec.Code != 200 || rec.Body.String() != `{"scheme":"Bearer","key":"k"}` {
		t.Fatalf("= %d %q", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/me", nil))
	if rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != "Bearer" || rec.Body.String() != `{"detail":"Not authenticated"}` {
		t.Fatalf("= %d %v %q", rec.Code, rec.Header(), rec.Body)
	}

	got, err := json.Marshal(security.DefaultHTTPBearer{BearerFormat: "JWT", Description: "d"}.OpenAPISecurityScheme())
	if err != nil || string(got) != `{"type":"http","description":"d","scheme":"bearer","bearerFormat":"JWT"}` {
		t.Errorf("HTTPBearer JSON = %s, %v", got, err)
	}
	got, err = json.Marshal(security.APIKeyHeader[apiKey]{Name: "X-API-Key", Description: "k"}.OpenAPISecurityScheme())
	if err != nil || string(got) != `{"type":"apiKey","description":"k","in":"header","name":"X-API-Key"}` {
		t.Errorf("APIKeyHeader JSON = %s, %v", got, err)
	}
}

func FuzzGetAuthorizationSchemeParam(f *testing.F) {
	for _, s := range []string{"", "Bearer token", "Bearer  ", " x", "a b c　", "\x1c \x1f", "\xff \xfe", "Basic a:b"} {
		f.Add(s)
	}
	isPySpace := func(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }
	f.Fuzz(func(t *testing.T, s string) {
		scheme, param := security.GetAuthorizationSchemeParam(s)
		if s == "" && (scheme != "" || param != "") {
			t.Fatalf("empty input gave (%q, %q)", scheme, param)
		}
		if strings.Contains(scheme, " ") {
			t.Fatalf("scheme %q of %q contains a space", scheme, s)
		}
		if param != strings.TrimFunc(param, isPySpace) {
			t.Fatalf("param %q of %q is not stripped", param, s)
		}
		// scheme and param are what str.partition(" ") and strip() give.
		before, after, _ := strings.Cut(s, " ")
		if s != "" && (scheme != before || param != strings.TrimFunc(after, isPySpace)) {
			t.Fatalf("(%q, %q) of %q, want (%q, %q)", scheme, param, s, before, strings.TrimFunc(after, isPySpace))
		}
	})
}

// A NotAuthenticatedError that returns nil must not turn into a typed nil error (which
// the solver would take for a failure with no message, or worse): the default 401 is
// used instead.
func TestNotAuthenticatedErrorReturningNil(t *testing.T) {
	t.Parallel()
	none := func() *fastapi.HTTPException { return nil }
	ctx := context.Background()
	for name, call := range map[string]func() error{
		"HTTPBearer": func() error {
			_, err := security.DefaultHTTPBearer{NotAuthenticatedError: none}.Authenticate(ctx, req())
			return err
		},
		"APIKeyHeader": func() error {
			_, err := security.APIKeyHeader[string]{Name: "X-API-Key", NotAuthenticatedError: none}.Authenticate(ctx, req())
			return err
		},
	} {
		err := call()
		var he *fastapi.HTTPException
		if !errors.As(err, &he) || he == nil || he.StatusCode != http.StatusUnauthorized || he.Headers["WWW-Authenticate"] == "" {
			t.Errorf("%s: err = %#v, want the default 401 with a challenge", name, err)
		}
	}
	if e := (security.DefaultHTTPBearer{NotAuthenticatedError: none}).MakeNotAuthenticatedError(); e == nil || e.StatusCode != 401 {
		t.Errorf("MakeNotAuthenticatedError = %v", e)
	}
}

// A typed nil connection (a nil *Request or *WebSocket in the interface) is the same
// as no connection: not authenticated, no panic.
func TestAuthenticateWithTypedNilConnection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, conn := range map[string]fastapi.HTTPConnection{
		"nil *Request":   (*fastapi.Request)(nil),
		"nil *WebSocket": (*fastapi.WebSocket)(nil),
	} {
		_, err := security.DefaultHTTPBearer{}.Authenticate(ctx, conn)
		var he *fastapi.HTTPException
		if !errors.As(err, &he) || he.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: HTTPBearer err = %v, want 401", name, err)
		}
		_, err = security.APIKeyHeader[string]{Name: "k"}.Authenticate(ctx, conn)
		if !errors.As(err, &he) || he.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s: APIKeyHeader err = %v, want 401", name, err)
		}
		if k, err := (security.APIKeyHeader[string]{Name: "k", DisableAutoError: true}).Authenticate(ctx, conn); err != nil || k != "" {
			t.Errorf("%s: optional = %q, %v", name, k, err)
		}
	}
}

// An APIKeyHeader without a Name is a misconfiguration: it must fail closed (every
// request is unauthenticated), never authenticate.
func TestAPIKeyHeaderWithoutName(t *testing.T) {
	t.Parallel()
	_, err := security.APIKeyHeader[string]{}.Authenticate(context.Background(), req("X-API-Key", "abc", "", "abc"))
	if err == nil {
		t.Fatal("a scheme without a Name authenticated a request")
	}
}

func FuzzHTTPBearerAuthenticate(f *testing.F) {
	for _, s := range []string{"", "Bearer tok", "bearer  tok  ", "Bearer", "Basic x", " Bearer tok", "BEARER \xa0x", "Bearer \x1c"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, authorization string, disable bool) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header["Authorization"] = []string{authorization}
		creds, err := security.DefaultHTTPBearer{DisableAutoError: disable}.Authenticate(context.Background(), fastapi.NewRequest(r))
		if creds != nil {
			if err != nil {
				t.Fatalf("credentials %+v and error %v", creds, err)
			}
			if creds.Credentials == "" || !strings.EqualFold(creds.Scheme, "bearer") {
				t.Fatalf("authenticated %q as %+v", authorization, creds)
			}
			return
		}
		if disable {
			if err != nil {
				t.Fatalf("DisableAutoError: err = %v", err)
			}
			return
		}
		var he *fastapi.HTTPException
		if !errors.As(err, &he) || he == nil || he.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%q: err = %v, want 401", authorization, err)
		}
	})
}

func FuzzAPIKeyHeaderAuthenticate(f *testing.F) {
	for _, s := range []string{"", "abc", " a ", "\xff", "a\x00b"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, value string, disable bool) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header["X-Api-Key"] = []string{value}
		key, err := security.APIKeyHeader[string]{Name: "X-API-Key", DisableAutoError: disable}.Authenticate(context.Background(), fastapi.NewRequest(r))
		if key != "" {
			if err != nil || key == "" {
				t.Fatalf("key %q, err %v", key, err)
			}
			return
		}
		if value != "" {
			t.Fatalf("a non-empty header %q gave no key (err %v)", value, err)
		}
		var he *fastapi.HTTPException
		if disable {
			if err != nil {
				t.Fatalf("DisableAutoError: err = %v", err)
			}
		} else if !errors.As(err, &he) || he == nil || he.StatusCode != http.StatusUnauthorized {
			t.Fatalf("err = %v, want 401", err)
		}
	})
}

// httptestRequestWithAuthorization sets the Authorization header value as it is, bypassing
// the checks of Header.Set, like a server that passes the raw header.
func httptestRequestWithAuthorization(v string) *fastapi.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if v != "" {
		r.Header["Authorization"] = []string{v}
	}
	return fastapi.NewRequest(r)
}

// latin1 is the header value as Starlette decodes it: one rune per byte.
func latin1(s string) string {
	r := make([]rune, len(s))
	for i := 0; i < len(s); i++ {
		r[i] = rune(s[i])
	}
	return string(r)
}
