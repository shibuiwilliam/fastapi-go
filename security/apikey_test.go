package security_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The tests of APIKeyQuery and APIKeyCookie (P6-02). The expectations come from
// fastapi/security/api_key.py of FastAPI 0.168.4 (APIKeyBase.check_api_key: an empty value
// is a missing one) and tests/test_security_api_key_{query,cookie}*.py; golden_test.go
// compares the same behaviour with what the real FastAPI answered.

func isUnauthorized(err error, challenge string) bool {
	var he *fastapi.HTTPException
	return errors.As(err, &he) && he != nil && he.StatusCode == http.StatusUnauthorized &&
		he.Detail == "Not authenticated" && he.Headers["WWW-Authenticate"] == challenge
}

func TestAPIKeyQueryAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		target string
		want   apiKey
		fail   bool
	}{
		{"present", "/?api_key=abc", "abc", false},
		{"percent and plus", "/?api_key=a%20b%2Bc+d", "a b+c d", false},
		{"the last value wins", "/?api_key=a&api_key=b", "b", false},
		{"an empty last value is missing", "/?api_key=a&api_key=", "", true},
		{"an empty first value is not", "/?api_key=&api_key=b", "b", false},
		{"empty", "/?api_key=", "", true},
		{"no value", "/?api_key", "", true},
		{"absent", "/", "", true},
		{"the name is case sensitive", "/?API_KEY=abc", "", true},
		{"another name", "/?token=abc", "", true},
		{"not trimmed", "/?api_key=%20abc%20", " abc ", false},
		{"utf-8", "/?api_key=%E3%81%82", "あ", false},
	} {
		r := fastapi.NewRequest(httptest.NewRequest(http.MethodGet, tc.target, nil))
		got, err := security.APIKeyQuery[apiKey]{Name: "api_key"}.Authenticate(ctx, r)
		if tc.fail {
			if !isUnauthorized(err, "APIKey") || got != "" {
				t.Errorf("%s: = %q, %v; want 401 APIKey", tc.name, got, err)
			}
			// auto_error=False: the zero value, no error.
			got, err = security.APIKeyQuery[apiKey]{Name: "api_key", DisableAutoError: true}.Authenticate(ctx, r)
			if err != nil || got != "" {
				t.Errorf("%s: optional = %q, %v", tc.name, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: = %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestAPIKeyCookieAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name   string
		cookie []string // Cookie header values
		want   apiKey
		fail   bool
	}{
		{"present", []string{"session=abc"}, "abc", false},
		{"among others", []string{"a=1; session=abc; b=2"}, "abc", false},
		{"quoted", []string{`session="a b"`}, "a b", false},
		{"the last wins", []string{"session=abc; session=def"}, "def", false},
		{"in two headers", []string{"session=abc", "session=def"}, "def", false},
		{"empty", []string{"session="}, "", true},
		{"empty quotes", []string{`session=""`}, "", true},
		{"no value", []string{"session"}, "", true},
		{"absent", nil, "", true},
		{"another cookie", []string{"other=1"}, "", true},
		{"the name is case sensitive", []string{"Session=abc"}, "", true},
		{"not decoded", []string{"session=a%20b"}, "a%20b", false},
	} {
		var hdr []string
		for _, c := range tc.cookie {
			hdr = append(hdr, "Cookie", c)
		}
		r := req(hdr...)
		got, err := security.APIKeyCookie[apiKey]{Name: "session"}.Authenticate(ctx, r)
		if tc.fail {
			if !isUnauthorized(err, "APIKey") || got != "" {
				t.Errorf("%s: = %q, %v; want 401 APIKey", tc.name, got, err)
			}
			got, err = security.APIKeyCookie[apiKey]{Name: "session", DisableAutoError: true}.Authenticate(ctx, r)
			if err != nil || got != "" {
				t.Errorf("%s: optional = %q, %v", tc.name, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: = %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}

// A key in another place is not a key: the three schemes of one name do not see each
// other's input.
func TestAPIKeyLocationsAreSeparate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := fastapi.NewRequest(func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/?key=q", nil)
		r.Header.Set("X-Key", "h")
		r.Header.Set("Cookie", "key=c")
		return r
	}())
	q, _ := security.APIKeyQuery[apiKey]{Name: "key"}.Authenticate(ctx, r)
	h, _ := security.APIKeyHeader[apiKey]{Name: "X-Key"}.Authenticate(ctx, r)
	c, _ := security.APIKeyCookie[apiKey]{Name: "key"}.Authenticate(ctx, r)
	if q != "q" || h != "h" || c != "c" {
		t.Errorf("query %q header %q cookie %q", q, h, c)
	}
	// The query scheme does not read the cookie of that name, nor the cookie scheme the query.
	if _, err := (security.APIKeyQuery[apiKey]{Name: "X-Key"}).Authenticate(ctx, r); err == nil {
		t.Error("APIKeyQuery read a header")
	}
	if _, err := (security.APIKeyCookie[apiKey]{Name: "X-Key"}).Authenticate(ctx, r); err == nil {
		t.Error("APIKeyCookie read a header")
	}
}

func TestAPIKeyQueryCookieMetadata(t *testing.T) {
	t.Parallel()
	var _ security.Base = security.APIKeyQuery[string]{}
	var _ security.Base = security.APIKeyCookie[string]{}
	if got := (security.APIKeyQuery[string]{}).SecuritySchemeName(); got != "APIKeyQuery" {
		t.Errorf("default query name = %q", got)
	}
	if got := (security.APIKeyCookie[string]{}).SecuritySchemeName(); got != "APIKeyCookie" {
		t.Errorf("default cookie name = %q", got)
	}
	if got := (security.APIKeyCookie[string]{SchemeName: "S"}).SecuritySchemeName(); got != "S" {
		t.Errorf("name = %q", got)
	}
	q, ok := security.APIKeyQuery[string]{Name: "k", Description: "d"}.OpenAPISecurityScheme().(*openapi.APIKey)
	if !ok || q.In != openapi.APIKeyInQuery || q.Name != "k" || q.Description != "d" {
		t.Errorf("query model = %#v", q)
	}
	c, ok := security.APIKeyCookie[string]{Name: "k", Description: "d"}.OpenAPISecurityScheme().(*openapi.APIKey)
	if !ok || c.In != openapi.APIKeyInCookie || c.Name != "k" || c.Description != "d" {
		t.Errorf("cookie model = %#v", c)
	}
	// A fresh model per call.
	if a, b := (security.APIKeyQuery[string]{}).OpenAPISecurityScheme(), (security.APIKeyQuery[string]{}).OpenAPISecurityScheme(); a == b {
		t.Error("the same model twice")
	}
}

func TestAPIKeyQueryCookieNotAuthenticatedError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	forbidden := func() *fastapi.HTTPException {
		return fastapi.NewHTTPException(http.StatusForbidden, "Not authenticated")
	}
	none := func() *fastapi.HTTPException { return nil }
	for name, call := range map[string]func(f func() *fastapi.HTTPException) error{
		"query": func(f func() *fastapi.HTTPException) error {
			_, err := security.APIKeyQuery[string]{Name: "k", NotAuthenticatedError: f}.Authenticate(ctx, req())
			return err
		},
		"cookie": func(f func() *fastapi.HTTPException) error {
			_, err := security.APIKeyCookie[string]{Name: "k", NotAuthenticatedError: f}.Authenticate(ctx, req())
			return err
		},
	} {
		var he *fastapi.HTTPException
		if err := call(forbidden); !errors.As(err, &he) || he.StatusCode != http.StatusForbidden {
			t.Errorf("%s: err = %v, want 403", name, err)
		}
		if err := call(none); !isUnauthorized(err, "APIKey") {
			t.Errorf("%s: a nil error function gave %v, want the default 401", name, err)
		}
		if err := call(nil); !isUnauthorized(err, "APIKey") {
			t.Errorf("%s: err = %v, want the default 401", name, err)
		}
	}
	if e := (security.APIKeyQuery[string]{}).MakeNotAuthenticatedError(); e == nil || e.StatusCode != 401 {
		t.Errorf("query MakeNotAuthenticatedError = %v", e)
	}
	if e := (security.APIKeyCookie[string]{}).MakeNotAuthenticatedError(); e == nil || e.StatusCode != 401 {
		t.Errorf("cookie MakeNotAuthenticatedError = %v", e)
	}
}

// No connection, a typed nil connection and a scheme without a Name are all
// unauthenticated and must not panic.
func TestAPIKeyQueryCookieFailClosed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, conn := range map[string]fastapi.HTTPConnection{
		"nil":            nil,
		"nil *Request":   (*fastapi.Request)(nil),
		"nil *WebSocket": (*fastapi.WebSocket)(nil),
	} {
		if _, err := (security.APIKeyQuery[string]{Name: "k"}).Authenticate(ctx, conn); !isUnauthorized(err, "APIKey") {
			t.Errorf("%s: query err = %v", name, err)
		}
		if _, err := (security.APIKeyCookie[string]{Name: "k"}).Authenticate(ctx, conn); !isUnauthorized(err, "APIKey") {
			t.Errorf("%s: cookie err = %v", name, err)
		}
		if k, err := (security.APIKeyCookie[string]{Name: "k", DisableAutoError: true}).Authenticate(ctx, conn); k != "" || err != nil {
			t.Errorf("%s: optional cookie = %q, %v", name, k, err)
		}
	}
	// A request that has a key with the empty name must not authenticate a scheme without a Name.
	r := fastapi.NewRequest(func() *http.Request {
		r := httptest.NewRequest(http.MethodGet, "/?=x", nil)
		r.Header.Set("Cookie", "=y")
		return r
	}())
	if _, err := (security.APIKeyQuery[string]{}).Authenticate(ctx, r); err == nil {
		t.Error("APIKeyQuery without a Name authenticated a request")
	}
	if _, err := (security.APIKeyCookie[string]{}).Authenticate(ctx, r); err == nil {
		t.Error("APIKeyCookie without a Name authenticated a request")
	}
}

func FuzzAPIKeyQueryCookieAuthenticate(f *testing.F) {
	for _, s := range []string{"", "abc", " a ", "\xff", "a\x00b", "a%20b", "a;b"} {
		f.Add(s, s, false)
		f.Add(s, s, true)
	}
	f.Fuzz(func(t *testing.T, query, cookie string, disable bool) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.URL.RawQuery = "k=" + query
		r.Header["Cookie"] = []string{"k=" + cookie}
		conn := fastapi.NewRequest(r)
		check := func(kind, key string, err error) {
			if key != "" {
				if err != nil {
					t.Fatalf("%s: key %q with error %v", kind, key, err)
				}
				return
			}
			if disable {
				if err != nil {
					t.Fatalf("%s: DisableAutoError gave %v", kind, err)
				}
				return
			}
			if !isUnauthorized(err, "APIKey") {
				t.Fatalf("%s: no key and err = %v", kind, err)
			}
		}
		qk, qerr := security.APIKeyQuery[string]{Name: "k", DisableAutoError: disable}.Authenticate(context.Background(), conn)
		check("query", qk, qerr)
		ck, cerr := security.APIKeyCookie[string]{Name: "k", DisableAutoError: disable}.Authenticate(context.Background(), conn)
		check("cookie", ck, cerr)
	})
}
