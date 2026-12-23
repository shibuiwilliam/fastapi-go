package core

import (
	"context"
	"net/http"

	"example.com/fx/core/datastructures"
)

// App is the application object (FastAPI).
//
// Create one with [New].
type App struct {
	// Title is shown in the docs.
	Title  string
	routes []string
}

// New creates an App (FastAPI(...)).
func New(opts ...AppOption) *App {
	a := &App{}
	for _, o := range opts {
		o.applyApp(a)
	}
	return a
}

// Build compiles the application and reports every definition error at once.
func (a *App) Build() error {
	if a.Title == "" {
		return &BuildError{Problems: []string{"title is empty"}}
	}
	return nil
}

// ServeHTTP implements http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {}

func (a *App) appOf() *App { return a }

// AppOption configures an App. It is sealed: only this package implements it.
type AppOption interface{ applyApp(*App) }

type titleOpt string

func (t titleOpt) applyApp(a *App) { a.Title = string(t) }

// Title sets the application title (FastAPI(title=...)).
func Title(s string) AppOption { return titleOpt(s) }

// RouteOption configures a route. It is sealed.
type RouteOption interface{ applyRoute() }

type modelOpt struct{}

func (modelOpt) applyRoute() {}

// Registrar is anything routes can be registered on (App or APIRouter).
type Registrar interface {
	appOf() *App
}

// Get registers a GET route (app.get).
func Get[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
}

// ResponseModel overrides the response model (response_model=). T cannot be
// inferred, so callers always write ResponseModel[T]().
func ResponseModel[T any]() RouteOption { return modelOpt{} }

// StreamChunks streams the values received from ch.
func StreamChunks[T ~string | ~[]byte](r Registrar, ch <-chan T) int { return 0 }

// Noop has unnamed parameters, a variadic tail and no result.
func Noop(string, ...int) {}

// Override replaces a provider. The parameters are named like packages in
// scope of the root file.
func Override[T any](app *App, core int, context context.Context) (old T) {
	return old
}

// Quiet returns nothing and takes nothing.
func Quiet() {}

// LifespanFunc runs around the application's lifetime.
type LifespanFunc func(ctx context.Context, app *App) error

// Handler is another name for LifespanFunc (an alias of an alias).
type Handler = LifespanFunc

// Middleware wraps an http.Handler.
type Middleware func(http.Handler) http.Handler

// HeadersOf copies the request headers.
func HeadersOf(h http.Header) datastructures.Headers {
	return datastructures.Headers{}
}
