package core

import (
	"context"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/openapi"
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
// Build compiles the dependencies of every route into a graph (internal/depgraph/graph.go) and
// reports, together with the other definition errors: a type that nothing
// provides, a cycle (A depends on B depends on A), and a violation of the scope
// rules of FastAPI's DependencyScopeError (see Scope).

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
func Provide[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, error), opts ...di.ProvideOption) {
	if fn == nil {
		panic("fastapi: Provide: nil provider function")
	}
	addProvider(r, depgraph.NewFuncProvider(fn, false, func(ctx context.Context, in In) (T, di.Cleanup, error) {
		v, err := fn(ctx, in)
		return v, nil, err
	}, opts))
}

// ProvideWithCleanup registers a provider of T that needs teardown (FastAPI: a
// dependency with yield). Its default scope is ScopeRequest. See Provide for the
// registration rules. A nil Cleanup is allowed and means "nothing to clean up".
func ProvideWithCleanup[In, T any](r Registrar, fn func(ctx context.Context, in In) (T, di.Cleanup, error), opts ...di.ProvideOption) {
	if fn == nil {
		panic("fastapi: ProvideWithCleanup: nil provider function")
	}
	addProvider(r, depgraph.NewFuncProvider(fn, true, fn, opts))
}

// ProvideValue registers a fixed value of T (for singletons built in main, such
// as a *sql.DB). The value is shared by all requests and is never cleaned up.
func ProvideValue[T any](r Registrar, v T) {
	addProvider(r, depgraph.NewValueProvider(v))
}

// ProvideSecurity registers a security scheme as the provider of T (FastAPI:
// using an OAuth2PasswordBearer, APIKeyHeader, ... instance as a dependency).
// Routes that depend on T, directly or indirectly, document the scheme in
// OpenAPI. The schemes of package security implement SecurityScheme. A nil
// interface panics; a typed nil (a nil *MyScheme) is a Build error.
//
// A scheme that has a `Validate() error` method (every scheme of package security that has
// something to configure does, see security.Validate) is checked here, and a configuration
// error (an APIKeyHeader without a Name, an OAuth2PasswordBearer without a TokenURL) is a
// Build error instead of a scheme that rejects or accepts every request by mistake.
func ProvideSecurity[T any](r Registrar, s SecurityScheme[T], opts ...di.ProvideOption) {
	if s == nil {
		panic("fastapi: ProvideSecurity: nil security scheme")
	}
	p := depgraph.NewSecurityProvider(reflect.TypeFor[T](), depgraph.SecurityScheme{
		Value: s,
		// Describe is not called for a nil scheme (typed nil included).
		Describe: func() (string, SecuritySchemeObject) {
			return s.SecuritySchemeName(), s.OpenAPISecurityScheme()
		},
		Authenticate: func(ctx context.Context, conn any) (any, error) {
			c, _ := conn.(HTTPConnection) // a nil conn stays a nil HTTPConnection
			v, err := s.Authenticate(ctx, c)
			return v, err
		},
	}, opts)
	validateScheme(p, s)
	duplicateTypeHint(r, p)
	addProvider(r, p)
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
// A lifespan-scoped dependency (ScopeLifespan) is resolved once, by Startup, with the
// overrides of that moment: set its Override before Startup (fastapitest.New starts the
// app, so override before creating the client). An override that is set or cleared after
// Startup, for a dependency that Startup resolved, makes the requests that use it fail
// with a server error; FastAPI keeps serving the value resolved at startup. An override
// of a lifespan dependency that has no scope of its own takes the scope of the provider it
// replaces. A change made while a request runs applies from the next request.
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
	app.setOverride(depgraph.NewFuncProvider(fn, false, func(ctx context.Context, in In) (T, di.Cleanup, error) {
		v, err := fn(ctx, in)
		return v, nil, err
	}, nil))
}

// OverrideWithCleanup is Override for a provider with teardown.
func OverrideWithCleanup[T, In any](app *App, fn func(ctx context.Context, in In) (T, di.Cleanup, error)) {
	if fn == nil {
		panic("fastapi: OverrideWithCleanup: nil override function")
	}
	app.setOverride(depgraph.NewFuncProvider(fn, true, fn, nil))
}

// OverrideValue replaces the provider of T with a fixed value.
func OverrideValue[T any](app *App, v T) {
	app.setOverride(depgraph.NewValueProvider(v))
}

// ClearOverride removes the override of T (FastAPI: del
// app.dependency_overrides[original]).
func ClearOverride[T any](app *App) {
	if app == nil {
		panic("fastapi: ClearOverride: nil App")
	}
	app.overrides.Delete(reflect.TypeFor[T]())
}

// SecurityScheme is implemented by security schemes (FastAPI: SecurityBase and
// its subclasses, which are also the callable dependency).
//
// Authenticate extracts the credential T from the request or WebSocket
// handshake; it returns an *HTTPException (normally 401, with a WWW-Authenticate
// header) when the credential is missing and the scheme reports errors
// automatically (FastAPI: auto_error). SecuritySchemeName and OpenAPISecurityScheme
// carry the OpenAPI metadata (FastAPI: scheme_name and model): routes that
// depend on T, directly or indirectly, are documented with the scheme.
//
// The schemes of package security implement it. A scheme must be safe for
// concurrent use and report the same name and object on every call.
type SecurityScheme[T any] interface {
	Authenticate(ctx context.Context, conn HTTPConnection) (T, error)
	// SecuritySchemeName is the key under components.securitySchemes
	// (FastAPI: scheme_name, default the class name). It must not be empty.
	SecuritySchemeName() string
	// OpenAPISecurityScheme is the OpenAPI Security Scheme Object (FastAPI:
	// SecurityBase.model). It must not be nil; it is read once, when the scheme
	// is registered.
	OpenAPISecurityScheme() SecuritySchemeObject
}

// SecuritySchemeObject is the OpenAPI Security Scheme Object of a scheme
// (FastAPI: openapi.models.SecurityBase and its subclasses). It is an alias of
// openapi.SecurityScheme: *openapi.APIKey, *openapi.HTTPBase, *openapi.HTTPBearer,
// *openapi.OAuth2 and *openapi.OpenIdConnect, which marshal their members in the
// order FastAPI writes them.
type SecuritySchemeObject = openapi.SecurityScheme
