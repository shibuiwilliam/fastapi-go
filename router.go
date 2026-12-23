package fastapi

import "net/http"

// Registrar is implemented by *App and *APIRouter. The package-level
// registration functions (Get, Post, Provide, ...) accept either.
type Registrar interface {
	apiRouter() *APIRouter
}

// APIRouter groups routes, providers and defaults (FastAPI: fastapi.APIRouter).
type APIRouter struct {
	cfg routerConfig
}

// NewRouter creates an APIRouter (FastAPI: APIRouter(...)).
func NewRouter(opts ...RouterOption) *APIRouter {
	r := &APIRouter{}
	for _, o := range opts {
		o.applyRouter(&r.cfg)
	}
	return r
}

func (r *APIRouter) apiRouter() *APIRouter { return r }

// IncludeRouter includes child (FastAPI: router.include_router). Including a
// router into itself or creating an inclusion cycle is reported by Build.
func (r *APIRouter) IncludeRouter(child *APIRouter, opts ...IncludeOption) {
	panic(notImplemented)
}

// Mount serves h under path (Starlette: router.mount).
func (r *APIRouter) Mount(path string, h http.Handler, opts ...RouteOption) {
	panic(notImplemented)
}

// AddRoute registers a plain net/http handler (Starlette: router.add_route).
func (r *APIRouter) AddRoute(path string, methods []string, h http.Handler, opts ...RouteOption) {
	panic(notImplemented)
}
