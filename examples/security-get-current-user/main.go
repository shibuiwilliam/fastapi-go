// Command security-get-current-user ports the FastAPI tutorial page "Get Current User"
// (docs/en/docs/tutorial/security/get-current-user.md, docs_src/security/tutorial002.py).
//
//	go run ./examples/security-get-current-user --port 8000
//
// The token is turned into a user by a dependency; the path operation asks for the user.
// The decoding here is a stand-in (it appends "fakedecoded"): the tutorial adds real
// password hashing and JWT tokens a page later.
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Token is the credential of the OAuth2PasswordBearer scheme.
type Token string

// User is the pydantic model of the tutorial. The optional members are pointers, which
// are null in the JSON when they are not set (FastAPI: `email: str | None = None`).
type User struct {
	Username string  `json:"username"`
	Email    *string `json:"email"`
	FullName *string `json:"full_name"`
	Disabled *bool   `json:"disabled"`
}

// CurrentUser is the user provided by getCurrentUser. It is a named type of its own
// because dependencies are keyed by type.
type CurrentUser User

func fakeDecodeToken(token Token) User {
	email, fullName := "john@example.com", "John Doe"
	return User{Username: string(token) + "fakedecoded", Email: &email, FullName: &fullName}
}

// getCurrentUser is
//
//	async def get_current_user(token: Annotated[str, Depends(oauth2_scheme)]):
//	    user = fake_decode_token(token)
//	    return user
func getCurrentUser(ctx context.Context, in struct {
	Token Token `depends:""`
}) (CurrentUser, error) {
	return CurrentUser(fakeDecodeToken(in.Token)), nil
}

// readUsersMe is
//
//	@app.get("/users/me")
//	async def read_users_me(current_user: Annotated[User, Depends(get_current_user)]):
//	    return current_user
func readUsersMe(ctx context.Context, in struct {
	CurrentUser CurrentUser `depends:""`
}) (any, error) {
	return in.CurrentUser, nil
}

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	fastapi.Provide(app, getCurrentUser)
	fastapi.Get(app, "/users/me", readUsersMe)
	return app
}

func main() {
	uvicorn.Main(newApp())
}
