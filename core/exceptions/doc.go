// Package exceptions implements the exception types of package fastapi
// (github.com/shibuiwilliam/fastapi-go), after FastAPI's exceptions.py:
// HTTPException, WebSocketException, RequestValidationError,
// WebSocketRequestValidationError, ResponseValidationError,
// DependencyScopeError and BuildError.
//
// This is an implementation package. Do not import it: import
// github.com/shibuiwilliam/fastapi-go, which re-exports the API under the same
// names (fastapi.HTTPException is the same type as HTTPException). The package
// has no compatibility guarantee. The exception handlers and their registration
// live in package core, because they need the App and the Request.
package exceptions
