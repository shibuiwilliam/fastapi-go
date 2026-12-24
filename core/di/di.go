package di

import (
	"context"
	"reflect"
	"strings"
)

// Scope is a dependency scope (FastAPI: Depends(scope=...)).
type Scope string

// Dependency scopes. The zero value means "not set": the scope is then
// ScopeRequest for providers that return a Cleanup and unscoped otherwise,
// exactly like FastAPI's computed scope.
//
// Build rejects what FastAPI rejects with DependencyScopeError: a lifespan
// dependency may depend only on lifespan dependencies (it has no request, so no
// parameters or injected values either), a dependency with a Cleanup and the
// scope request may not depend on a dependency whose scope was declared function,
// and a lifespan dependency cannot be nocache.
const (
	// ScopeFunction cleans up after the handler returns, before the response
	// is sent.
	ScopeFunction Scope = "function"
	// ScopeRequest cleans up after the response is sent.
	ScopeRequest Scope = "request"
	// ScopeLifespan resolves once at startup, shares the value across requests
	// and cleans up at shutdown.
	ScopeLifespan Scope = "lifespan"
)

// Cleanup is the teardown half of a dependency with yield. err is the current
// error of the request (nil on success; the handler's error, or an error
// returned by an inner cleanup, otherwise).
//
// A non-nil return value replaces the current error, for example to turn a
// domain error into an *HTTPException (FastAPI: raising inside except). A nil
// return value leaves the current error unchanged: a cleanup cannot clear an
// error, just as a FastAPI dependency that swallows an exception still yields a
// 500. Cleanups run in reverse order of resolution.
type Cleanup func(ctx context.Context, err error) error

// ResolveHook is implemented (usually with a pointer receiver) by struct
// dependencies that need to run code after their fields are populated (FastAPI:
// the body of a class dependency's __init__ or of a function dependency).
// Returning an error stops the request like a raised exception.
type ResolveHook interface {
	Resolve(ctx context.Context) error
}

// CleanupHook is implemented by struct dependencies that need teardown
// (FastAPI: the code after yield). It has the semantics of Cleanup.
type CleanupHook interface {
	Cleanup(ctx context.Context, err error) error
}

// ProvideOption configures a provider registration. It is sealed: use
// [ProvideScope], [ProvideMaxConcurrency] and [Concurrent].
type ProvideOption interface{ applyProvide(c *ProvideConfig) }

type provideOption func(c *ProvideConfig)

func (o provideOption) applyProvide(c *ProvideConfig) { o(c) }

// ProvideScope sets the default scope of the provider. A scope given at the use
// site (`depends:"scope=function"`, DepScope) takes precedence, as in FastAPI
// where the scope belongs to the Depends() marker.
func ProvideScope(s Scope) ProvideOption {
	return provideOption(func(c *ProvideConfig) { c.Scope = s })
}

// ProvideMaxConcurrency limits concurrent executions of the provider across all
// requests and routes (FastAPI: Depends(max_concurrency=n)): at most n run at once and
// the others wait their turn, in the order they came, until a slot is free or their
// context is done. A provider that returns a Cleanup holds its slot until the
// cleanup has run. Cache hits do not take a slot; a nocache use does, each time. An
// Override of the provider keeps the limit unless it sets its own. The
// `max_concurrency=N` tag of a field limits that declaration instead (all routes that use
// the struct share it); both apply to one use. n must be at least 1.
func ProvideMaxConcurrency(n int) ProvideOption {
	return provideOption(func(c *ProvideConfig) { c.MaxConcurrency, c.MaxConcurrencySet = n, true })
}

// Concurrent marks the provider as I/O bound so that it may be resolved in
// parallel with its siblings (a FastAPI Go extension), without the
// route opting in with ParallelDependencies. Only consecutive siblings that are
// Concurrent run together; a sibling that is not keeps its place in the
// sequence. An Override keeps the Concurrent of the provider it replaces. The
// observable result is that of the sequential order, as for ParallelDependencies
// (docs/design/api.md §5.2.6). A Concurrent provider overlaps with its Concurrent
// siblings whatever the route's ParallelDependencies says, including false. Use it
// for I/O-bound providers that do not write shared request state (Request.State is a
// plain map: concurrent writes are a fatal error). The context the provider gets
// lives as long as the request; only a failed earlier sibling cancels it.
func Concurrent(enabled bool) ProvideOption {
	return provideOption(func(c *ProvideConfig) { c.Concurrent = enabled })
}

// Dependency is a dependency used for its side effects (FastAPI: an element of
// dependencies=[...]). Create it with Dep or Security.
type Dependency struct {
	typ    reflect.Type
	scopes []string
	cfg    depConfig
}

// DepOption configures a Dependency.
type DepOption interface{ applyDep(c *depConfig) }

type depConfig struct {
	scope    Scope
	useCache *bool
	// maxConc is the limit of DepMaxConcurrency (maxConcSet tells 0, an error, from no
	// option). limit identifies the declaration: every copy of the Dependency shares it.
	maxConc    int
	maxConcSet bool
	limit      *limitToken
}

// limitToken is the identity of one Dep declaration with a limit.
type limitToken struct{ _ byte }

type depOption func(c *depConfig)

func (o depOption) applyDep(c *depConfig) { o(c) }

// UseCache controls the per-request cache (FastAPI: Depends(use_cache=)). The
// struct tag equivalent is `depends:"nocache"`.
func UseCache(enabled bool) DepOption {
	return depOption(func(c *depConfig) { c.useCache = &enabled })
}

// DepScope sets the scope at the use site (FastAPI: Depends(scope=)). The
// struct tag equivalent is `depends:"scope=function"`.
func DepScope(s Scope) DepOption {
	return depOption(func(c *depConfig) { c.scope = s })
}

// DepMaxConcurrency limits the concurrent executions of the dependency through this
// declaration (FastAPI: Depends(f, max_concurrency=n) in dependencies=[...]). Every
// request that uses this Dependency value, in any route it is given to, shares one limit;
// another Dep[T](DepMaxConcurrency(n)) call is another declaration with a limit of its
// own, as another Depends() is in FastAPI. The struct tag equivalent is
// `depends:"max_concurrency=N"`. n must be at least 1. A declaration limit cannot be
// combined with ScopeLifespan: give the provider ProvideMaxConcurrency instead.
func DepMaxConcurrency(n int) DepOption {
	return depOption(func(c *depConfig) { c.maxConc, c.maxConcSet = n, true })
}

// Dep declares a side-effect dependency on T (FastAPI: Depends(f) in
// dependencies=[...]). Example: Dependencies(Dep[VerifyToken]()).
func Dep[T any](opts ...DepOption) Dependency {
	d := Dependency{typ: reflect.TypeFor[T]()}
	for _, o := range opts {
		o.applyDep(&d.cfg)
	}
	if d.cfg.maxConcSet {
		d.cfg.limit = new(limitToken)
	}
	return d
}

// Security declares a side-effect dependency on T that requires OAuth2 scopes
// (FastAPI: Security(f, scopes=[...]) in dependencies=[...]).
func Security[T any](scopes ...string) Dependency {
	return Dependency{typ: reflect.TypeFor[T](), scopes: scopes}
}

// SecurityScopes is injected into fields of this type (FastAPI:
// fastapi.security.SecurityScopes). Scopes holds the scopes required by every
// dependant up the chain, deduplicated in order. Each dependency gets its own copy
// of the slice, so it may be changed freely; it is never shared with another
// request or another dependency.
//
// Scopes are a declaration, not a check. A `security:"read"` tag (or
// Security[T]("read")) only puts the scope in the OpenAPI document and in the
// SecurityScopes that the dependencies below it receive; nothing compares them with
// what the credential grants. As in FastAPI, a dependency that takes SecurityScopes
// has to do that itself and fail when the credential lacks a required scope:
//
//	func currentUser(ctx context.Context, in struct {
//		Token  Token `security:"me"`
//		Scopes fastapi.SecurityScopes
//	}) (User, error) {
//		granted := scopesOf(in.Token) // decode the token
//		for _, s := range in.Scopes.Scopes {
//			if !slices.Contains(granted, s) {
//				e := fastapi.NewHTTPException(http.StatusUnauthorized, "Not enough permissions")
//				e.Headers = map[string]string{"WWW-Authenticate": `Bearer scope="` + in.Scopes.ScopeStr() + `"`}
//				return User{}, e
//			}
//		}
//		return userOf(in.Token), nil
//	}
//
// A route that depends on a scheme without any such dependency is documented as
// requiring the scopes but accepts every valid credential.
type SecurityScopes struct {
	// Scopes are the scopes required by every dependant up the chain,
	// deduplicated in order (FastAPI: scopes).
	Scopes []string
}

// ScopeStr returns the scopes joined by spaces (FastAPI: scope_str), for use in
// a WWW-Authenticate header.
func (s SecurityScopes) ScopeStr() string { return strings.Join(s.Scopes, " ") }
