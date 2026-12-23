// Package di is a fixture implementation package below core.
package di

import "context"

// Scope is the lifetime of a dependency (Depends(scope=...)).
type Scope int

// The scopes of a dependency.
const (
	// ScopeFunction lives for one handler call.
	ScopeFunction Scope = iota
	// ScopeRequest lives for one request.
	ScopeRequest
	// ScopeLifespan lives for the application's lifetime.
	ScopeLifespan
	scopeCount
)

// String implements fmt.Stringer.
func (s Scope) String() string { return [...]string{"function", "request", "lifespan"}[s] }

// MaxDepth is an untyped constant.
const MaxDepth = 32

// Cleanup releases a dependency after use (the code after yield).
type Cleanup func(ctx context.Context) error

// Dependency is a declared dependency.
type Dependency struct{ spec int }

// Dep declares a dependency (Depends(...)).
func Dep(opts ...Cleanup) Dependency { return Dependency{} }
