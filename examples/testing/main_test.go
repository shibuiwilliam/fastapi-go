package main

import (
	"context"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// started runs the lifespan of app, as the TestClient context manager does for the
// scenario of FastAPI; the golden replay serves the app without a server.
func started(app *fastapi.App) *fastapi.App {
	if err := app.Startup(context.Background()); err != nil {
		panic(err)
	}
	return app
}

// TestGolden replays compat/cases/testing/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	tutorials := map[string]func() *fastapi.App{
		"001": tutorial001, "002": tutorial002,
		"003":   func() *fastapi.App { return started(tutorial003()) },
		"004":   func() *fastapi.App { return started(tutorial004()) },
		"app-a": appA, "app-b": appB, "app-b-non-an": appB,
	}
	golden.RunPage(t, "../../compat", "testing", tutorials, nil)
}
