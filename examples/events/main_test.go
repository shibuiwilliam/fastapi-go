package main

import (
	"context"
	"os"
	"path/filepath"

	"net/http"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tests of docs_src/events/tutorial003
// (tests/test_tutorial/test_events/test_tutorial003.py): the model is loaded when
// the lifespan starts and released when it ends. fastapitest.New is Starlette's
// "with TestClient(app)": it runs the lifespan, and Close (t.Cleanup) ends it.

//docs:start test-events
func TestEvents(t *testing.T) {
	t.Parallel()
	models := NewModels()
	if models.Len() != 0 {
		t.Fatal("models should be empty")
	}
	c := fastapitest.New(t, newApp(models))
	if _, ok := models.Get("answer_to_everything"); !ok {
		t.Fatal("the lifespan did not load the model")
	}
	c.Get("/predict", fastapitest.Query("x", "2")).AssertStatus(http.StatusOK).AssertJSON(`{"result":84}`)
	c.Close() // the end of the "with TestClient" block
	if models.Len() != 0 {
		t.Fatal("models should be empty after the lifespan")
	}
}

//docs:end test-events

func TestNoLifespanDoesNotLoad(t *testing.T) {
	t.Parallel()
	// Without a lifespan (a TestClient that is not a context manager) the model
	// is not there; the handler reports it instead of panicking.
	models := NewModels()
	fastapitest.New(t, newApp(models), fastapitest.NoLifespan(), fastapitest.RaiseServerExceptions(false)).
		Get("/predict", fastapitest.Query("x", "2")).AssertStatus(http.StatusInternalServerError)
}

func TestPredictValidatesX(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(NewModels()))
	c.Get("/predict", fastapitest.Query("x", "abc")).AssertStatus(http.StatusUnprocessableEntity)
}

func TestOpenAPISchema(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(NewModels()))
	var doc map[string]any
	c.Get("/openapi.json").AssertStatus(http.StatusOK).JSON(&doc)
	op := doc["paths"].(map[string]any)["/predict"].(map[string]any)["get"].(map[string]any)
	if op["summary"] != "Predict" || op["operationId"] != "predict_predict_get" {
		t.Fatalf("operation = %v", op)
	}
}

// The request.state variant: the lifespan returns a State that every request gets
// (a shallow copy), and a router's lifespan adds to it; the app's keys win.
//
//docs:start test-state
func TestStateVariant(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newStateApp())
	c.Get("/state").AssertStatus(http.StatusOK).
		AssertJSON(`{"app":"app","router":"router","who":"app"}`)
}

//docs:end test-state

// started runs the lifespan of app, as the TestClient context manager does for the
// scenarios of FastAPI; the golden replay serves the app without a server.
func started(t *testing.T, app *fastapi.App) *fastapi.App {
	t.Helper()
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown(context.Background()) })
	return app
}

// TestGolden replays compat/cases/events/* against the real FastAPI's answers: the
// startup event (001), the shutdown event (002) and the lifespan (003).
func TestGolden(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	tutorials := map[string]func() *fastapi.App{
		"001": func() *fastapi.App { return started(t, tutorial001()) },
		"002": func() *fastapi.App { return started(t, tutorial002(filepath.Join(dir, "log.txt"))) },
		"003": func() *fastapi.App { return started(t, newApp(NewModels())) },
	}
	golden.RunPage(t, "../../compat", "events", tutorials, nil)
}

// TestShutdownEvent is what tests/test_tutorial/test_events/test_tutorial002.py checks:
// the shutdown event appends to the log file.
func TestShutdownEvent(t *testing.T) {
	t.Parallel()
	log := filepath.Join(t.TempDir(), "log.txt")
	app := tutorial002(log)
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(log); err == nil {
		t.Fatal("log.txt exists before the shutdown")
	}
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(log); err != nil || string(b) != "Application shutdown" {
		t.Errorf("log.txt = %q, %v", b, err)
	}
}
