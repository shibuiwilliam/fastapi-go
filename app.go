package fastapi

import (
	"context"
	"iter"
	"net/http"
)

// App is a FastAPI Go application (FastAPI: fastapi.FastAPI). It implements
// http.Handler and can be served by uvicorn.Run, net/http or any other server.
//
// Routes, providers and options are registered on the App before it is built.
// Build compiles the route table, the dependency graph, the codecs and the
// OpenAPI document. It runs automatically on the first request, in Startup, in
// fastapitest.New and when the OpenAPI document is requested.
type App struct {
	cfg    appConfig
	router *APIRouter
}

// New creates an App (FastAPI: FastAPI(...)).
func New(opts ...AppOption) *App {
	a := &App{
		cfg: appConfig{
			title:                      "FastAPI",
			version:                    "0.1.0",
			openAPIURL:                 "/openapi.json",
			docsURL:                    "/docs",
			redocURL:                   "/redoc",
			swaggerUIOAuth2RedirectURL: "/docs/oauth2-redirect",
			redirectSlashes:            true,
			rootPathInServers:          true,
			separateInputOutputSchemas: true,
		},
		router: &APIRouter{},
	}
	for _, o := range opts {
		o.applyApp(&a.cfg)
	}
	return a
}

func (a *App) apiRouter() *APIRouter { return a.router }

// ServeHTTP implements http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	panic(notImplemented)
}

// Build compiles the app and reports every definition error at once (missing
// providers, dependency cycles, scope violations, path/tag mismatches) as a
// *BuildError. It is idempotent and safe to call concurrently.
func (a *App) Build() error {
	panic(notImplemented)
}

// Startup builds the app, resolves lifespan-scoped dependencies and runs the
// lifespan function (ASGI lifespan.startup). uvicorn calls it through its
// Lifespan interface; fastapitest calls it with fastapitest.WithLifespan.
func (a *App) Startup(ctx context.Context) error {
	panic(notImplemented)
}

// Shutdown runs the lifespan shutdown and the cleanups of lifespan-scoped
// dependencies in reverse order (ASGI lifespan.shutdown).
func (a *App) Shutdown(ctx context.Context) error {
	panic(notImplemented)
}

// IncludeRouter includes r (FastAPI: app.include_router). Inclusion is live:
// routes added to r later are visible through the app.
func (a *App) IncludeRouter(r *APIRouter, opts ...IncludeOption) {
	a.router.IncludeRouter(r, opts...)
}

// Mount serves h under path (Starlette: app.mount). h receives the request with
// the mount prefix moved into the root path. Only Name is accepted as an option.
func (a *App) Mount(path string, h http.Handler, opts ...RouteOption) {
	a.router.Mount(path, h, opts...)
}

// AddRoute registers a plain net/http handler (Starlette: app.add_route). A nil
// methods slice means GET, and HEAD is added automatically for GET (unlike API
// routes). Path parameters are available through (*http.Request).PathValue.
func (a *App) AddRoute(path string, methods []string, h http.Handler, opts ...RouteOption) {
	a.router.AddRoute(path, methods, h, opts...)
}

// AddMiddleware adds a middleware (FastAPI: app.add_middleware). As in FastAPI,
// the middleware added last is the outermost one.
func (a *App) AddMiddleware(mw Middleware) {
	panic(notImplemented)
}

// Webhooks returns the router whose routes are documented as OpenAPI webhooks
// (FastAPI: app.webhooks).
func (a *App) Webhooks() *APIRouter {
	panic(notImplemented)
}

// ClearOverrides removes every dependency override (FastAPI:
// app.dependency_overrides = {}).
func (a *App) ClearOverrides() {
	panic(notImplemented)
}

// State returns the app state (Starlette: app.state).
func (a *App) State() State {
	panic(notImplemented)
}

// URLPathFor builds the path of the named route (Starlette: app.url_path_for).
func (a *App) URLPathFor(name string, params map[string]string) (string, error) {
	panic(notImplemented)
}

// Routes iterates the effective routes, including routes behind included routers
// (FastAPI: fastapi.routing.iter_route_contexts).
func (a *App) Routes() iter.Seq[RouteContext] {
	panic(notImplemented)
}

// OpenAPIJSON returns the OpenAPI document as JSON with FastAPI's key order
// (FastAPI: json.dumps(app.openapi())). A typed accessor returning the openapi
// package's document model is added with the openapi package (P5).
func (a *App) OpenAPIJSON() ([]byte, error) {
	panic(notImplemented)
}
