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
//
// The lower layers are separate implementation packages, which package core
// imports: core/datastructures (Headers, URL, UploadFile and the other
// Starlette data structures), core/responses (the response classes, cookies and
// BackgroundTasks), core/exceptions (the exception types) and core/di (the
// declarations of dependency injection: scopes, Dep, Security and the provider
// options). The Provide and Override functions and the exception handler
// registration stay in this package; the provider registry and the dependency
// graph are the internal packages internal/depgraph, and the analysis and
// binding of input structs is internal/params.
package core
