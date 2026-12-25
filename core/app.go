package core

import (
	"context"
	"errors"
	"iter"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// App is a FastAPI Go application (FastAPI: fastapi.FastAPI). It implements
// http.Handler and can be served by uvicorn.Run, net/http or any other server.
//
// Routes, providers and options are registered on the App before it is built.
// Build compiles the route table, the dependency graph, the codecs and the
// OpenAPI document. It runs automatically on the first request, in Startup, in
// fastapitest.New and when the OpenAPI document is requested. After Build the
// App is immutable as far as serving goes: ServeHTTP only reads it, so any
// number of requests can be served concurrently. Registrations that happen
// after Build (a late route, provider or build check) make the next Build or
// request compile again; the requests in flight keep using the previous build.
// AddMiddleware is the exception: as in Starlette it is an error after the app
// has been built.
//
// The app-level defaults given to New (Tags, Dependencies, Responses, ...) are
// kept in the App's own configuration; the root router of the App does not
// carry a copy.
type App struct {
	cfg      appConfig
	router   *APIRouter
	webhooks *APIRouter
	state    datastructures.State

	// overrides is the dependency override registry (FastAPI:
	// app.dependency_overrides).
	overrides depgraph.OverrideStore
	// limits are the semaphores of the max_concurrency tags (P3-08); they outlive
	// the dependency graphs, which are compiled again when the overrides change.
	limits depgraph.LimitStore

	// lifespan is the runtime of the lifespan function (see Startup).
	lifespan lifespanRuntime

	// serverError is the handler for errors that reach the server-error layer
	// (FastAPI: the exception handler registered for Exception or 500). It is
	// read when the stack is assembled; nil selects the default 500 response.
	serverError serverErrorHandler
	// exc holds the handlers of ExceptionHandler and StatusExceptionHandler (guarded
	// by mu); the exception layer takes a snapshot when the stack is assembled.
	exc excRegistry

	// mu guards middlewares, checks, checkGen and frozen. It is never held while
	// a check or a middleware factory runs.
	mu          sync.Mutex
	middlewares []Middleware
	checks      []func() error
	// checkGen counts registrations that invalidate a build in progress.
	checkGen int
	// frozen is set when the first build starts and never cleared: AddMiddleware
	// panics from then on, even after invalidate.
	frozen bool
	// buildMu serialises compilations; buildOwner is the goroutine compiling
	// (0 if none), used to detect a build that re-enters itself.
	buildMu    sync.Mutex
	buildOwner atomic.Uint64
	// built is the result of the last Build; nil means "not built yet" (or
	// invalidated by a later registration).
	built atomic.Pointer[builtApp]
	// tasks tracks the goroutines that run BackgroundTasks after the response (see
	// pipeline_after.go); Shutdown waits for them.
	tasks taskRegistry
	// sseKeepAlive is the idle time after which an SSE stream sends a ping comment; 0
	// means sseKeepAliveInterval. Only tests set it (FastAPI: the private _PING_INTERVAL).
	sseKeepAlive time.Duration
	// docs holds what New prepared for the docs routes (docs.go).
	docs *docsState
	// openAPIFn replaces the OpenAPI generator when set (SetOpenAPIFunc); guarded by mu.
	openAPIFn func(*App) (*openapi.Document, error)
	// extProtocols and extAttached are what extension packages attached with UseExtProtocol
	// and AttachExtInputs (ext_protocol.go); guarded by mu.
	extProtocols []ExtProtocol
	extAttached  []*extAttach
	// exporters are what extension packages added with AddExporter (export_cli.go); guarded
	// by mu.
	exporters []appExporter
	// dispatch is the router of the last compilation (see routerHandler), used by
	// URLPathFor.
	dispatch atomic.Pointer[dispatch.Dispatcher]
}

// New creates an App (FastAPI: FastAPI(...)).
//
// Every constructor argument of FastAPI 0.168 has a counterpart, except the
// deprecated ones. Unless noted, the option applies to the App only; options of
// the Option type are accepted at every level (see api.md §8).
//
//	FastAPI argument                  FastAPI Go
//	--------------------------------  -----------------------------------------------
//	debug                             Debug
//	title, version                    Title, Version
//	summary, description              Summary, Description (DocOption)
//	terms_of_service                  TermsOfService
//	contact, license_info             Contact, License (openapi.Contact / License)
//	servers                           Servers (openapi.Server)
//	openapi_tags                      OpenAPITags (openapi.Tag)
//	openapi_external_docs             OpenAPIExternalDocs
//	openapi_url                       OpenAPIURL ("" disables the document and the docs)
//	docs_url, redoc_url               DocsURL, RedocURL ("" disables)
//	swagger_ui_oauth2_redirect_url    SwaggerUIOAuth2RedirectURL ("" disables)
//	swagger_ui_init_oauth             SwaggerUIInitOAuth
//	swagger_ui_parameters             SwaggerUIParameters
//	root_path_in_servers              RootPathInServers
//	separate_input_output_schemas     SeparateInputOutputSchemas
//	redirect_slashes                  RedirectSlashes
//	dependencies                      Dependencies (Option)
//	default_response_class            ResponseClass[R]() (Option)
//	responses                         Responses (Option)
//	callbacks                         Callbacks (Option)
//	deprecated                        Deprecated (Option)
//	include_in_schema                 IncludeInSchema (Option)
//	generate_unique_id_function       GenerateUniqueID (Option)
//	strict_content_type               StrictContentType (Option)
//	max_body_size                     MaxBodySize (Option)
//	form_limits                       MaxFormFields, MaxFormFiles, MaxFormPartSize (Option)
//	lifespan                          Lifespan
//	webhooks                          Webhooks (or App.Webhooks)
//	middleware                        App.AddMiddleware
//	exception_handlers                ExceptionHandler, StatusExceptionHandler
//	telemetry                         Telemetry (the telemetry package provides the Instrumentation)
//	(none)                            Tags (extension: FastAPI() has no tags=),
//	                                  ParallelDependencies (extension)
//	routes, on_startup, on_shutdown,  not provided (deprecated in FastAPI; use the
//	on_event, root_path               registration functions and Lifespan; the root
//	                                  path comes from the server, e.g. uvicorn --root-path)
//
// The remaining attributes of FastAPI are App.State (app.state), App.Debug
// (app.debug), App.Webhooks (app.webhooks) and App.ClearOverrides /
// Override (app.dependency_overrides).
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
			debug:                      envDebug(),
		},
		router: &APIRouter{},
		state:  datastructures.State{},
	}
	for _, o := range opts {
		if o != nil {
			o.applyApp(&a.cfg)
		}
	}
	a.tasks.setLimit(a.cfg.backgroundWorkers)
	a.webhooks = a.cfg.webhooks
	if a.webhooks == nil {
		a.webhooks = NewRouter()
	}
	a.wireRouting()
	a.docs = newDocsState(&a.cfg)
	a.setupDocs()
	return a
}

func (a *App) apiRouter() *APIRouter { return a.router }

// Debug reports whether debug mode is on (FastAPI: app.debug, option Debug).
//
// In debug mode:
//   - an unhandled error or panic is answered with a traceback page instead of the
//     plain "Internal Server Error" 500. As in Starlette the page is HTML (collapsible
//     frames, 7 source lines around each frame with the line highlighted) when the
//     client accepts text/html, and plain text otherwise; the frames are those of the
//     Go stack of the panic, innermost first, and the title is "FastAPI Go Debugger".
//     The page shows the panic value, file paths and source code, but no request
//     data: header values (Authorization, Cookie) and the query string are not shown;
//   - a request to an app that failed to build is answered with the definition errors
//     (see Build) instead of the plain 500;
//   - Startup logs a reminder and the route table with log/slog.
//
// It is for development. The pages expose the panic value, which can contain
// sensitive data, the source code and the layout of the server, so never enable it in
// production. Unhandled errors are also logged with log/slog (with the panic value)
// unless an srverr.Reporter handles them.
func (a *App) Debug() bool { return a.cfg.debug }

// ServeHTTP implements http.Handler. The first call builds the app (see Build);
// if that fails, the definition errors are logged once and every request is
// answered with a plain 500, because there is no usable app to serve it.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b := a.built.Load()
	if b == nil {
		b = a.build()
	}
	if b.err != nil {
		a.serveBuildFailure(w, r, b)
		return
	}
	b.handler.ServeHTTP(w, a.withConn(r, b))
}

// Startup builds the app, resolves lifespan-scoped dependencies and runs the
// lifespan function (ASGI lifespan.startup). uvicorn calls it through its
// Lifespan interface; fastapitest calls it with fastapitest.WithLifespan.
//
// It returns the Build error if there is one, in which case the lifespan
// function does not run. A second Startup without a Shutdown in between is an
// error. The lifespans of the App and of the routers it includes run as one
// chain (see Lifespan); a lifespan that fails stops the ones that started.
//
// Startup also resolves the lifespan-scoped dependencies of the routes (FastAPI:
// Depends(scope="lifespan")) before the lifespan functions run: each one once, the
// independent ones at the same time, and with the overrides as they are now, so set
// Override before Startup. Shutdown cleans them up after the shutdown functions. Without
// Startup a request that needs one fails with a server error. If one fails, Startup
// returns its error (the errors of all that failed, joined) and the ones that did resolve are
// cleaned up.
//
// There is no readiness gate: a request that reaches ServeHTTP before Startup has
// finished is served without the lifespan state. uvicorn and fastapitest start the
// lifespan before they accept a request; an app served by another server must do
// the same.
func (a *App) Startup(ctx context.Context) error {
	if err := a.Build(); err != nil {
		return err
	}
	a.logDebugStartup(ctx)
	if a.cfg.instr != nil {
		// FastAPI: the telemetry wrapper of the lifespan sets up the exporters at
		// lifespan.startup, before the application's own lifespan runs.
		a.cfg.instr.Startup(ctx)
	}
	return a.lifespan.start(ctx, a, a.lifespanChain())
}

// shutdownGrace is the time the lifespan shutdown functions get when the wait for
// the background tasks used up the context given to Shutdown.
const shutdownGrace = 5 * time.Second

// Shutdown runs the shutdown part of the lifespan (ASGI lifespan.shutdown). It
// does nothing when the app has not been started or was already shut down, so it
// is safe to call it unconditionally. The app can be started again afterwards.
//
// Shutdown first waits for the running BackgroundTasks, then runs the shutdown
// functions of the lifespan chain in reverse order of startup (see Lifespan).
// ctx bounds the wait; the shutdown functions run with ctx too, so it should only
// end on a forced exit (uvicorn.Run first calls WaitBackground with a context that
// ends at the graceful timeout, which cancels the tasks, so this wait finds nothing
// left; the tasks that ignored the cancellation and were given up there are not waited
// for here). If the wait ends because ctx is done, the tasks are
// cancelled with context.Cause(ctx) as the cause of their contexts, and are given
// a second to return (a task that has not returned by then is logged and no longer
// waited for, so a task that ignores its context cannot hold the shutdown). Shutdown
// returns that cause joined with the shutdown errors, and the shutdown functions
// still run: they get a context that keeps ctx's values
// but not its cancellation and ends 5 seconds later (an expired ctx would make a
// pool.Shutdown(ctx) or srv.Shutdown(ctx) in a shutdown function fail at once).
// Otherwise they get ctx itself.
func (a *App) Shutdown(ctx context.Context) error {
	// The server lets the requests in flight finish, background tasks included,
	// before the lifespan shutdown runs (uvicorn waits for the request tasks, then
	// sends lifespan.shutdown), so that a task can still use what the lifespan
	// closes.
	werr := a.waitBackgroundLive(ctx)
	sctx := ctx
	if ctx.Err() != nil {
		var cancel context.CancelFunc
		sctx, cancel = context.WithTimeout(context.WithoutCancel(ctx), shutdownGrace)
		defer cancel()
	}
	lerr := a.lifespan.stop(sctx)
	if a.cfg.instr != nil {
		// FastAPI flushes the exporters it added once the lifespan has completed shutdown.
		a.cfg.instr.Shutdown(sctx)
	}
	return errors.Join(werr, lerr)
}

// IncludeRouter includes r (FastAPI: app.include_router). Inclusion is live:
// routes added to r later are visible through the app. The merge rules, the
// prefix checks and the definition errors (reported by Build) are those of
// APIRouter.IncludeRouter.
func (a *App) IncludeRouter(r *APIRouter, opts ...IncludeOption) {
	a.router.IncludeRouter(r, opts...)
}

// AddRoute registers a plain net/http handler (Starlette: app.add_route). With
// nil methods an http.HandlerFunc is GET (and HEAD) and any other http.Handler
// takes every method; GET always brings HEAD along, unlike API routes. Path parameters are available through (*http.Request).PathValue. See
// APIRouter.AddRoute.
func (a *App) AddRoute(path string, methods []string, h http.Handler, opts ...RouteOption) {
	a.router.AddRoute(path, methods, h, opts...)
}

// AddMiddleware adds a middleware (FastAPI: app.add_middleware). As in FastAPI,
// the middleware added last is the outermost one, outside the middleware added
// earlier and outside the exception handling, but inside the server-error layer.
// Panics raised by a middleware or by the code below it are therefore turned
// into a 500 response.
//
// It panics if mw is nil, or if the app has already been built (Starlette:
// "Cannot add middleware after an application has started").
func (a *App) AddMiddleware(mw Middleware) {
	if mw == nil {
		panic("fastapi: AddMiddleware: nil middleware")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.frozen {
		panic("fastapi: AddMiddleware: cannot add middleware after the app has been built (Starlette: Cannot add middleware after an application has started)")
	}
	a.middlewares = append(a.middlewares, mw)
}

// Webhooks returns the router whose routes are documented as OpenAPI webhooks
// (FastAPI: app.webhooks).
func (a *App) Webhooks() *APIRouter { return a.webhooks }

// ClearOverrides removes every dependency override (FastAPI:
// app.dependency_overrides = {}).
func (a *App) ClearOverrides() { a.overrides.Clear() }

// State returns the app state (Starlette: app.state): one map for the whole
// application, created by New. It is not synchronised; fill it before serving or
// guard your own writes. Request.State is a different thing: a per-request copy
// of the state returned by the lifespan function.
func (a *App) State() datastructures.State { return a.state }

// Routes iterates the effective routes, including routes behind included routers
// (FastAPI: fastapi.routing.iter_route_contexts).
func (a *App) Routes() iter.Seq[RouteContext] {
	panic(notImplemented)
}
