package main

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The security schemes of package security are P6 (the scheme of newApp panics until
// then), so these tests build the app of the tutorial with the bearer token read by
// a plain provider and check what the solver and the tutorial's dependencies decide:
// the chain token -> current user -> active user, the 401 of a bad token with its
// WWW-Authenticate header, and the 400 of a disabled user. The tests of
// tests/test_tutorial/test_security/test_tutorial004.py are enabled with P6-06.

func bearerFromHeader(ctx context.Context, in struct {
	Authorization string `header:"authorization" default:""`
}) (BearerToken, error) {
	return BearerToken(strings.TrimPrefix(in.Authorization, "Bearer ")), nil
}

func testApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, bearerFromHeader)
	fastapi.Provide(app, getCurrentUser)
	fastapi.Provide(app, getCurrentActiveUser)
	fastapi.Get(app, "/users/me/", readUsersMe)
	fastapi.Get(app, "/users/me/items/", readOwnItems)
	return app
}

func serve(t *testing.T, app *fastapi.App, target, token string) *fastapitest.Response {
	t.Helper()
	var opts []fastapitest.RequestOption
	if token != "" {
		opts = append(opts, fastapitest.Header("Authorization", "Bearer "+token))
	}
	return fastapitest.New(t, app).Get(target, opts...)
}

func TestCurrentUserChain(t *testing.T) {
	token, err := createAccessToken("johndoe", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(t, testApp(), "/users/me/", token)
	want := `{"username":"johndoe","email":"johndoe@example.com","full_name":"John Doe","disabled":false}`
	if rec.StatusCode != http.StatusOK || rec.Text() != want {
		t.Fatalf("= %d %q, want %q", rec.StatusCode, rec.Body, want)
	}
	rec = serve(t, testApp(), "/users/me/items/", token)
	if rec.StatusCode != http.StatusOK || rec.Text() != `[{"item_id":"Foo","owner":"johndoe"}]` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Body)
	}
}

func TestInvalidTokenIs401(t *testing.T) {
	for _, token := range []string{"", "notatoken", "a.b.c"} {
		rec := serve(t, testApp(), "/users/me/", token)
		if rec.StatusCode != http.StatusUnauthorized || rec.Header.Get("WWW-Authenticate") != "Bearer" ||
			rec.Text() != `{"detail":"Could not validate credentials"}` {
			t.Fatalf("token %q: %d %v %q", token, rec.StatusCode, rec.Header, rec.Body)
		}
	}
}

func TestUnknownUserIs401(t *testing.T) {
	token, err := createAccessToken("nobody", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(t, testApp(), "/users/me/", token)
	if rec.StatusCode != http.StatusUnauthorized || rec.Header.Get("WWW-Authenticate") != "Bearer" {
		t.Fatalf("= %d %v %q", rec.StatusCode, rec.Header, rec.Body)
	}
}

func TestDisabledUserIs400(t *testing.T) {
	disabled := true
	user := fakeUsersDB["johndoe"]
	user.Disabled = &disabled
	fakeUsersDB["johndoe"] = user
	defer func() {
		user.Disabled = new(bool)
		fakeUsersDB["johndoe"] = user
	}()
	token, err := createAccessToken("johndoe", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(t, testApp(), "/users/me/", token)
	if rec.StatusCode != http.StatusBadRequest || rec.Text() != `{"detail":"Inactive user"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Body)
	}
}

func TestOAuth2Tutorial004(t *testing.T) {
	t.Skip("P6-06: the OAuth2PasswordBearer scheme and OAuth2PasswordRequestForm (package security) are P6")
}
