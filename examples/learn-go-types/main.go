// Command learn-go-types is the example of the page "Go Types for FastAPI
// Developers" (docs/design/public-docs.md appendix A, row LN-01), the Go
// counterpart of FastAPI's "Python Types Intro". It shows the four ideas a
// FastAPI developer needs in Go: struct tags in place of parameter defaults, a
// pointer in place of "X | None", fastapi.Opt for a field that can be unset, and
// generics for code that works with any item type.
//
//	go run ./examples/learn-go-types
package main

import (
	"context"
	"fmt"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start tags

// ListUsersQuery is the input of a handler. Each field says where its value
// comes from (query), and the other tags say what is valid: this is what
// Query(default=10, ge=1, le=100) and friends say in FastAPI.
type ListUsersQuery struct {
	// Role is required: no pointer and no default.
	Role string `query:"role" enum:"admin,member"`
	// Name is optional: a pointer is nil when the client sends nothing.
	Name *string `query:"name" min_length:"2"`
	// Limit is optional with a default, and must be between 1 and 100.
	Limit int `query:"limit" default:"10" ge:"1" le:"100"`
}

//docs:end tags

//docs:start pointers

// User is a response model. Its JSON and its OpenAPI schema come from the
// type: a pointer is "string | None" in the schema and null in the JSON.
type User struct {
	ID       int     `json:"id"`
	Name     string  `json:"name"`
	Nickname *string `json:"nickname"`
}

//docs:end pointers

//docs:start opt

// UserPatch is the body of a PATCH request. A pointer cannot tell "the client
// sent null" from "the client sent nothing". fastapi.Opt can: it is unset,
// null, or a value.
type UserPatch struct {
	Nickname fastapi.Opt[string] `json:"nickname"`
}

// PatchResult says what the handler understood.
type PatchResult struct {
	Nickname string `json:"nickname"`
}

// describe reports which of the three states a patch field is in.
func describe(p UserPatch) PatchResult {
	if !p.Nickname.IsSet() {
		return PatchResult{Nickname: "unchanged"}
	}
	if p.Nickname.IsNull() {
		return PatchResult{Nickname: "cleared"}
	}
	value, _ := p.Nickname.Get()
	return PatchResult{Nickname: fmt.Sprintf("changed to %q", value)}
}

//docs:end opt

//docs:start generics

// firstN returns at most n items. One function serves every item type: the
// compiler checks the types, and no reflection is involved.
func firstN[T any](items []T, n int) []T {
	if n < len(items) {
		return items[:n]
	}
	return items
}

// Item is another response model.
type Item struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

var (
	users = []User{{ID: 1, Name: "Ada"}, {ID: 2, Name: "Grace"}, {ID: 3, Name: "Linus"}}
	items = []Item{{ID: 1, Title: "Keyboard"}, {ID: 2, Title: "Mouse"}}
)

// listUsers and listItems use firstN with different types.
func listUsers(ctx context.Context, in ListUsersQuery) ([]User, error) {
	return firstN(users, in.Limit), nil
}

func listItems(ctx context.Context, in struct {
	Limit int `query:"limit" default:"10" ge:"1"`
}) ([]Item, error) {
	return firstN(items, in.Limit), nil
}

//docs:end generics

func patchUser(ctx context.Context, in struct {
	UserID int       `path:"user_id"`
	Patch  UserPatch `body:""`
}) (PatchResult, error) {
	return describe(in.Patch), nil
}

// newApp builds the application of the page.
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/users/", listUsers)
	fastapi.Get(app, "/items/", listItems)
	fastapi.Patch(app, "/users/{user_id}", patchUser)
	return app
}

func main() {
	uvicorn.Main(newApp())
}
