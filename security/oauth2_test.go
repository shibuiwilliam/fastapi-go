package security_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/openapi"
	"github.com/shibuiwilliam/fastapi-go/security"
)

// The tests of OAuth2, OAuth2PasswordBearer, OAuth2AuthorizationCodeBearer, OpenIDConnect
// and the password request forms (P6-04): fastapi/security/oauth2.py and
// open_id_connect_url.py of FastAPI 0.168.4, tests/test_security_oauth2*.py and
// test_security_openid_connect*.py. golden_test.go compares the same behaviour, the
// securitySchemes and the forms' 422 with what the real FastAPI answered.

type tok string

func TestOAuth2PasswordBearerAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, tc := range []struct {
		name string
		auth string
		want tok
		fail bool
	}{
		{"valid", "Bearer abc", "abc", false},
		{"scheme case", "bEaReR abc", "abc", false},
		{"stripped", "Bearer   abc  ", "abc", false},
		{"the token has spaces", "Bearer a b c", "a b c", false},
		// FastAPI: `if not authorization or scheme.lower() != "bearer"`: a bearer header
		// without a token is not an error, the token is "".
		{"no token", "Bearer", "", false},
		{"blank token", "Bearer    ", "", false},

		{"missing", "", "", true},
		{"another scheme", "Basic abc", "", true},
		{"no scheme", "abc", "", true},
		{"the scheme is a prefix", "Bearerx abc", "", true},
		{"tab is not a separator", "Bearer\tabc", "", true},
		{"leading space", " Bearer abc", "", true},
	} {
		s := security.OAuth2PasswordBearer[tok]{TokenURL: "token"}
		got, err := s.Authenticate(ctx, authReq(tc.auth))
		if tc.fail {
			if !isUnauthorized(err, "Bearer") || got != "" {
				t.Errorf("%s: = %q, %v; want 401 Bearer", tc.name, got, err)
			}
			s.DisableAutoError = true
			if got, err := s.Authenticate(ctx, authReq(tc.auth)); err != nil || got != "" {
				t.Errorf("%s (optional): = %q, %v", tc.name, got, err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("%s: = %q, %v; want %q", tc.name, got, err, tc.want)
		}
	}
}

func TestOAuth2AuthorizationCodeBearerAuthenticate(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s := security.OAuth2AuthorizationCodeBearer[tok]{AuthorizationURL: "https://a", TokenURL: "https://t"}
	for auth, want := range map[string]tok{"Bearer abc": "abc", "BEARER  abc ": "abc", "Bearer": ""} {
		if got, err := s.Authenticate(ctx, authReq(auth)); err != nil || got != want {
			t.Errorf("%q: = %q, %v; want %q", auth, got, err, want)
		}
	}
	for _, auth := range []string{"", "Basic abc", "abc"} {
		if _, err := s.Authenticate(ctx, authReq(auth)); !isUnauthorized(err, "Bearer") {
			t.Errorf("%q: err = %v", auth, err)
		}
	}
	s.DisableAutoError = true
	if got, err := s.Authenticate(ctx, authReq("Basic x")); err != nil || got != "" {
		t.Errorf("optional = %q, %v", got, err)
	}
}

// OAuth2 and OpenIDConnect hand over the whole header, whatever its scheme.
func TestOAuth2AndOpenIDConnectGiveTheHeader(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	flows := &security.OAuth2Flows{Password: &security.OAuth2Flow{TokenURL: "token"}}
	for name, s := range map[string]fastapi.SecurityScheme[tok]{
		"OAuth2":        security.OAuth2[tok]{Flows: flows},
		"OpenIDConnect": security.OpenIDConnect[tok]{OpenIDConnectURL: "https://example.com"},
	} {
		for _, auth := range []string{"Bearer abc", "Other footokenbar", "abc", " x ", "Basic dXNlcjpwYXNz"} {
			if got, err := s.Authenticate(ctx, authReq(auth)); err != nil || string(got) != auth {
				t.Errorf("%s %q: = %q, %v", name, auth, got, err)
			}
		}
		if _, err := s.Authenticate(ctx, authReq("")); !isUnauthorized(err, "Bearer") {
			t.Errorf("%s: missing: err = %v", name, err)
		}
	}
	if got, err := (security.OAuth2[tok]{DisableAutoError: true}).Authenticate(ctx, authReq("")); err != nil || got != "" {
		t.Errorf("optional OAuth2 = %q, %v", got, err)
	}
	if got, err := (security.OpenIDConnect[tok]{DisableAutoError: true}).Authenticate(ctx, authReq("")); err != nil || got != "" {
		t.Errorf("optional OpenIDConnect = %q, %v", got, err)
	}
}

func TestOAuth2NotAuthenticatedError(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	forbidden := func() *fastapi.HTTPException {
		return fastapi.NewHTTPException(http.StatusForbidden, "Not authenticated")
	}
	none := func() *fastapi.HTTPException { return nil }
	for name, mk := range map[string]func(f func() *fastapi.HTTPException) fastapi.SecurityScheme[tok]{
		"OAuth2": func(f func() *fastapi.HTTPException) fastapi.SecurityScheme[tok] {
			return security.OAuth2[tok]{NotAuthenticatedError: f}
		},
		"OAuth2PasswordBearer": func(f func() *fastapi.HTTPException) fastapi.SecurityScheme[tok] {
			return security.OAuth2PasswordBearer[tok]{TokenURL: "t", NotAuthenticatedError: f}
		},
		"OAuth2AuthorizationCodeBearer": func(f func() *fastapi.HTTPException) fastapi.SecurityScheme[tok] {
			return security.OAuth2AuthorizationCodeBearer[tok]{AuthorizationURL: "a", TokenURL: "t", NotAuthenticatedError: f}
		},
		"OpenIDConnect": func(f func() *fastapi.HTTPException) fastapi.SecurityScheme[tok] {
			return security.OpenIDConnect[tok]{OpenIDConnectURL: "u", NotAuthenticatedError: f}
		},
	} {
		_, err := mk(forbidden).Authenticate(ctx, authReq(""))
		if he, ok := err.(*fastapi.HTTPException); !ok || he.StatusCode != http.StatusForbidden {
			t.Errorf("%s: err = %v, want 403", name, err)
		}
		if _, err := mk(none).Authenticate(ctx, authReq("")); !isUnauthorized(err, "Bearer") {
			t.Errorf("%s: a nil error function gave %v", name, err)
		}
		if _, err := mk(nil).Authenticate(ctx, authReq("")); !isUnauthorized(err, "Bearer") {
			t.Errorf("%s: err = %v", name, err)
		}
		for _, conn := range []fastapi.HTTPConnection{nil, (*fastapi.Request)(nil), (*fastapi.WebSocket)(nil)} {
			if _, err := mk(nil).Authenticate(ctx, conn); !isUnauthorized(err, "Bearer") {
				t.Errorf("%s: no connection: err = %v", name, err)
			}
		}
	}
}

func js(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The models, member by member: what FastAPI's openapi.models give for the same flows.
func TestOAuth2OpenAPIModels(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		s    security.Base
		want string
	}{
		{"password bearer", security.OAuth2PasswordBearer[tok]{TokenURL: "token"},
			`{"type":"oauth2","flows":{"password":{"scopes":{},"tokenUrl":"token"}}}`},
		{"password bearer, everything", security.OAuth2PasswordBearer[tok]{
			TokenURL: "https://e/token", RefreshURL: "https://e/refresh", Description: "d",
			Scopes: []security.OAuth2Scope{{Name: "me", Description: "Me"}, {Name: "items", Description: "Items"}},
		}, `{"type":"oauth2","description":"d","flows":{"password":{"refreshUrl":"https://e/refresh","scopes":{"me":"Me","items":"Items"},"tokenUrl":"https://e/token"}}}`},
		{"authorization code bearer", security.OAuth2AuthorizationCodeBearer[tok]{AuthorizationURL: "https://e/auth", TokenURL: "https://e/token"},
			`{"type":"oauth2","flows":{"authorizationCode":{"scopes":{},"authorizationUrl":"https://e/auth","tokenUrl":"https://e/token"}}}`},
		{"no flows", security.OAuth2[tok]{}, `{"type":"oauth2","flows":{}}`},
		{"all flows", security.OAuth2[tok]{Description: "d", Flows: &security.OAuth2Flows{
			AuthorizationCode: &security.OAuth2Flow{AuthorizationURL: "a", TokenURL: "t", RefreshURL: "r", Scopes: []security.OAuth2Scope{{Name: "x", Description: "X"}}},
			ClientCredentials: &security.OAuth2Flow{TokenURL: "t", AuthorizationURL: "ignored"},
			Password:          &security.OAuth2Flow{TokenURL: "t"},
			Implicit:          &security.OAuth2Flow{AuthorizationURL: "a", TokenURL: "ignored"},
		}}, `{"type":"oauth2","description":"d","flows":{"implicit":{"scopes":{},"authorizationUrl":"a"},"password":{"scopes":{},"tokenUrl":"t"},"clientCredentials":{"scopes":{},"tokenUrl":"t"},"authorizationCode":{"refreshUrl":"r","scopes":{"x":"X"},"authorizationUrl":"a","tokenUrl":"t"}}}`},
		{"a repeated scope keeps its place and the last description", security.OAuth2PasswordBearer[tok]{TokenURL: "t",
			Scopes: []security.OAuth2Scope{{Name: "a", Description: "1"}, {Name: "b", Description: "2"}, {Name: "a", Description: "3"}}},
			`{"type":"oauth2","flows":{"password":{"scopes":{"a":"3","b":"2"},"tokenUrl":"t"}}}`},
		{"openid connect", security.OpenIDConnect[tok]{OpenIDConnectURL: "https://e/.well-known", Description: "d"},
			`{"type":"openIdConnect","description":"d","openIdConnectUrl":"https://e/.well-known"}`},
	} {
		if got := js(t, tc.s.OpenAPISecurityScheme()); got != tc.want {
			t.Errorf("%s:\n got  %s\n want %s", tc.name, got, tc.want)
		}
	}
	// Models are built per call: the caller may change one.
	s := security.OAuth2PasswordBearer[tok]{TokenURL: "t", Scopes: []security.OAuth2Scope{{Name: "a", Description: "A"}}}
	m1 := s.OpenAPISecurityScheme().(*openapi.OAuth2)
	m1.Flows.Password.TokenURL = "changed"
	m1.Flows.Password.Scopes.Set("z", "Z")
	if got := js(t, s.OpenAPISecurityScheme()); got != `{"type":"oauth2","flows":{"password":{"scopes":{"a":"A"},"tokenUrl":"t"}}}` {
		t.Errorf("a changed model leaked into the scheme: %s", got)
	}
}

func TestOAuth2SchemeNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s    security.Base
		want string
	}{
		{security.OAuth2[tok]{}, "OAuth2"},
		{security.OAuth2[tok]{SchemeName: "X"}, "X"},
		{security.OAuth2PasswordBearer[tok]{}, "OAuth2PasswordBearer"},
		{security.OAuth2PasswordBearer[tok]{SchemeName: "X"}, "X"},
		{security.OAuth2AuthorizationCodeBearer[tok]{}, "OAuth2AuthorizationCodeBearer"},
		{security.OAuth2AuthorizationCodeBearer[tok]{SchemeName: "X"}, "X"},
		// FastAPI's class is OpenIdConnect and its default name is the class name.
		{security.OpenIDConnect[tok]{}, "OpenIdConnect"},
		{security.OpenIDConnect[tok]{SchemeName: "X"}, "X"},
	} {
		if got := tc.s.SecuritySchemeName(); got != tc.want {
			t.Errorf("%T name = %q, want %q", tc.s, got, tc.want)
		}
	}
}

func TestOAuth2PasswordRequestFormScopes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		scope string
		want  []string
	}{
		{"", nil},
		{" ", nil},
		{"me", []string{"me"}},
		{"me items", []string{"me", "items"}},
		{"  me \t items\n\x1cread\u00a0x\u3000y ", []string{"me", "items", "read", "x", "y"}},
		{"a\u200bb", []string{"a\u200bb"}}, // U+200B is not white space
		{"é ü", []string{"é", "ü"}},
	} {
		f := security.OAuth2PasswordRequestForm{Scope: tc.scope}
		got := f.Scopes()
		if len(got) != len(tc.want) {
			t.Errorf("%q: Scopes() = %q, want %q", tc.scope, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("%q: Scopes() = %q, want %q", tc.scope, got, tc.want)
			}
		}
		strict := security.OAuth2PasswordRequestFormStrict{Scope: tc.scope}
		if sg := strict.Scopes(); strings.Join(sg, "\x00") != strings.Join(tc.want, "\x00") {
			t.Errorf("%q: Strict Scopes() = %q", tc.scope, sg)
		}
	}
	// A new slice each call: a caller may keep or change it.
	f := security.OAuth2PasswordRequestForm{Scope: "a b"}
	a := f.Scopes()
	a[0] = "changed"
	if f.Scopes()[0] != "a" {
		t.Error("Scopes shares its result")
	}
}

func FuzzOAuth2PasswordRequestFormScopes(f *testing.F) {
	for _, s := range []string{"", "a b", " a  b ", "\x1ca\x1f", "a\u00a0b", "é\xff"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, scope string) {
		got := security.OAuth2PasswordRequestForm{Scope: scope}.Scopes()
		for _, s := range got {
			if s == "" {
				t.Fatalf("%q: an empty scope in %q", scope, got)
			}
		}
		// Joining the scopes and splitting again changes nothing.
		again := security.OAuth2PasswordRequestForm{Scope: strings.Join(got, " ")}.Scopes()
		if strings.Join(again, "\x00") != strings.Join(got, "\x00") {
			t.Fatalf("%q: %q then %q", scope, got, again)
		}
	})
}

// SecurityScopes accumulate along the dependencies (docs: advanced/security/oauth2-scopes):
// the scheme sees the scopes of its users, and a check against them is enforced by the
// dependency that asks for SecurityScopes.
func TestSecurityScopesAccumulate(t *testing.T) {
	t.Parallel()
	type user struct{ Name string }
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[tok]{
		TokenURL: "token",
		Scopes:   []security.OAuth2Scope{{Name: "me", Description: "Me"}, {Name: "items", Description: "Items"}},
	})
	granted := map[tok][]string{"all": {"me", "items"}, "me-only": {"me"}}
	fastapi.Provide(app, func(_ context.Context, in struct {
		Token  tok `security:"me"`
		Scopes fastapi.SecurityScopes
	}) (user, error) {
		have, ok := granted[in.Token]
		if !ok {
			return user{}, fastapi.NewHTTPException(http.StatusUnauthorized, "Could not validate credentials")
		}
		for _, sc := range in.Scopes.Scopes {
			found := false
			for _, h := range have {
				found = found || h == sc
			}
			if !found {
				e := fastapi.NewHTTPException(http.StatusUnauthorized, "Not enough permissions")
				e.Headers = map[string]string{"WWW-Authenticate": `Bearer scope="` + in.Scopes.ScopeStr() + `"`}
				return user{}, e
			}
		}
		return user{Name: string(in.Token)}, nil
	})
	fastapi.Get(app, "/me", func(_ context.Context, in struct {
		U user `depends:""`
	}) (string, error) {
		return in.U.Name, nil
	}, fastapi.Name("me"))
	fastapi.Get(app, "/items", func(_ context.Context, in struct {
		U user `security:"items"`
	}) (string, error) {
		return in.U.Name, nil
	}, fastapi.Name("items"))
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path, token string
		code        int
		challenge   string
	}{
		{"/me", "me-only", 200, ""},
		{"/items", "all", 200, ""},
		// SecurityScopes holds the scopes of the side that asked for the dependency
		// (security:"items" on the field), not the scheme's own ("me" on its field).
		{"/items", "me-only", 401, `Bearer scope="items"`},
		{"/items", "nobody", 401, ""},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		if rec.Code != tc.code || rec.Header().Get("WWW-Authenticate") != tc.challenge {
			t.Errorf("%s %s: %d %q %s", tc.path, tc.token, rec.Code, rec.Header().Get("WWW-Authenticate"), rec.Body)
		}
	}
	// The scopes reach the document: the operation's security lists them in order.
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if !strings.Contains(rec.Body.String(), `"security":[{"OAuth2PasswordBearer":["items","me"]}]`) {
		t.Errorf("security of /items missing in %s", rec.Body)
	}
}

// The scheme of a request that is replaced in a test (Override) is not called.
func TestOpenIDConnectInApp(t *testing.T) {
	t.Parallel()
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OpenIDConnect[tok]{OpenIDConnectURL: "https://example.com/.well-known/openid-configuration"})
	fastapi.Get(app, "/", func(_ context.Context, in struct {
		T tok `security:""`
	}) (string, error) {
		return string(in.T), nil
	}, fastapi.Name("root"))
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer abc")
	app.ServeHTTP(rec, r)
	if rec.Code != 200 || rec.Body.String() != `"Bearer abc"` {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

func FuzzOAuth2Authenticate(f *testing.F) {
	for _, s := range []string{"", "Bearer abc", "bearer", "Bearer ", "Basic x", " Bearer x", "BEARER \xa0x", "Bearer\t"} {
		f.Add(s, false)
		f.Add(s, true)
	}
	f.Fuzz(func(t *testing.T, raw string, disable bool) {
		r := httptestRequestWithAuthorization(raw)
		// The scheme sees the header decoded as latin-1, one rune per byte.
		authorization := latin1(raw)
		ctx := context.Background()
		pw, perr := security.OAuth2PasswordBearer[string]{TokenURL: "t", DisableAutoError: disable}.Authenticate(ctx, r)
		ac, aerr := security.OAuth2AuthorizationCodeBearer[string]{AuthorizationURL: "a", TokenURL: "t", DisableAutoError: disable}.Authenticate(ctx, r)
		if pw != ac || (perr == nil) != (aerr == nil) {
			t.Fatalf("%q: password bearer (%q, %v), authorization code bearer (%q, %v)", authorization, pw, perr, ac, aerr)
		}
		scheme, param := security.GetAuthorizationSchemeParam(authorization)
		isBearer := authorization != "" && asciiFold(scheme, "bearer")
		switch {
		case isBearer:
			if perr != nil || pw != param {
				t.Fatalf("%q: = %q, %v; want %q", authorization, pw, perr, param)
			}
		case disable:
			if perr != nil || pw != "" {
				t.Fatalf("%q: optional = %q, %v", authorization, pw, perr)
			}
		default:
			if !isUnauthorized(perr, "Bearer") || pw != "" {
				t.Fatalf("%q: = %q, %v; want 401", authorization, pw, perr)
			}
		}
		// The generic schemes give the header as it is.
		g, gerr := security.OAuth2[string]{DisableAutoError: disable}.Authenticate(ctx, r)
		o, oerr := security.OpenIDConnect[string]{OpenIDConnectURL: "u", DisableAutoError: disable}.Authenticate(ctx, r)
		if g != o || (gerr == nil) != (oerr == nil) {
			t.Fatalf("%q: OAuth2 (%q, %v), OpenIDConnect (%q, %v)", authorization, g, gerr, o, oerr)
		}
		if authorization != "" && (g != authorization || gerr != nil) {
			t.Fatalf("%q: OAuth2 = %q, %v", authorization, g, gerr)
		}
		if authorization == "" && g != "" {
			t.Fatalf("OAuth2 gave %q for no header", g)
		}
	})
}

// A password request form, whatever its values: the answer is 200 exactly when FastAPI
// would give 200 (username and password not empty, grant_type absent or exactly "password"),
// and the form that arrived is the form that was sent.
func FuzzOAuth2PasswordRequestFormBinding(f *testing.F) {
	f.Add("johndoe", "secret", "password", "me items", false, false)
	f.Add("", "secret", "", "", true, false)
	f.Add("u", "p", "password\n", "a b", false, false)
	f.Add("a b", "c=d&e", "Password", "\x1c", true, false)
	// "grant_type=" present and empty: None for the non-strict form, a pattern error for the strict one.
	f.Add("u", "p", "", "", false, true)
	f.Add("u", "p", "", "", true, true)
	app := fastapi.New()
	type out struct {
		Strict       bool     `json:"strict"`
		GrantType    *string  `json:"grant_type"`
		Username     string   `json:"username"`
		Password     string   `json:"password"`
		Scopes       []string `json:"scopes"`
		ClientID     *string  `json:"client_id"`
		ClientSecret *string  `json:"client_secret"`
	}
	fastapi.Post(app, "/login", func(_ context.Context, in struct {
		Form security.OAuth2PasswordRequestForm `depends:""`
	}) (any, error) {
		x := in.Form
		return out{false, x.GrantType, x.Username, x.Password, x.Scopes(), x.ClientID, x.ClientSecret}, nil
	}, fastapi.Name("login"))
	fastapi.Post(app, "/strict", func(_ context.Context, in struct {
		Form security.OAuth2PasswordRequestFormStrict `depends:""`
	}) (any, error) {
		x := in.Form
		return out{true, &x.GrantType, x.Username, x.Password, x.Scopes(), x.ClientID, x.ClientSecret}, nil
	}, fastapi.Name("strict"))
	if err := app.Build(); err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, username, password, grantType, scope string, strict, sendEmptyGrant bool) {
		for _, v := range []string{username, password, grantType, scope} {
			if !utf8.ValidString(v) {
				t.Skip() // a form field is UTF-8 text
			}
		}
		form := url.Values{"username": {username}, "password": {password}, "scope": {scope}}
		if grantType != "" || strict || sendEmptyGrant {
			form.Set("grant_type", grantType)
		}
		path := "/login"
		if strict {
			path = "/strict"
		}
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, r)
		wantOK := username != "" && password != "" && (grantType == "" && !strict || grantType == "password")
		if (rec.Code == http.StatusOK) != wantOK || (rec.Code != http.StatusOK && rec.Code != http.StatusUnprocessableEntity) {
			t.Fatalf("%s %v: %d %s, want ok=%v", path, form, rec.Code, rec.Body, wantOK)
		}
		if !wantOK {
			return
		}
		var got out
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Username != username || got.Password != password || got.Strict != strict {
			t.Fatalf("sent %q %q, got %+v", username, password, got)
		}
		if want := (security.OAuth2PasswordRequestForm{Scope: scope}).Scopes(); strings.Join(got.Scopes, "\x00") != strings.Join(want, "\x00") {
			t.Fatalf("scope %q: got %q, want %q", scope, got.Scopes, want)
		}
	})
}
