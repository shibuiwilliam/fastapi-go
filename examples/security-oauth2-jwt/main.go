// Command security-oauth2-jwt ports the FastAPI tutorial page "OAuth2 with
// Password (and hashing), Bearer with JWT tokens"
// (docs/en/docs/tutorial/security/oauth2-jwt.md, docs_src/security/tutorial004.py).
//
// The Python tutorial uses PyJWT and pwdlib (Argon2). This example stays within
// the standard library: jwt.go implements the HS256 subset that the tutorial
// needs, and password hashing is a clearly marked stand-in (see hash.go). A
// real application would add github.com/golang-jwt/jwt/v5 and
// golang.org/x/crypto/argon2 in its own go.mod.
package main

import (
	"context"
	"maps"
	"net/http"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// To get a string like this run: openssl rand -hex 32
//
//docs:start settings
const (
	secretKey                = "09d25e094faa6ca2556c818166b7a9563b93f7099f6f0f4caa6cf63b88e8d3e7"
	accessTokenExpireMinutes = 30
)

//docs:end settings

// Token is the response of POST /token (pydantic model Token).
//
//docs:start token-model
type Token struct {
	AccessToken string `json:"access_token"`
	TokenType   string `json:"token_type"`
}

//docs:end token-model

// User is the public user model.
type User struct {
	Username string  `json:"username"`
	Email    *string `json:"email"`
	FullName *string `json:"full_name"`
	Disabled *bool   `json:"disabled"`
}

// UserInDB adds the password hash (class UserInDB(User)). Embedding plays the
// role of model inheritance.
type UserInDB struct {
	User
	HashedPassword string `json:"hashed_password"`
}

// BearerToken is the credential provided by the OAuth2PasswordBearer scheme
// (oauth2_scheme in Python).
//
//docs:start bearer-token
type BearerToken string

//docs:end bearer-token

// CurrentUser is provided by getCurrentUser and ActiveUser by
// getCurrentActiveUser. Both are a User; distinct named types let the
// type-keyed dependency injection tell the two dependencies apart.
//
//docs:start user-types
type (
	CurrentUser User
	ActiveUser  User
)

//docs:end user-types

func strPtr(s string) *string { return &s }

var fakeUsersDB = map[string]UserInDB{
	"johndoe": {
		User: User{
			Username: "johndoe",
			FullName: strPtr("John Doe"),
			Email:    strPtr("johndoe@example.com"),
			Disabled: new(bool),
		},
		HashedPassword: fakeHash("secret"),
	},
}

func getUser(username string) (UserInDB, bool) {
	u, ok := fakeUsersDB[username]
	return u, ok
}

//docs:start authenticate
func authenticateUser(username, password string) (UserInDB, bool) {
	user, ok := getUser(username)
	if !ok {
		verifyPassword(password, dummyHash) // keep timing similar for unknown users
		return UserInDB{}, false
	}
	if !verifyPassword(password, user.HashedPassword) {
		return UserInDB{}, false
	}
	return user, true
}

//docs:end authenticate

// now is the clock that stamps the tokens (datetime.now(UTC) in the tutorial). The test freezes
// it, as compat/python/gen.py freezes the clock of the tutorial, so that the token of a login is
// the one FastAPI made. Checking a token (decodeHS256) always reads the real clock, as PyJWT does.
var now = time.Now

//docs:start create-token
func createAccessToken(subject string, expiresDelta time.Duration) (string, error) {
	// to_encode = {"sub": ...}; to_encode.update({"exp": expire}): sub comes first.
	return encodeHS256([]claim{
		{"sub", subject},
		{"exp", now().UTC().Add(expiresDelta).Unix()},
	}, secretKey)
}

//docs:end create-token

//docs:start credentials-exception
func credentialsException() *fastapi.HTTPException {
	return &fastapi.HTTPException{
		StatusCode: http.StatusUnauthorized,
		Detail:     "Could not validate credentials",
		Headers:    map[string]string{"WWW-Authenticate": "Bearer"},
	}
}

//docs:end credentials-exception

// getCurrentUser is
//
//	async def get_current_user(token: Annotated[str, Depends(oauth2_scheme)]):
//
//docs:start get-current-user
func getCurrentUser(ctx context.Context, in struct {
	Token BearerToken `depends:""`
}) (CurrentUser, error) {
	claims, err := decodeHS256(string(in.Token), secretKey)
	if err != nil {
		return CurrentUser{}, credentialsException()
	}
	username, _ := claims["sub"].(string)
	if username == "" {
		return CurrentUser{}, credentialsException()
	}
	user, ok := getUser(username)
	if !ok {
		return CurrentUser{}, credentialsException()
	}
	return CurrentUser(user.User), nil
}

//docs:end get-current-user

// getCurrentActiveUser is
//
//	async def get_current_active_user(current_user: Annotated[User, Depends(get_current_user)]):
func getCurrentActiveUser(ctx context.Context, in struct {
	User CurrentUser `depends:""`
}) (ActiveUser, error) {
	if in.User.Disabled != nil && *in.User.Disabled {
		return ActiveUser{}, fastapi.NewHTTPException(http.StatusBadRequest, "Inactive user")
	}
	return ActiveUser(in.User), nil
}

// loginForAccessToken is POST /token. The form is a struct dependency
// (form_data: Annotated[OAuth2PasswordRequestForm, Depends()]).
//
//docs:start login
func loginForAccessToken(ctx context.Context, in struct {
	Form security.OAuth2PasswordRequestForm `depends:""`
}) (Token, error) {
	user, ok := authenticateUser(in.Form.Username, in.Form.Password)
	if !ok {
		return Token{}, &fastapi.HTTPException{
			StatusCode: http.StatusUnauthorized,
			Detail:     "Incorrect username or password",
			Headers:    map[string]string{"WWW-Authenticate": "Bearer"},
		}
	}
	accessToken, err := createAccessToken(user.Username, accessTokenExpireMinutes*time.Minute)
	if err != nil {
		return Token{}, err
	}
	return Token{AccessToken: accessToken, TokenType: "bearer"}, nil
}

//docs:end login

// readUsersMe is GET /users/me/ with response model User.
func readUsersMe(ctx context.Context, in struct {
	User ActiveUser `depends:""`
}) (User, error) {
	return User(in.User), nil
}

// readOwnItems is GET /users/me/items/ without a response model.
func readOwnItems(ctx context.Context, in struct {
	User ActiveUser `depends:""`
}) (any, error) {
	return []map[string]string{{"item_id": "Foo", "owner": in.User.Username}}, nil
}

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[BearerToken]{TokenURL: "token"})
	fastapi.Provide(app, getCurrentUser)
	fastapi.Provide(app, getCurrentActiveUser)

	fastapi.Post(app, "/token", loginForAccessToken)
	fastapi.Get(app, "/users/me/", readUsersMe)
	fastapi.Get(app, "/users/me/items/", readOwnItems)
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/security-oauth2-jwt to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"004": newApp})

// withNonAnnotated adds the "-non-an" twin of every tutorial: the tutorial files without
// Annotated behave the same.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(newApp())
}
