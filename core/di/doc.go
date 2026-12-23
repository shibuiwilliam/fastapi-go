// Package di implements the declarations of dependency injection of package
// fastapi (github.com/shibuiwilliam/fastapi-go), after the Depends and Security
// markers of FastAPI's params.py and fastapi.security.SecurityScopes: scopes,
// the cleanup and hook types, Dep and Security, and the provider options.
//
// This is an implementation package. Do not import it: import
// github.com/shibuiwilliam/fastapi-go, which re-exports the API under the same
// names (fastapi.Dep is the same function as Dep). The package has no
// compatibility guarantee; identifiers in export.go exist only for the
// framework's own packages and may change at any time.
//
// The Provide and Override functions live in package core. The provider
// registry and the dependency graph are in the internal package
// internal/depgraph; both read the declarations of this package through
// export.go.
package di
