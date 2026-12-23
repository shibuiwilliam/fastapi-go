package fastapi

import (
	"context"
	"reflect"
	"strings"
)

// Dependency injection.
//
// Dependencies are identified by type. A field tagged `depends:""` (or
// `security:"..."`) of type T is resolved in this order:
//
//  1. an override registered with Override[T] (app-wide);
//  2. a provider of T registered on the innermost router that owns the route,
//     then on each enclosing router, then on the app;
//  3. T itself when T is a struct dependency: a struct (or pointer to struct)
//     that has tagged or injectable fields, or implements ResolveHook or
//     CleanupHook.
//
// Anything else is a Build error. To have two dependencies of the same Go type,
// give them distinct named types (type AdminUser User); this replaces
// Annotated aliases.
//
// Build compiles the dependencies of every route into a graph (graph.go) and
// reports, together with the other definition errors: a type that nothing
// provides, a cycle (A depends on B depends on A), and a violation of the scope
// rules of FastAPI's DependencyScopeError (see Scope).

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

// ProvideOption configures a provider registration.
type ProvideOption interface{ applyProvide(c *provideConfig) }

type provideConfig struct {
	scope Scope
	// maxConcurrency is the limit given to MaxConcurrency; maxConcurrencySet tells
	// MaxConcurrency(0) (an error) from no option.
	maxConcurrency    int
	maxConcurrencySet bool
	concurrent        bool
}

type provideOption func(c *provideConfig)

func (o provideOption) applyProvide(c *provideConfig) { o(c) }

// ProvideScope sets the default scope of the provider. A scope given at the use
// site (`depends:"scope=function"`, DepScope) takes precedence, as in FastAPI
// where the scope belongs to the Depends() marker.
func ProvideScope(s Scope) ProvideOption {
	return provideOption(func(c *provideConfig) { c.scope = s })
}

// MaxConcurrency limits concurrent executions of the provider across all
// requests (FastAPI: Depends(max_concurrency=n)). A provider that returns a
// Cleanup holds its slot until the cleanup has run. Cache hits do not take a
// slot.
func MaxConcurrency(n int) ProvideOption {
	return provideOption(func(c *provideConfig) { c.maxConcurrency, c.maxConcurrencySet = n, true })
}

// Concurrent marks the provider as I/O bound so that it may be resolved in
// parallel with its siblings (FastAPI Go extension, CLAUDE.md §7).
func Concurrent(enabled bool) ProvideOption {
	return provideOption(func(c *provideConfig) { c.concurrent = enabled })
}

// Provide registers fn as the provider of T on r (FastAPI: a function
// dependency). fn's In is resolved like a handler's In, so providers can take
// parameters, the body and other dependencies.
//
// r is an *App or an *APIRouter. A provider registered on a router is visible to
// the routes of that router and of the routers included into it; the innermost
// registration wins, then the App's. T is the key: a field of exactly this type
// tagged `depends:""` receives the value. Registering T twice on the same
// router or App is a Build error. A problem with the registration (In is not a
// struct, T is error or context.Context, ...) is a Build error as well; a nil fn
// or a nil Registrar panics.
func Provide[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...ProvideOption) {
	if fn == nil {
		panic("fastapi: Provide: nil provider function")
	}
	addProvider(r, newFuncProvider(fn, false, func(ctx context.Context, in In) (T, Cleanup, error) {
		v, err := fn(ctx, in)
		return v, nil, err
	}, opts))
}

// ProvideWithCleanup registers a provider of T that needs teardown (FastAPI: a
// dependency with yield). Its default scope is ScopeRequest. See Provide for the
// registration rules. A nil Cleanup is allowed and means "nothing to clean up".
func ProvideWithCleanup[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, Cleanup, error), opts ...ProvideOption) {
	if fn == nil {
		panic("fastapi: ProvideWithCleanup: nil provider function")
	}
	addProvider(r, newFuncProvider(fn, true, fn, opts))
}

// ProvideValue registers a fixed value of T (for singletons built in main, such
// as a *sql.DB). The value is shared by all requests and is never cleaned up.
func ProvideValue[T any](r Registrar, v T) {
	addProvider(r, newValueProvider(v))
}

// ProvideSecurity registers a security scheme as the provider of T (FastAPI:
// using an OAuth2PasswordBearer, APIKeyHeader, ... instance as a dependency).
// Routes that depend on T, directly or indirectly, document the scheme in
// OpenAPI. The schemes of package security implement SecurityScheme. A nil
// interface panics; a typed nil (a nil *MyScheme) is a Build error.
func ProvideSecurity[T any](r Registrar, s SecurityScheme[T], opts ...ProvideOption) {
	if s == nil {
		panic("fastapi: ProvideSecurity: nil security scheme")
	}
	addProvider(r, newSecurityProvider(s, opts))
}

// Override replaces the provider of T app-wide (FastAPI:
// app.dependency_overrides[original] = override). Overrides may be changed at
// any time, also after Build; they take effect for the next request. T can be
// given explicitly as a check: Override[CurrentUser](app, fakeUser).
//
// An override wins over every provider and over a struct dependency of the same
// type. Its own In is resolved like a provider's. A definition error in the
// override (In is not a struct, T cannot be provided) panics, because an
// override is set by test code, after the definitions were checked.
//
// Overrides are for tests: they replace a provider (or a struct dependency) that
// the app registers for real. Do not rely on an override to satisfy a type that
// has no provider: Build accepts it, since it sees the override, but the type is
// unresolved again after ClearOverride and the request then fails with a 500.
// Build does not look at an override added after Build, so a type that the
// override's own In needs and nothing provides is found only when a request
// resolves it.
func Override[T, In any](app *App, fn func(ctx context.Context, in In) (T, error)) {
	if fn == nil {
		panic("fastapi: Override: nil override function")
	}
	app.setOverride(newFuncProvider(fn, false, func(ctx context.Context, in In) (T, Cleanup, error) {
		v, err := fn(ctx, in)
		return v, nil, err
	}, nil))
}

// OverrideWithCleanup is Override for a provider with teardown.
func OverrideWithCleanup[T, In any](app *App, fn func(ctx context.Context, in In) (T, Cleanup, error)) {
	if fn == nil {
		panic("fastapi: OverrideWithCleanup: nil override function")
	}
	app.setOverride(newFuncProvider(fn, true, fn, nil))
}

// OverrideValue replaces the provider of T with a fixed value.
func OverrideValue[T any](app *App, v T) {
	app.setOverride(newValueProvider(v))
}

// ClearOverride removes the override of T (FastAPI: del
// app.dependency_overrides[original]).
func ClearOverride[T any](app *App) {
	if app == nil {
		panic("fastapi: ClearOverride: nil App")
	}
	app.overrides.delete(reflect.TypeFor[T]())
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
}

type depOption func(c *depConfig)

func (o depOption) applyDep(c *depConfig) { o(c) }

// UseCache controls the per-request cache (FastAPI: Depends(use_cache=)). The
// struct tag equivalent is `depends:"nocache"`.
func UseCache(enabled bool) DepOption {
	return depOption(func(c *depConfig) { c.useCache = ptr(enabled) })
}

// DepScope sets the scope at the use site (FastAPI: Depends(scope=)). The
// struct tag equivalent is `depends:"scope=function"`.
func DepScope(s Scope) DepOption {
	return depOption(func(c *depConfig) { c.scope = s })
}

// Dep declares a side-effect dependency on T (FastAPI: Depends(f) in
// dependencies=[...]). Example: Dependencies(Dep[VerifyToken]()).
func Dep[T any](opts ...DepOption) Dependency {
	d := Dependency{typ: reflect.TypeFor[T]()}
	for _, o := range opts {
		o.applyDep(&d.cfg)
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
// dependant up the chain, deduplicated in order.
type SecurityScopes struct {
	Scopes []string
}

// ScopeStr returns the scopes joined by spaces (FastAPI: scope_str), for use in
// a WWW-Authenticate header.
func (s SecurityScopes) ScopeStr() string { return strings.Join(s.Scopes, " ") }

// SecurityScheme is implemented by security schemes (FastAPI: SecurityBase).
// Authenticate extracts the credential T from the request or WebSocket
// handshake; it returns an *HTTPException (normally 401) when the credential is
// missing and the scheme reports errors automatically.
type SecurityScheme[T any] interface {
	Authenticate(ctx context.Context, conn HTTPConnection) (T, error)
	// SecuritySchemeName is the key under components.securitySchemes
	// (FastAPI: scheme_name, default the class name).
	SecuritySchemeName() string
	// OpenAPISecurityScheme is the OpenAPI Security Scheme Object (FastAPI:
	// SecurityBase.model).
	OpenAPISecurityScheme() SecuritySchemeObject
}

// SecuritySchemeObject is the OpenAPI Security Scheme Object of a scheme.
//
// It is a placeholder for openapi.SecurityScheme, which is introduced with the
// openapi package model (P5). The alias target changes then; only scheme
// implementations are affected.
type SecuritySchemeObject = map[string]any
