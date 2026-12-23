package security_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// P6-07 (Q-12 case A): HTTPBearer[T] and HTTPDigest[T] provide *T for a credentials type T
// that embeds security.HTTPCredentials, so one app can hold several bearer schemes and a
// bearer next to a digest.

type adminToken struct{ security.HTTPCredentials }
type userToken struct{ security.HTTPCredentials }
type digestToken struct{ security.HTTPCredentials }

func ptrTo[T any](v T) *T { return &v }

const genericSecret = "s3cr3t-credential"

type genericOut struct {
	Who         string `json:"who"`
	Scheme      string `json:"scheme"`
	Credentials string `json:"credentials"`
}

func genericApp(t *testing.T) *fastapi.App {
	t.Helper()
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.HTTPBearer[adminToken]{SchemeName: "Admin", BearerFormat: "JWT"})
	fastapi.ProvideSecurity(app, security.HTTPBearer[userToken]{SchemeName: "User"})
	fastapi.ProvideSecurity(app, security.HTTPDigest[digestToken]{})
	fastapi.ProvideSecurity(app, security.DefaultHTTPBearer{DisableAutoError: true, SchemeName: "Default"})
	fastapi.Get(app, "/admin", func(_ context.Context, in struct {
		C *adminToken `security:""`
	}) (genericOut, error) {
		return genericOut{"admin", in.C.Scheme, in.C.Credentials}, nil
	}, fastapi.Name("admin"))
	fastapi.Get(app, "/user", func(_ context.Context, in struct {
		C *userToken `security:""`
	}) (genericOut, error) {
		return genericOut{"user", in.C.Scheme, in.C.Credentials}, nil
	}, fastapi.Name("user"))
	fastapi.Get(app, "/digest", func(_ context.Context, in struct {
		C *digestToken `security:""`
	}) (genericOut, error) {
		return genericOut{"digest", in.C.Scheme, in.C.Credentials}, nil
	}, fastapi.Name("digest"))
	fastapi.Get(app, "/default", func(_ context.Context, in struct {
		C *security.HTTPAuthorizationCredentials `security:""`
	}) (genericOut, error) {
		if in.C == nil {
			return genericOut{Who: "none"}, nil
		}
		return genericOut{"default", in.C.Scheme, in.C.Credentials}, nil
	}, fastapi.Name("default"))
	// All four together: each is its own dependency.
	fastapi.Get(app, "/all", func(_ context.Context, in struct {
		A *adminToken                            `security:""`
		U *userToken                             `security:""`
		D *digestToken                           `security:""`
		F *security.HTTPAuthorizationCredentials `security:""`
	}) (string, error) {
		return in.A.Credentials + "|" + in.U.Credentials + "|" + in.D.Credentials, nil
	}, fastapi.Name("all"))
	if err := app.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
	return app
}

func serve(app *fastapi.App, path string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Add(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, r)
	return rec
}

func TestHTTPBearerManyNamesInOneApp(t *testing.T) {
	t.Parallel()
	app := genericApp(t)
	for _, tc := range []struct {
		path, auth, challenge string
		code                  int
		body                  string
	}{
		{"/admin", "Bearer a1", "", 200, `{"who":"admin","scheme":"Bearer","credentials":"a1"}`},
		{"/user", "bearer u1", "", 200, `{"who":"user","scheme":"bearer","credentials":"u1"}`},
		{"/digest", `Digest x="y"`, "", 200, `{"who":"digest","scheme":"Digest","credentials":"x=\"y\""}`},
		{"/default", "Bearer d1", "", 200, `{"who":"default","scheme":"Bearer","credentials":"d1"}`},
		{"/default", "", "", 200, `{"who":"none","scheme":"","credentials":""}`},
		{"/admin", "", "Bearer", 401, `{"detail":"Not authenticated"}`},
		{"/user", "Basic x", "Bearer", 401, `{"detail":"Not authenticated"}`},
		{"/digest", "Bearer x", "Digest", 401, `{"detail":"Not authenticated"}`},
	} {
		var rec *httptest.ResponseRecorder
		if tc.auth == "" {
			rec = serve(app, tc.path)
		} else {
			rec = serve(app, tc.path, "Authorization", tc.auth)
		}
		if rec.Code != tc.code || rec.Body.String() != tc.body || rec.Header().Get("WWW-Authenticate") != tc.challenge {
			t.Errorf("%s %q = %d %q %q; want %d %q %q", tc.path, tc.auth, rec.Code, rec.Body, rec.Header().Get("WWW-Authenticate"), tc.code, tc.body, tc.challenge)
		}
	}
	// One header feeds every scheme that accepts it: "/all" needs a bearer for two of its
	// types and a digest for the third, which cannot both be in one header.
	if rec := serve(app, "/all", "Authorization", "Bearer both"); rec.Code != 401 {
		t.Errorf("/all with only a bearer = %d, want 401 (the digest scheme refuses it)", rec.Code)
	}
}

func TestHTTPBearerManyNamesOpenAPI(t *testing.T) {
	t.Parallel()
	app := genericApp(t)
	rec := serve(app, "/openapi.json")
	var doc struct {
		Paths      map[string]map[string]struct{ Security []map[string][]string } `json:"paths"`
		Components struct {
			SecuritySchemes map[string]map[string]any `json:"securitySchemes"`
		} `json:"components"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatal(err)
	}
	schemes := doc.Components.SecuritySchemes
	if len(schemes) != 4 {
		t.Fatalf("securitySchemes = %v, want Admin, User, HTTPDigest and Default", schemes)
	}
	if schemes["Admin"]["bearerFormat"] != "JWT" || schemes["User"]["scheme"] != "bearer" || schemes["HTTPDigest"]["scheme"] != "digest" {
		t.Errorf("securitySchemes = %v", schemes)
	}
	for path, want := range map[string]string{"/admin": "Admin", "/user": "User", "/digest": "HTTPDigest", "/default": "Default"} {
		sec := doc.Paths[path]["get"].Security
		if len(sec) != 1 || len(sec[0]) != 1 {
			t.Errorf("%s security = %v", path, sec)
			continue
		}
		if _, ok := sec[0][want]; !ok {
			t.Errorf("%s security = %v, want %s", path, sec, want)
		}
	}
	if sec := doc.Paths["/all"]["get"].Security; len(sec) != 4 {
		t.Errorf("/all security = %v, want four requirements", sec)
	}
}

// Two schemes for one T are a definition error found at Build, as for every other type.
func TestHTTPBearerSameTypeTwiceIsABuildError(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.HTTPBearer[adminToken]{SchemeName: "A"})
	fastapi.ProvideSecurity(app, security.HTTPBearer[adminToken]{SchemeName: "B"})
	fastapi.Get(app, "/", func(_ context.Context, in struct {
		C *adminToken `security:""`
	}) (string, error) {
		return in.C.Credentials, nil
	}, fastapi.Name("x"))
	err := app.Build()
	if err == nil || !strings.Contains(err.Error(), "provided more than once") {
		t.Fatalf("Build = %v, want the more-than-once error", err)
	}
}

func TestHTTPCredentialsAreRedactedInEveryT(t *testing.T) {
	t.Parallel()
	values := map[string]any{
		"adminToken":          adminToken{security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret}},
		"*adminToken":         &adminToken{security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret}},
		"digestToken":         digestToken{security.HTTPCredentials{Scheme: "Digest", Credentials: genericSecret}},
		"HTTPCredentials":     security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret},
		"HTTPAuthorizationCr": security.NewHTTPAuthorizationCredentials("Bearer", genericSecret),
		"nested": struct {
			T *userToken
		}{&userToken{security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret}}},
	}
	for name, v := range values {
		for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
			out := fmt.Sprintf(verb, v)
			if strings.Contains(out, genericSecret) {
				t.Errorf("%s with %s shows the secret: %s", name, verb, out)
			}
		}
		if s, ok := v.(fmt.Stringer); ok && strings.Contains(s.String(), genericSecret) {
			t.Errorf("%s: String shows the secret", name)
		}
		var buf bytes.Buffer
		for _, h := range []slog.Handler{slog.NewTextHandler(&buf, nil), slog.NewJSONHandler(&buf, nil)} {
			if _, nested := v.(struct{ T *userToken }); nested {
				continue // slog does not look inside a plain struct (see the note in redact.go)
			}
			slog.New(h).Info("req", "creds", v)
		}
		if strings.Contains(buf.String(), genericSecret) {
			t.Errorf("%s: slog shows the secret: %s", name, buf.String())
		}
	}
	// What is not a secret is shown, so that the output is useful.
	if out := fmt.Sprintf("%+v", adminToken{security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret}}); !strings.Contains(out, "Bearer") || !strings.Contains(out, "[REDACTED]") {
		t.Errorf("%%+v = %s", out)
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}})).Info("m", "c", adminToken{security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret}})
	if got := buf.String(); got != `{"level":"INFO","msg":"m","c":{"Scheme":"Bearer","Credentials":"[REDACTED]"}}`+"\n" {
		t.Errorf("slog = %s", got)
	}
}

func TestHTTPCredentialsJSONAndFields(t *testing.T) {
	t.Parallel()
	a := adminToken{security.HTTPCredentials{Scheme: "Bearer", Credentials: genericSecret}}
	b, err := json.Marshal(a)
	if err != nil || string(b) != `{"scheme":"Bearer","credentials":"`+genericSecret+`"}` {
		t.Errorf("JSON = %s, %v", b, err)
	}
	var back adminToken
	if err := json.Unmarshal(b, &back); err != nil || back != a {
		t.Errorf("round trip = %+v, %v", back, err)
	}
	d := security.NewHTTPAuthorizationCredentials("Bearer", genericSecret)
	b, _ = json.Marshal(d)
	if string(b) != `{"scheme":"Bearer","credentials":"`+genericSecret+`"}` {
		t.Errorf("JSON of the default type = %s", b)
	}
	// The promoted fields are the ones a handler reads.
	if a.Scheme != "Bearer" || a.Credentials != genericSecret || d.Credentials != genericSecret {
		t.Error("a field changed")
	}
	// The default type is named in %#v.
	if got := fmt.Sprintf("%#v", d); !strings.HasPrefix(got, "security.HTTPAuthorizationCredentials{") {
		t.Errorf("%%#v = %s", got)
	}
}

func TestHTTPBearerDigestGenericContract(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	// The generic schemes of any T implement Base, have nothing to validate, and authenticate
	// like the default ones.
	var _ security.Base = security.HTTPBearer[adminToken]{}
	var _ security.Base = security.HTTPDigest[digestToken]{}
	var _ fastapi.SecurityScheme[*adminToken] = security.HTTPBearer[adminToken]{}
	var _ fastapi.SecurityScheme[*digestToken] = security.HTTPDigest[digestToken]{}
	for _, v := range []any{security.HTTPBearer[adminToken]{}, security.HTTPDigest[digestToken]{}, security.DefaultHTTPBearer{BearerFormat: "JWT"}} {
		if err := security.Validate(v); err != nil {
			t.Errorf("Validate(%T) = %v", v, err)
		}
	}
	got, err := security.HTTPBearer[adminToken]{}.Authenticate(ctx, authReq("BEARER  tok "))
	if err != nil || got == nil || got.Scheme != "BEARER" || got.Credentials != "tok" {
		t.Errorf("Authenticate = %+v, %v", got, err)
	}
	if _, err := (security.HTTPBearer[adminToken]{}).Authenticate(ctx, authReq("Digest x")); !isUnauthorized(err, "Bearer") {
		t.Errorf("a digest header for a bearer scheme = %v", err)
	}
	dgot, err := security.HTTPDigest[digestToken]{}.Authenticate(ctx, authReq("Digest x"))
	if err != nil || dgot == nil || dgot.Scheme != "Digest" || dgot.Credentials != "x" {
		t.Errorf("Authenticate = %+v, %v", dgot, err)
	}
	// Metadata does not depend on T.
	if (security.HTTPBearer[adminToken]{}).SecuritySchemeName() != "HTTPBearer" || (security.HTTPDigest[digestToken]{}).SecuritySchemeName() != "HTTPDigest" {
		t.Error("default scheme names")
	}
}

// FuzzHTTPDigestAuthenticate: any header gives credentials of the digest scheme (with a
// custom T) or 401 with the Digest challenge, and the credentials are never empty.
func FuzzHTTPDigestAuthenticate(f *testing.F) {
	for _, s := range []string{"", "Digest x", "digest  a=b, c=d ", "Digest", "Bearer x", " Digest x", "DIGEST \xa0x", "Digest \x1c"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, authorization string, disable bool) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header["Authorization"] = []string{authorization}
		creds, err := security.HTTPDigest[digestToken]{DisableAutoError: disable}.Authenticate(context.Background(), fastapi.NewRequest(r))
		if creds != nil {
			if err != nil || creds.Credentials == "" || !strings.EqualFold(creds.Scheme, "digest") {
				t.Fatalf("authenticated %q as %+v, %v", authorization, creds, err)
			}
			if got, want := fmt.Sprint(creds), "{"+creds.Scheme+" [REDACTED]}"; got != want {
				t.Fatalf("printed %q, want %q", got, want)
			}
			return
		}
		if disable {
			if err != nil {
				t.Fatalf("DisableAutoError: err = %v", err)
			}
			return
		}
		if !isUnauthorized(err, "Digest") {
			t.Fatalf("%q: err = %v, want 401 Digest", authorization, err)
		}
	})
}

// The aliases are the schemes of the ready-made type, interchangeable with the generic spelling.
func TestDefaultAliases(t *testing.T) {
	t.Parallel()
	func(security.HTTPBearer[security.HTTPAuthorizationCredentials]) {}(security.DefaultHTTPBearer{})
	func(security.HTTPDigest[security.HTTPAuthorizationCredentials]) {}(security.DefaultHTTPDigest{})
	c := security.NewHTTPAuthorizationCredentials("Bearer", "t")
	if c.Scheme != "Bearer" || c.Credentials != "t" {
		t.Errorf("NewHTTPAuthorizationCredentials = %+v", c)
	}
	got, err := security.DefaultHTTPBearer{}.Authenticate(context.Background(), authReq("Bearer t"))
	if err != nil || got == nil || *got != c {
		t.Errorf("Authenticate = %+v, %v", got, err)
	}
}
