// Command security-oauth2-scopes ports the FastAPI tutorial page "OAuth2 scopes"
// (docs/en/docs/advanced/security/oauth2-scopes.md, docs_src/security/tutorial005.py and
// tutorial005_non_an.py).
//
//	go run ./examples/security-oauth2-scopes --port 8000
//
// The login form carries the scopes the client asks for and the token carries the granted ones
// (the "scope" claim). Each path operation declares the scopes it needs with a `security` tag
// (Security(..., scopes=[...]) in Python), and the dependency that reads the token checks them
// (fastapi.SecurityScopes). Declaring scopes only documents them: the check is the code of
// getCurrentUser.
//
// Like examples/security-oauth2-jwt, this stays within the standard library: jwt.go is a minimal
// HS256 JWT and hash.go a stand-in for the Argon2 password hash of the tutorial (a real
// application would use github.com/golang-jwt/jwt/v5 and golang.org/x/crypto/argon2).
package main

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// To get a string like this run: openssl rand -hex 32
const (
	secretKey                = "09d25e094faa6ca2556c818166b7a9563b93f7099f6f0f4caa6cf63b88e8d3e7"
	accessTokenExpireMinutes = 30
)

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

// UserInDB adds the password hash (class UserInDB(User)).
type UserInDB struct {
	User
	HashedPassword string `json:"hashed_password"`
}

// BearerToken is the credential provided by the OAuth2PasswordBearer scheme.
type BearerToken string

//docs:start user-types

// CurrentUser is provided by getCurrentUser and ActiveUser by getCurrentActiveUser; distinct
// named types let the type-keyed dependency injection tell the two dependencies apart.
type (
	CurrentUser User
	ActiveUser  User
)

//docs:end user-types

func strPtr(s string) *string { return &s }
func boolPtr(b bool) *bool    { return &b }

// The users of the tutorial. Their passwords are "secret" and "secretalice".
var fakeUsersDB = map[string]UserInDB{
	"johndoe": {
		User:           User{Username: "johndoe", FullName: strPtr("John Doe"), Email: strPtr("johndoe@example.com"), Disabled: boolPtr(false)},
		HashedPassword: fakeHash("secret"),
	},
	"alice": {
		User:           User{Username: "alice", FullName: strPtr("Alice Chains"), Email: strPtr("alicechains@example.com"), Disabled: boolPtr(true)},
		HashedPassword: fakeHash("secretalice"),
	},
}

func getUser(username string) (UserInDB, bool) {
	u, ok := fakeUsersDB[username]
	return u, ok
}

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

// now is the clock that stamps the tokens; see examples/security-oauth2-jwt.
var now = time.Now

//docs:start create-token
func createAccessToken(subject, scope string, expiresDelta time.Duration) (string, error) {
	// data={"sub": ..., "scope": ...} with "exp" added last, as in the tutorial.
	return encodeHS256([]claim{
		{"sub", subject},
		{"scope", scope},
		{"exp", now().UTC().Add(expiresDelta).Unix()},
	}, secretKey)
}

//docs:end create-token

// getCurrentUser is
//
//	async def get_current_user(security_scopes: SecurityScopes, token: Annotated[str, Depends(oauth2_scheme)]):
//
// The scopes in security_scopes are those of every path operation that asked for this
// dependency through Security(...) (the tags `security:"..."` of the users below).
//
//docs:start get-current-user
func getCurrentUser(ctx context.Context, in struct {
	Scopes fastapi.SecurityScopes
	Token  BearerToken `depends:""`
}) (CurrentUser, error) {
	//docs:start authenticate-value
	authenticateValue := "Bearer"
	if len(in.Scopes.Scopes) > 0 {
		authenticateValue = fmt.Sprintf("Bearer scope=%q", in.Scopes.ScopeStr())
	}
	credentialsException := &fastapi.HTTPException{
		StatusCode: http.StatusUnauthorized,
		Detail:     "Could not validate credentials",
		Headers:    map[string]string{"WWW-Authenticate": authenticateValue},
	}
	//docs:end authenticate-value
	claims, err := decodeHS256(string(in.Token), secretKey)
	if err != nil {
		return CurrentUser{}, credentialsException
	}
	username, ok := claims["sub"].(string)
	if !ok {
		return CurrentUser{}, credentialsException // no sub (a sub that is not a string was refused by the decoder)
	}
	// scope: str = payload.get("scope", ""); token_scopes = scope.split(" "). A scope claim that
	// is not a string makes the tutorial fail with an AttributeError, which is a 500.
	scope := ""
	if v, present := claims["scope"]; present {
		if scope, ok = v.(string); !ok {
			return CurrentUser{}, fmt.Errorf("the scope claim is %T, not a string", v)
		}
	}
	tokenScopes := strings.Split(scope, " ")
	user, ok := getUser(username)
	if !ok {
		return CurrentUser{}, credentialsException
	}
	//docs:start check-scopes
	for _, required := range in.Scopes.Scopes {
		found := false
		for _, granted := range tokenScopes {
			if granted == required {
				found = true
			}
		}
		if !found {
			return CurrentUser{}, &fastapi.HTTPException{
				StatusCode: http.StatusUnauthorized,
				Detail:     "Not enough permissions",
				Headers:    map[string]string{"WWW-Authenticate": authenticateValue},
			}
		}
	}
	//docs:end check-scopes
	return CurrentUser(user.User), nil
}

//docs:end get-current-user

// getCurrentActiveUser is
//
//	async def get_current_active_user(current_user: Annotated[User, Security(get_current_user, scopes=["me"])]):
//
//docs:start get-current-active-user
func getCurrentActiveUser(ctx context.Context, in struct {
	User CurrentUser `security:"me"`
}) (ActiveUser, error) {
	if in.User.Disabled != nil && *in.User.Disabled {
		return ActiveUser{}, fastapi.NewHTTPException(http.StatusBadRequest, "Inactive user")
	}
	return ActiveUser(in.User), nil
}

//docs:end get-current-active-user

// loginForAccessToken is POST /token: the scopes of the form go into the token.
//
//docs:start login
func loginForAccessToken(ctx context.Context, in struct {
	Form security.OAuth2PasswordRequestForm `depends:""`
}) (Token, error) {
	user, ok := authenticateUser(in.Form.Username, in.Form.Password)
	if !ok {
		return Token{}, fastapi.NewHTTPException(http.StatusBadRequest, "Incorrect username or password")
	}
	accessToken, err := createAccessToken(user.Username, strings.Join(in.Form.Scopes(), " "), accessTokenExpireMinutes*time.Minute)
	if err != nil {
		return Token{}, err
	}
	return Token{AccessToken: accessToken, TokenType: "bearer"}, nil
}

//docs:end login

// readUsersMe is GET /users/me/ with response model User.
//
//docs:start read-users-me
func readUsersMe(ctx context.Context, in struct {
	User ActiveUser `depends:""`
}) (User, error) {
	return User(in.User), nil
}

//docs:end read-users-me

// readOwnItems is GET /users/me/items/: it asks for the scope "items" in addition to "me"
// (Security(get_current_active_user, scopes=["items"])).
//
//docs:start read-own-items
func readOwnItems(ctx context.Context, in struct {
	User ActiveUser `security:"items"`
}) (any, error) {
	return []map[string]string{{"item_id": "Foo", "owner": in.User.Username}}, nil
}

//docs:end read-own-items

// readSystemStatus is GET /status/: Depends(get_current_user), no scopes.
//
//docs:start read-system-status
func readSystemStatus(ctx context.Context, in struct {
	User CurrentUser `depends:""`
}) (any, error) {
	return map[string]string{"status": "ok"}, nil
}

//docs:end read-system-status

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	//docs:start scheme
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[BearerToken]{
		TokenURL: "token",
		Scopes: []security.OAuth2Scope{
			{Name: "me", Description: "Read information about the current user."},
			{Name: "items", Description: "Read items."},
		},
	})
	//docs:end scheme
	fastapi.Provide(app, getCurrentUser)
	fastapi.Provide(app, getCurrentActiveUser)

	fastapi.Post(app, "/token", loginForAccessToken)
	fastapi.Get(app, "/users/me/", readUsersMe)
	fastapi.Get(app, "/users/me/items/", readOwnItems)
	fastapi.Get(app, "/status/", readSystemStatus)
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/security-oauth2-scopes to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"005": newApp})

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
