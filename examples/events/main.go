// Command events ports the FastAPI "Lifespan Events" page
// (docs/en/docs/advanced/events.md, docs_src/events/tutorial003.py).
//
// A lifespan is a function given to fastapi.Lifespan: the code before the yield
// of Python's async context manager runs at startup, and the ShutdownFunc it
// returns (the code after the yield) runs at shutdown. uvicorn.Run, fastapitest.New
// and App.Startup / App.Shutdown run it.
//
// The deprecated @app.on_event("startup") and ("shutdown") of tutorial001 and
// tutorial002 do not exist in FastAPI Go: put that code in the lifespan.
//
//	go run ./examples/events --port 8000
package main

import (
	"context"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// fakeAnswerToEverythingMLModel is the "model": it multiplies x by 42.
func fakeAnswerToEverythingMLModel(x float64) float64 { return x * 42 }

// Models is the registry of loaded models (the module-level ml_models dict of the
// tutorial, here owned by the app so that tests do not share it).
//
//docs:start models-type
type Models struct {
	mu sync.RWMutex
	m  map[string]func(float64) float64
}

//docs:end models-type

// NewModels returns an empty registry.
func NewModels() *Models { return &Models{m: map[string]func(float64) float64{}} }

// Get returns the model called name.
func (r *Models) Get(name string) (func(float64) float64, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.m[name]
	return f, ok
}

// Len returns the number of loaded models.
func (r *Models) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.m)
}

func (r *Models) set(name string, f func(float64) float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[name] = f
}

func (r *Models) clear() {
	r.mu.Lock()
	defer r.mu.Unlock()
	clear(r.m)
}

// lifespan is tutorial003:
//
//	@asynccontextmanager
//	async def lifespan(app: FastAPI):
//	    # Load the ML model
//	    ml_models["answer_to_everything"] = fake_answer_to_everything_ml_model
//	    yield
//	    # Clean up the ML models and release the resources
//	    ml_models.clear()
//
//docs:start lifespan
func lifespan(models *Models) fastapi.LifespanFunc {
	return func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		models.set("answer_to_everything", fakeAnswerToEverythingMLModel)
		return nil, func(ctx context.Context) error {
			models.clear()
			return nil
		}, nil
	}
}

//docs:end lifespan

// Prediction is the response of predict.
type Prediction struct {
	Result float64 `json:"result"`
}

//docs:start predict-in
type predictIn struct {
	X      float64 `query:"x"`
	Models *Models `depends:""`
}

//docs:end predict-in

//docs:start predict
func predict(ctx context.Context, in predictIn) (any, error) {
	model, ok := in.Models.Get("answer_to_everything")
	if !ok {
		// Python: a KeyError, which is a 500.
		panic("model answer_to_everything is not loaded")
	}
	return Prediction{Result: model(in.X)}, nil
}

//docs:end predict

//docs:start app
func newApp(models *Models) *fastapi.App {
	app := fastapi.New(fastapi.Lifespan(lifespan(models)))
	fastapi.ProvideValue(app, models)
	fastapi.Get(app, "/predict", predict)
	return app
}

//docs:end app

// newStateApp shows the State that a lifespan returns (Starlette: lifespan state,
// read with request.state). The lifespan of a router is merged with the app's: it
// starts after it, stops before it, and when both return the same key the app's
// value wins.
//
//docs:start state-app
func newStateApp() *fastapi.App {
	app := fastapi.New(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		return fastapi.State{"app": "app", "who": "app"}, nil, nil
	}))
	router := fastapi.NewRouter(fastapi.Lifespan(func(ctx context.Context, app *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		return fastapi.State{"router": "router", "who": "router"}, nil, nil
	}))
	app.IncludeRouter(router)
	fastapi.Get(app, "/state", readState)
	return app
}

//docs:end state-app

//docs:start read-state
func readState(ctx context.Context, in struct{ R *fastapi.Request }) (any, error) {
	return in.R.State(), nil
}

//docs:end read-state

func main() {
	uvicorn.Main(newApp(NewModels()))
}
