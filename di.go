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

// Scope is a dependency scope (FastAPI: Depends(scope=...)).
type Scope string

// Dependency scopes. The zero value means "not set": the scope is then
// ScopeRequest for providers that return a Cleanup and unscoped otherwise,
// exactly like FastAPI's computed scope.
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
	scope          Scope
	maxConcurrency int
	concurrent     bool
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
	return provideOption(func(c *provideConfig) { c.maxConcurrency = n })
}

// Concurrent marks the provider as I/O bound so that it may be resolved in
// parallel with its siblings (FastAPI Go extension, CLAUDE.md §7).
func Concurrent(enabled bool) ProvideOption {
	return provideOption(func(c *provideConfig) { c.concurrent = enabled })
}

// Provide registers fn as the provider of T on r (FastAPI: a function
// dependency). fn's In is resolved like a handler's In, so providers can take
// parameters, the body and other dependencies.
func Provide[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...ProvideOption) {
	panic(notImplemented)
}

// ProvideWithCleanup registers a provider of T that needs teardown (FastAPI: a
// dependency with yield). Its default scope is ScopeRequest.
func ProvideWithCleanup[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, Cleanup, error), opts ...ProvideOption) {
	panic(notImplemented)
}

// ProvideValue registers a fixed value of T (for singletons built in main, such
// as a *sql.DB). The value is shared by all requests and is never cleaned up.
func ProvideValue[T any](r Registrar, v T) {
	panic(notImplemented)
}

// ProvideSecurity registers a security scheme as the provider of T (FastAPI:
// using an OAuth2PasswordBearer, APIKeyHeader, ... instance as a dependency).
// Routes that depend on T, directly or indirectly, document the scheme in
// OpenAPI. The schemes of package security implement SecurityScheme.
func ProvideSecurity[T any](r Registrar, s SecurityScheme[T], opts ...ProvideOption) {
	panic(notImplemented)
}

// Override replaces the provider of T app-wide (FastAPI:
// app.dependency_overrides[original] = override). Overrides may be changed at
// any time, also after Build; they take effect for the next request. T can be
// given explicitly as a check: Override[CurrentUser](app, fakeUser).
func Override[T, In any](app *App, fn func(ctx context.Context, in In) (T, error)) {
	panic(notImplemented)
}

// OverrideWithCleanup is Override for a provider with teardown.
func OverrideWithCleanup[T, In any](app *App, fn func(ctx context.Context, in In) (T, Cleanup, error)) {
	panic(notImplemented)
}

// OverrideValue replaces the provider of T with a fixed value.
func OverrideValue[T any](app *App, v T) {
	panic(notImplemented)
}

// ClearOverride removes the override of T (FastAPI: del
// app.dependency_overrides[original]).
func ClearOverride[T any](app *App) {
	panic(notImplemented)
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
