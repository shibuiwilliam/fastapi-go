package main

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// frozenNow is the time of the tutorial's clock in compat/cases/security-oauth2-jwt: gen.py
// freezes datetime.now() of the tutorial at 2100-01-01 (FROZEN_NOW there; keep in sync), far
// enough in the future that the tokens do not expire for the real clock that PyJWT and
// decodeHS256 read.
var frozenNow = time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)

func init() {
	now = func() time.Time { return frozenNow }
}

// TestGolden replays compat/cases/security-oauth2-jwt/* (the requests of FastAPI's
// tests/test_tutorial/test_security/test_tutorial004.py plus the JWT claims that PyJWT accepts
// and refuses, and the Authorization header shapes) and compares status, headers, body and
// /openapi.json with what the real FastAPI answered. The tokens of the scenario were made with
// PyJWT, and the login responses carry the token that the tutorial makes at the frozen time, so
// the comparison covers the encoding of the token byte for byte.
//
// The password hash is not compared: the tutorial verifies an Argon2id hash (pwdlib), which the
// standard library cannot check, so hash.go stands in with a salted SHA-256. The scenario only
// uses the passwords that the Argon2 hash of the tutorial accepts and refuses ("secret" and
// others for johndoe), so the outcomes are the same.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "security-oauth2-jwt", tutorials, nil)
}

// test_tutorial/test_security/test_tutorial004.py of FastAPI: the login, then the token.
func TestLoginAndUseTheToken(t *testing.T) {
	c := fastapitest.New(t, newApp())
	login := c.Post("/token", fastapitest.Form("username", "johndoe"), fastapitest.Form("password", "secret")).
		AssertStatus(http.StatusOK)
	var tok Token
	login.JSON(&tok)
	if tok.TokenType != "bearer" || strings.Count(tok.AccessToken, ".") != 2 {
		t.Fatalf("login = %+v", tok)
	}
	c.Get("/users/me/", fastapitest.Header("Authorization", "Bearer "+tok.AccessToken)).
		AssertStatus(http.StatusOK).
		AssertJSON(`{"username":"johndoe","email":"johndoe@example.com","full_name":"John Doe","disabled":false}`)
	c.Get("/users/me/items/", fastapitest.Header("Authorization", "Bearer "+tok.AccessToken)).
		AssertStatus(http.StatusOK).
		AssertJSON(`[{"item_id":"Foo","owner":"johndoe"}]`)
}

// The token for {"sub": "johndoe", "exp": 4102446600} that PyJWT makes (the login response
// in testdata/golden/security-oauth2-jwt/004/responses.json).
const pyJWTToken = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiJqb2huZG9lIiwiZXhwIjo0MTAyNDQ2NjAwfQ.D_KQYbdOO-kFw1MueeqC5Og7CkpTTFHby9RozysfWMg"

func TestEncodeIsPyJWTs(t *testing.T) {
	t.Parallel()
	got, err := createAccessToken("johndoe", accessTokenExpireMinutes*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if got != pyJWTToken {
		t.Errorf("token = %s, want %s", got, pyJWTToken)
	}
}

func TestDecodeClaims(t *testing.T) {
	t.Parallel()
	future, past := time.Now().Add(time.Hour).Unix(), time.Now().Add(-time.Hour).Unix()
	tests := []struct {
		name   string
		claims []claim
		ok     bool
	}{
		{"sub only", []claim{{"sub", "johndoe"}}, true},
		{"not expired", []claim{{"sub", "johndoe"}, {"exp", future}}, true},
		{"expired", []claim{{"sub", "johndoe"}, {"exp", past}}, false},
		{"exp is a string", []claim{{"sub", "johndoe"}, {"exp", "tomorrow"}}, false},
		{"not before the future", []claim{{"sub", "johndoe"}, {"nbf", future}}, false},
		{"not before the past", []claim{{"sub", "johndoe"}, {"nbf", past}}, true},
		{"issued in the future", []claim{{"sub", "johndoe"}, {"iat", future}}, false},
		{"issued in the past", []claim{{"sub", "johndoe"}, {"iat", past}}, true},
		{"sub is a number", []claim{{"sub", 123}}, false},
		{"sub is null", []claim{{"sub", nil}}, false},
		{"jti is a number", []claim{{"sub", "johndoe"}, {"jti", 1}}, false},
		{"audience nobody asked for", []claim{{"sub", "johndoe"}, {"aud", "someone"}}, false},
		{"empty audience", []claim{{"sub", "johndoe"}, {"aud", ""}}, true},
		{"no claims", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			token, err := encodeHS256(tt.claims, secretKey)
			if err != nil {
				t.Fatal(err)
			}
			_, err = decodeHS256(token, secretKey)
			if (err == nil) != tt.ok {
				t.Errorf("decode error = %v, want ok = %v", err, tt.ok)
			}
		})
	}
}

func TestDecodeRefusesForgedTokens(t *testing.T) {
	t.Parallel()
	parts := strings.Split(pyJWTToken, ".")
	for name, token := range map[string]string{
		"wrong key":      mustEncode(t, []claim{{"sub", "johndoe"}}, "not-the-secret"),
		"no signature":   parts[0] + "." + parts[1] + ".",
		"two parts":      parts[0] + "." + parts[1],
		"four parts":     pyJWTToken + ".x",
		"empty":          "",
		"alg none":       "eyJhbGciOiJub25lIiwidHlwIjoiSldUIn0." + parts[1] + ".",
		"bad signature":  parts[0] + "." + parts[1] + "." + strings.Repeat("A", len(parts[2])),
		"payload edited": parts[0] + ".eyJzdWIiOiJhbGljZSJ9." + parts[2],
	} {
		if _, err := decodeHS256(token, secretKey); err == nil {
			t.Errorf("%s: token accepted", name)
		}
	}
	if _, err := decodeHS256(pyJWTToken, secretKey); err != nil {
		t.Errorf("the PyJWT token is refused: %v", err)
	}
}

func mustEncode(t *testing.T, claims []claim, key string) string {
	t.Helper()
	token, err := encodeHS256(claims, key)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// A disabled user is a 400 (the tutorial's database has no disabled user, so the test makes one).
// The tests that change the shared database are not parallel and restore it.
func TestDisabledUserIs400(t *testing.T) {
	disabled := true
	user := fakeUsersDB["johndoe"]
	user.Disabled = &disabled
	fakeUsersDB["johndoe"] = user
	defer func() {
		user.Disabled = new(bool)
		fakeUsersDB["johndoe"] = user
	}()
	rec := fastapitest.New(t, newApp()).Get("/users/me/", fastapitest.Header("Authorization", "Bearer "+pyJWTToken))
	if rec.StatusCode != http.StatusBadRequest || rec.Text() != `{"detail":"Inactive user"}` {
		t.Fatalf("= %d %q", rec.StatusCode, rec.Body)
	}
}
