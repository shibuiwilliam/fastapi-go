package security_test

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The tests of HTTPBasic and HTTPDigest (P6-03): fastapi/security/http.py of FastAPI
// 0.168.4 and tests/test_security_http_{basic*,digest*}.py. golden_test.go compares the
// same behaviour, and a table of base64 values (b64decode is lenient), with what the real
// FastAPI answered.

func basic(user, pass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass))
}

func authReq(value string) *fastapi.Request {
	if value == "" {
		return req()
	}
	return req("Authorization", value)
}

func TestHTTPBasicAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		auth string
		want *security.HTTPBasicCredentials
		// fail: the answer of auto_error=True; failAlways: the request fails even with
		// DisableAutoError (FastAPI raises for an undecodable value whatever auto_error is).
		fail, failAlways bool
	}{
		{name: "valid", auth: basic("user", "pass"), want: &security.HTTPBasicCredentials{Username: "user", Password: "pass"}},
		{name: "scheme case", auth: "bAsIc dXNlcjpwYXNz", want: &security.HTTPBasicCredentials{Username: "user", Password: "pass"}},
		{name: "extra spaces", auth: "Basic   dXNlcjpwYXNz  ", want: &security.HTTPBasicCredentials{Username: "user", Password: "pass"}},
		{name: "the password has colons", auth: basic("a", "b:c:d"), want: &security.HTTPBasicCredentials{Username: "a", Password: "b:c:d"}},
		{name: "empty username", auth: basic("", "pass"), want: &security.HTTPBasicCredentials{Username: "", Password: "pass"}},
		{name: "empty password", auth: basic("user", ""), want: &security.HTTPBasicCredentials{Username: "user", Password: ""}},
		{name: "empty both", auth: basic("", ""), want: &security.HTTPBasicCredentials{}},
		{name: "padding is optional after a full quad", auth: "Basic dXNlcjpwYXNz=", want: &security.HTTPBasicCredentials{Username: "user", Password: "pass"}},
		{name: "whitespace inside is dropped", auth: "Basic dXNl cjpw\nYXNz", want: &security.HTTPBasicCredentials{Username: "user", Password: "pass"}},
		{name: "characters outside the alphabet are dropped", auth: "Basic dXNl*cjpw-YXNz", want: &security.HTTPBasicCredentials{Username: "user", Password: "pass"}},

		{name: "missing", fail: true},
		{name: "wrong scheme", auth: "Bearer dXNlcjpwYXNz", fail: true},
		{name: "no scheme", auth: "dXNlcjpwYXNz", fail: true},
		{name: "a lookalike scheme (U+017F)", auth: "Baſic dXNlcjpwYXNz", fail: true},
		{name: "a lookalike scheme (dotless i)", auth: "Basıc dXNlcjpwYXNz", fail: true},

		{name: "no credentials", auth: "Basic", failAlways: true},
		{name: "no colon", auth: "Basic dXNlcg==", failAlways: true},
		{name: "not base64", auth: "Basic !!!!", failAlways: true},
		{name: "wrong padding", auth: "Basic dXNlcjpwYXNzZA=", failAlways: true},
		{name: "a missing pad", auth: "Basic Zm9vOmJhcg", failAlways: true},
		{name: "one data character too many", auth: "Basic Y", failAlways: true},
		{name: "a UTF-8 username is not ASCII", auth: basic("ユーザー", "pw"), failAlways: true},
		{name: "a latin-1 password is not ASCII", auth: "Basic " + base64.StdEncoding.EncodeToString([]byte("u:p\xe9")), failAlways: true},
		{name: "a non-ASCII header", auth: "Basic \xe9", failAlways: true},
		// "u:\x80": the byte 0x80 is the first one that is not ASCII.
		{name: "the first non-ASCII byte", auth: "Basic dTqA", failAlways: true},
		{name: "the last ASCII byte", auth: "Basic dTp/", want: &security.HTTPBasicCredentials{Username: "u", Password: "\x7f"}},
	} {
		got, err := security.HTTPBasic{}.Authenticate(ctx, authReq(tc.auth))
		switch {
		case tc.want != nil:
			if err != nil || got == nil || *got != *tc.want {
				t.Errorf("%s: = %+v, %v; want %+v", tc.name, got, err, *tc.want)
			}
		default:
			if !isUnauthorized(err, "Basic") || got != nil {
				t.Errorf("%s: = %+v, %v; want 401 Basic", tc.name, got, err)
			}
		}
		got, err = security.HTTPBasic{DisableAutoError: true}.Authenticate(ctx, authReq(tc.auth))
		switch {
		case tc.want != nil:
			if err != nil || got == nil || *got != *tc.want {
				t.Errorf("%s (optional): = %+v, %v", tc.name, got, err)
			}
		case tc.failAlways:
			if !isUnauthorized(err, "Basic") || got != nil {
				t.Errorf("%s (optional): = %+v, %v; want 401 even with DisableAutoError", tc.name, got, err)
			}
		default:
			if err != nil || got != nil {
				t.Errorf("%s (optional): = %+v, %v; want nil, nil", tc.name, got, err)
			}
		}
	}
}

func TestHTTPBasicRealm(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ realm, challenge string }{
		{"", "Basic"},
		{"Simple", `Basic realm="Simple"`},
		{"my realm", `Basic realm="my realm"`},
		// A quote or a backslash would end the quoted-string (FastAPI sends them as they
		// are, which is a malformed header): they are escaped.
		{`a"b\c`, `Basic realm="a\"b\\c"`},
	} {
		s := security.HTTPBasic{Realm: tc.realm}
		if got := s.MakeNotAuthenticatedError().Headers["WWW-Authenticate"]; got != tc.challenge {
			t.Errorf("realm %q: WWW-Authenticate = %q, want %q", tc.realm, got, tc.challenge)
		}
		_, err := s.Authenticate(context.Background(), req("Authorization", "Basic !!"))
		if !isUnauthorized(err, tc.challenge) {
			t.Errorf("realm %q: undecodable value gave %v", tc.realm, err)
		}
	}
	// Realm is not part of the OpenAPI model.
	m, ok := security.HTTPBasic{Realm: "x", Description: "d"}.OpenAPISecurityScheme().(*openapi.HTTPBase)
	if !ok || m.Scheme != "basic" || m.Description != "d" {
		t.Errorf("model = %#v", m)
	}
}

func TestHTTPBasicNotAuthenticatedError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	forbidden := func() *fastapi.HTTPException {
		return fastapi.NewHTTPException(http.StatusForbidden, "Not authenticated")
	}
	s := security.HTTPBasic{NotAuthenticatedError: forbidden}
	// make_not_authenticated_error is used for every failure, the undecodable ones too.
	for _, auth := range []string{"", "Bearer x", "Basic", "Basic !!!!", "Basic dXNlcg=="} {
		_, err := s.Authenticate(ctx, authReq(auth))
		var he *fastapi.HTTPException
		if !errors.As(err, &he) || he.StatusCode != http.StatusForbidden {
			t.Errorf("%q: err = %v, want 403", auth, err)
		}
	}
	// DisableAutoError does not silence the undecodable ones, and does not turn them into
	// the default error either.
	s.DisableAutoError = true
	if _, err := s.Authenticate(ctx, authReq("Basic !!!!")); err == nil {
		t.Error("an undecodable value was accepted")
	}
	if got, err := s.Authenticate(ctx, authReq("")); got != nil || err != nil {
		t.Errorf("missing, optional = %+v, %v", got, err)
	}
	// A function that returns nil falls back to the default 401.
	none := security.HTTPBasic{NotAuthenticatedError: func() *fastapi.HTTPException { return nil }}
	if _, err := none.Authenticate(ctx, authReq("")); !isUnauthorized(err, "Basic") {
		t.Errorf("err = %v, want the default 401", err)
	}
}

func TestHTTPBasicMetadata(t *testing.T) {
	t.Parallel()
	var _ security.Base = security.HTTPBasic{}
	if got := (security.HTTPBasic{}).SecuritySchemeName(); got != "HTTPBasic" {
		t.Errorf("default name = %q", got)
	}
	if got := (security.HTTPBasic{SchemeName: "B"}).SecuritySchemeName(); got != "B" {
		t.Errorf("name = %q", got)
	}
	if a, b := (security.HTTPBasic{}).OpenAPISecurityScheme(), (security.HTTPBasic{}).OpenAPISecurityScheme(); a == b {
		t.Error("the same model twice")
	}
	// No connection: unauthenticated, no panic.
	for _, conn := range []fastapi.HTTPConnection{nil, (*fastapi.Request)(nil), (*fastapi.WebSocket)(nil)} {
		if _, err := (security.HTTPBasic{}).Authenticate(context.Background(), conn); !isUnauthorized(err, "Basic") {
			t.Errorf("err = %v", err)
		}
		if got, err := (security.HTTPBasic{DisableAutoError: true}).Authenticate(context.Background(), conn); got != nil || err != nil {
			t.Errorf("optional = %+v, %v", got, err)
		}
	}
}

func TestHTTPDigestAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		auth string
		want *security.HTTPAuthorizationCredentials
	}{
		{"valid", `Digest username="u", realm="r"`, ptrTo(security.NewHTTPAuthorizationCredentials("Digest", `username="u", realm="r"`))},
		{"scheme case is kept", "DIGEST x", ptrTo(security.NewHTTPAuthorizationCredentials("DIGEST", "x"))},
		{"stripped", "digest   x y  ", ptrTo(security.NewHTTPAuthorizationCredentials("digest", "x y"))},
		{"missing", "", nil},
		{"no credentials", "Digest", nil},
		{"trailing space only", "Digest   ", nil},
		{"wrong scheme", "Bearer x", nil},
		{"the prefix is not the scheme", "Digestx secret", nil},
		{"a lookalike scheme (U+017F)", "Digeſt x", nil},
		{"no space", "Digest\tsecret", nil},
		{"leading space", " Digest x", nil},
	} {
		got, err := security.DefaultHTTPDigest{}.Authenticate(ctx, authReq(tc.auth))
		if tc.want != nil {
			if err != nil || got == nil || *got != *tc.want {
				t.Errorf("%s: = %+v, %v; want %+v", tc.name, got, err, *tc.want)
			}
		} else if !isUnauthorized(err, "Digest") || got != nil {
			t.Errorf("%s: = %+v, %v; want 401 Digest", tc.name, got, err)
		}
		got, err = security.DefaultHTTPDigest{DisableAutoError: true}.Authenticate(ctx, authReq(tc.auth))
		if tc.want != nil {
			if err != nil || got == nil || *got != *tc.want {
				t.Errorf("%s (optional): = %+v, %v", tc.name, got, err)
			}
		} else if err != nil || got != nil {
			t.Errorf("%s (optional): = %+v, %v; want nil, nil", tc.name, got, err)
		}
	}
}

// Q-12 (case A): the credentials type is a type parameter, so a bearer and a digest scheme
// need different types to be in one app; with the same one the definition error is found at
// Build (the cases that work are in http_generic_test.go).
func TestHTTPBearerAndDigestOfOneTypeCollide(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{})
	fastapi.ProvideSecurity(app, security.DefaultHTTPDigest{})
	fastapi.Get(app, "/", func(_ context.Context, in struct {
		B *security.HTTPAuthorizationCredentials `security:""`
	}) (string, error) {
		return in.B.Credentials, nil
	}, fastapi.Name("both"))
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "provided more than once") || !strings.Contains(err.Error(), "embeds security.HTTPCredentials") {
		t.Fatalf("Build = %v, want the more-than-once error with the hint", err)
	}
}

func TestHTTPDigestMetadata(t *testing.T) {
	t.Parallel()
	var _ security.Base = security.DefaultHTTPDigest{}
	if got := (security.DefaultHTTPDigest{}).SecuritySchemeName(); got != "HTTPDigest" {
		t.Errorf("default name = %q", got)
	}
	m, ok := security.DefaultHTTPDigest{Description: "d"}.OpenAPISecurityScheme().(*openapi.HTTPBase)
	if !ok || m.Scheme != "digest" || m.Description != "d" {
		t.Errorf("model = %#v", m)
	}
	forbidden := func() *fastapi.HTTPException { return fastapi.NewHTTPException(http.StatusForbidden, "x") }
	_, err := security.DefaultHTTPDigest{NotAuthenticatedError: forbidden}.Authenticate(context.Background(), req())
	var he *fastapi.HTTPException
	if !errors.As(err, &he) || he.StatusCode != http.StatusForbidden {
		t.Errorf("err = %v", err)
	}
	if e := (security.DefaultHTTPDigest{}).MakeNotAuthenticatedError(); e == nil || e.Headers["WWW-Authenticate"] != "Digest" {
		t.Errorf("MakeNotAuthenticatedError = %+v", e)
	}
	for _, conn := range []fastapi.HTTPConnection{nil, (*fastapi.Request)(nil)} {
		if _, err := (security.DefaultHTTPDigest{}).Authenticate(context.Background(), conn); !isUnauthorized(err, "Digest") {
			t.Errorf("err = %v", err)
		}
	}
}

// Every scheme is not authenticated by the header of another one.
func TestHTTPSchemesDoNotAcceptEachOther(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct{ auth, accepted string }{
		{"Basic dXNlcjpwYXNz", "basic"},
		{"Bearer tok", "bearer"},
		{"Digest tok", "digest"},
	} {
		_, e1 := security.HTTPBasic{}.Authenticate(ctx, authReq(tc.auth))
		_, e2 := security.DefaultHTTPBearer{}.Authenticate(ctx, authReq(tc.auth))
		_, e3 := security.DefaultHTTPDigest{}.Authenticate(ctx, authReq(tc.auth))
		for scheme, err := range map[string]error{"basic": e1, "bearer": e2, "digest": e3} {
			if (err == nil) != (scheme == tc.accepted) {
				t.Errorf("%q with the %s scheme: err = %v", tc.auth, scheme, err)
			}
		}
	}
}

func FuzzHTTPBasicAuthenticate(f *testing.F) {
	for _, s := range []string{"", "Basic dXNlcjpwYXNz", "Basic dXNlcg==", "Basic !!", "basic  Zm9vOmJhcg==  ", "Basic \xe9", "Basic YQ==YQ==", "Bearer x", "Basic =", "Basic \x00"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, raw string, disable bool) {
		r := httptestRequestWithAuthorization(raw)
		authorization := latin1(raw) // what the scheme sees
		got, err := security.HTTPBasic{DisableAutoError: disable}.Authenticate(context.Background(), r)
		if got != nil {
			if err != nil {
				t.Fatalf("credentials %+v and error %v", got, err)
			}
			// A result is ASCII (FastAPI decodes the credentials as ASCII), and the scheme
			// of the header is basic.
			for _, s := range []string{got.Username, got.Password} {
				for i := 0; i < len(s); i++ {
					if s[i] >= 0x80 {
						t.Fatalf("%q gave a non-ASCII credential %q", authorization, s)
					}
				}
			}
			scheme, _ := security.GetAuthorizationSchemeParam(authorization)
			if !asciiFold(scheme, "basic") {
				t.Fatalf("authenticated %q", authorization)
			}
			return
		}
		if err == nil {
			// Only an absent header or another scheme, with DisableAutoError, gives neither.
			scheme, _ := security.GetAuthorizationSchemeParam(authorization)
			if !disable || (authorization != "" && asciiFold(scheme, "basic")) {
				t.Fatalf("%q: no credentials and no error (disable=%v)", authorization, disable)
			}
			return
		}
		if !isUnauthorized(err, "Basic") {
			t.Fatalf("%q: err = %v", authorization, err)
		}
	})
}

// A round trip: whatever ASCII user and password are encoded, the same pair comes out.
func FuzzHTTPBasicRoundTrip(f *testing.F) {
	f.Add("user", "pass")
	f.Add("", "")
	f.Add("a:b", "c:d")
	f.Fuzz(func(t *testing.T, user, pass string) {
		for _, s := range []string{user, pass} {
			for i := 0; i < len(s); i++ {
				if s[i] >= 0x80 {
					t.Skip()
				}
			}
		}
		if strings.Contains(user, ":") {
			t.Skip() // the first colon ends the username
		}
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding} {
			value := "Basic " + enc.EncodeToString([]byte(user+":"+pass))
			got, err := security.HTTPBasic{}.Authenticate(context.Background(), httptestRequestWithAuthorization(value))
			if enc == base64.RawStdEncoding && (len(user)+1+len(pass))%3 != 0 {
				// Unpadded input with a partial quad: Python's b64decode rejects it.
				if err == nil {
					t.Fatalf("%q: unpadded value accepted", value)
				}
				continue
			}
			if err != nil || got == nil || got.Username != user || got.Password != pass {
				t.Fatalf("%q: = %+v, %v; want %q %q", value, got, err, user, pass)
			}
		}
	})
}

// asciiFold reports whether s.lower() == lower in Python for an ASCII lower: only the ASCII
// letters fold (U+017F and U+212A lower-case to themselves or to a letter outside the word).
func asciiFold(s, lower string) bool {
	if len(s) != len(lower) {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if c != lower[i] {
			return false
		}
	}
	return true
}
