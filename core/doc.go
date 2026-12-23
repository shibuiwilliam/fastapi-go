// Package core implements the public API of package fastapi
// (github.com/shibuiwilliam/fastapi-go): the App, APIRouter, Request,
// WebSocket, dependency injection, request pipeline and response classes of
// FastAPI and the Starlette parts it builds on.
//
// This is an implementation package. Do not import it: import
// github.com/shibuiwilliam/fastapi-go, which re-exports the API under the same
// names (fastapi.App is the same type as App). The package has no
// compatibility guarantee. The methods and fields of the re-exported types are
// documented here, because the root package only declares type aliases.
package core
