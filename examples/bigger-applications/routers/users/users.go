// Package users is the users router of the bigger-applications example
// (docs_src/bigger_applications/app/routers/users.py).
package users

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Router returns the router (router = APIRouter() with per-route tags).
//
//docs:start router
func Router() *fastapi.APIRouter {
	r := fastapi.NewRouter()
	fastapi.Get(r, "/users/", readUsers, fastapi.Tags("users"))
	fastapi.Get(r, "/users/me", readUserMe, fastapi.Tags("users"))
	fastapi.Get(r, "/users/{username}", readUser, fastapi.Tags("users"))
	return r
}

//docs:end router

//docs:start handlers
func readUsers(ctx context.Context, _ struct{}) (any, error) {
	return []map[string]string{{"username": "Rick"}, {"username": "Morty"}}, nil
}

func readUserMe(ctx context.Context, _ struct{}) (any, error) {
	return map[string]string{"username": "fakecurrentuser"}, nil
}

func readUser(ctx context.Context, in struct {
	Username string `path:"username"`
}) (any, error) {
	return map[string]string{"username": in.Username}, nil
}

//docs:end handlers
