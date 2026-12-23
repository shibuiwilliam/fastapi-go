// Command security-simple-oauth2 ports the FastAPI tutorial page "Simple OAuth2 with
// Password and Bearer" (docs/en/docs/tutorial/security/simple-oauth2.md,
// docs_src/security/tutorial003.py).
//
//	go run ./examples/security-simple-oauth2 --port 8000
//
// POST /token takes the OAuth2 password request form (username and password as form
// fields) and answers the token; GET /users/me needs it. The "hashing" is a stand-in
// (the tutorial's fake_hash_password) and the token is the user name: this example is
// not secure, the next page of the tutorial (see examples/security-oauth2-jwt) adds
// password hashing and signed tokens.
package main

import (
	"context"
	"crypto/subtle"
	"maps"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Token is the credential of the OAuth2PasswordBearer scheme.
type Token string

// User is the pydantic model User of the tutorial.
//
//docs:start user
type User struct {
	Username string  `json:"username"`
	Email    *string `json:"email"`
	FullName *string `json:"full_name"`
	Disabled *bool   `json:"disabled"`
}

//docs:end user

// UserInDB is `class UserInDB(User)`: the user with the password hash. Embedding plays
// the role of inheritance.
//
//docs:start user-in-db
type UserInDB struct {
	User
	HashedPassword string `json:"hashed_password"`
}

//docs:end user-in-db

// CurrentUser and ActiveUser are the users provided by getCurrentUser and
// getCurrentActiveUser (both are a UserInDB in the tutorial; distinct named types let the
// type-keyed dependency injection tell the two dependencies apart).
//
//docs:start user-types
type (
	CurrentUser UserInDB
	ActiveUser  UserInDB
)

//docs:end user-types

//docs:start fake-db
func ptr[T any](v T) *T { return &v }

var fakeUsersDB = map[string]UserInDB{
	"johndoe": {
		User:           User{Username: "johndoe", FullName: ptr("John Doe"), Email: ptr("johndoe@example.com"), Disabled: ptr(false)},
		HashedPassword: "fakehashedsecret",
	},
	"alice": {
		User:           User{Username: "alice", FullName: ptr("Alice Wonderson"), Email: ptr("alice@example.com"), Disabled: ptr(true)},
		HashedPassword: "fakehashedsecret2",
	},
}

func fakeHashPassword(password string) string { return "fakehashed" + password }

func getUser(db map[string]UserInDB, username string) (UserInDB, bool) {
	u, ok := db[username]
	return u, ok
}

//docs:end fake-db

// fakeDecodeToken "decodes" the token to a user. This doesn't provide any security at
// all (the tutorial says so too): anyone who knows a user name is that user.
func fakeDecodeToken(token Token) (UserInDB, bool) {
	return getUser(fakeUsersDB, string(token))
}

// getCurrentUser is
//
//	async def get_current_user(token: Annotated[str, Depends(oauth2_scheme)]):
//
//docs:start get-current-user
func getCurrentUser(ctx context.Context, in struct {
	Token Token `depends:""`
}) (CurrentUser, error) {
	user, ok := fakeDecodeToken(in.Token)
	if !ok {
		return CurrentUser{}, &fastapi.HTTPException{
			StatusCode: http.StatusUnauthorized,
			Detail:     "Not authenticated",
			Headers:    map[string]string{"WWW-Authenticate": "Bearer"},
		}
	}
	return CurrentUser(user), nil
}

//docs:end get-current-user

// getCurrentActiveUser is
//
//	async def get_current_active_user(current_user: Annotated[User, Depends(get_current_user)]):
//
//docs:start get-active-user
func getCurrentActiveUser(ctx context.Context, in struct {
	User CurrentUser `depends:""`
}) (ActiveUser, error) {
	if in.User.Disabled != nil && *in.User.Disabled {
		return ActiveUser{}, fastapi.NewHTTPException(http.StatusBadRequest, "Inactive user")
	}
	return ActiveUser(in.User), nil
}

//docs:end get-active-user

// login is
//
//	@app.post("/token")
//	async def login(form_data: Annotated[OAuth2PasswordRequestForm, Depends()]):
//
// The form is a struct dependency; its fields are the form fields of the OAuth2 password
// flow. The hashes are compared in constant time, so that the comparison does not tell how
// much of a guess matched.
//
//docs:start login
func login(ctx context.Context, in struct {
	Form security.OAuth2PasswordRequestForm `depends:""`
}) (any, error) {
	// Returning here for an unknown user is the tutorial's code, and it is a user-enumeration
	// hole: an unknown name is answered faster than a wrong password, which tells an attacker
	// which names exist. Do not copy it; see examples/security-oauth2-jwt, which does the same
	// password work for an unknown user as for a known one.
	user, ok := getUser(fakeUsersDB, in.Form.Username)
	if !ok {
		return nil, fastapi.NewHTTPException(http.StatusBadRequest, "Incorrect username or password")
	}
	hashed := fakeHashPassword(in.Form.Password)
	if subtle.ConstantTimeCompare([]byte(hashed), []byte(user.HashedPassword)) != 1 {
		return nil, fastapi.NewHTTPException(http.StatusBadRequest, "Incorrect username or password")
	}
	return map[string]string{"access_token": user.Username, "token_type": "bearer"}, nil
}

//docs:end login

// readUsersMe is
//
//	@app.get("/users/me")
//	async def read_users_me(current_user: Annotated[User, Depends(get_current_active_user)]):
//
//docs:start read-users-me
func readUsersMe(ctx context.Context, in struct {
	User ActiveUser `depends:""`
}) (any, error) {
	return in.User, nil
}

//docs:end read-users-me

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	fastapi.Provide(app, getCurrentUser)
	fastapi.Provide(app, getCurrentActiveUser)
	fastapi.Post(app, "/token", login)
	fastapi.Get(app, "/users/me", readUsersMe)
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/security-simple-oauth2 to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"003": newApp})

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
