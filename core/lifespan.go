package core

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// LifespanFunc is a lifespan (FastAPI: the lifespan= async context manager of
// FastAPI() and APIRouter()). The function is the part before the yield and runs
// at Startup; the returned State is merged into the lifespan state that every
// request receives as a shallow copy (Request.State, Starlette: request.state);
// the returned ShutdownFunc, if non-nil, is the part after the yield and runs at
// Shutdown. An error aborts startup (uvicorn exits with code 3); the
// ShutdownFunc returned together with an error is not run, because that
// lifespan did not start.
//
// The lifespans of an App and of the routers it includes form one chain (see
// Lifespan). app is the App that is starting, as in FastAPI (a router's
// lifespan receives the app too).
type LifespanFunc func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error)

// ShutdownFunc is the shutdown part of a LifespanFunc (the code after yield).
type ShutdownFunc func(ctx context.Context) error

// LifespanOption is the type of Lifespan: it is accepted by New and by
// NewRouter.
type LifespanOption interface {
	AppOption
	RouterOption
}

type lifespanOption struct{ fn LifespanFunc }

func (o lifespanOption) applyApp(c *appConfig)       { c.lifespan = o.fn }
func (o lifespanOption) applyRouter(c *routerConfig) { c.lifespan = o.fn }

// Lifespan sets the lifespan of an App or of an APIRouter (FastAPI: lifespan= of
// FastAPI() and of APIRouter()). The deprecated on_startup, on_shutdown and
// on_event are not provided.
//
// The lifespans of the App and of the routers included in it (IncludeRouter,
// also through other routers) run as one chain, as FastAPI merges them
// (_merge_lifespan_context):
//
//   - Startup runs the App's lifespan first, then each included router's in
//     the order of inclusion, depth first: a router, then the routers it
//     includes, then the next sibling. Shutdown runs the shutdown parts in the
//     reverse order. A shutdown part that fails does not stop the others.
//   - The State values are merged into one; when a key is returned by several
//     lifespans, the one that started first (the parent) wins.
//   - If a lifespan fails at startup, the lifespans that already started are shut
//     down in reverse order and Startup returns the startup error (joined with
//     the errors of those shutdowns, if any).
//   - A router included twice runs its lifespan twice, as in FastAPI.
//
// Lifespan-scoped dependencies (ProvideScope(ScopeLifespan), Depends(scope="lifespan")
// in FastAPI) are resolved by Startup before the first function of the chain runs and
// cleaned up by Shutdown after the last shutdown function, so every function of the chain
// finds them started (see App.Startup).
//
// Differences from FastAPI, which merges when include_router is called: the
// chain is read at Startup, so a router included into a child after the child was
// included is part of it (inclusion is live, see IncludeRouter), and the shutdown
// parts of the lifespans that started are always run, as with a Python lifespan
// that wraps its yield in try/finally. The lifespan of an *App mounted with Mount
// is not part of the chain (Starlette's Mount does not start it).
//
// Startup and Shutdown of an App are serialised, and a lifespan function runs
// while that lock is held: calling Startup or Shutdown of the same App from inside
// a LifespanFunc or a ShutdownFunc deadlocks. Starting a mounted sub-application
// from its parent's lifespan is fine (it is another App).
func Lifespan(fn LifespanFunc) LifespanOption { return lifespanOption{fn} }
