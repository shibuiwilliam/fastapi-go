package main

import (
	"net/http"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tests of docs_src/events/tutorial003
// (tests/test_tutorial/test_events/test_tutorial003.py): the model is loaded when
// the lifespan starts and released when it ends. fastapitest.New is Starlette's
// "with TestClient(app)": it runs the lifespan, and Close (t.Cleanup) ends it.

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
func TestStateVariant(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newStateApp())
	c.Get("/state").AssertStatus(http.StatusOK).
		AssertJSON(`{"app":"app","router":"router","who":"app"}`)
}
