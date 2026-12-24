package main

import (
	"context"
	"net/http"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/dependencies-testing/* against the real FastAPI's answers
// (status, headers, body and /openapi.json). The Python module sets
// app.dependency_overrides when it is imported, so the apps are the ones with the override
// in place; OpenAPI still documents the original dependency's parameters. 001 and
// 001-non-an are the tutorial (the same Go app: the twins only differ in the use of
// Annotated); 002-overrides has more overrides (overrides_test.go).
func TestGolden(t *testing.T) {
	t.Parallel()
	tutorial := func() http.Handler { return newTestApp() }
	ports := map[string]func() http.Handler{
		"001": tutorial, "001-non-an": tutorial,
		"002-overrides": func() http.Handler {
			app, log := overridesApp()
			return golden.WithSendLog(app, log, "/log")
		},
	}
	golden.RunPage(t, "../../compat", "dependencies-testing", ports, nil)
}

// The tests of docs_src/dependency_testing/tutorial001.py
// (tests/test_tutorial/test_testing_dependencies/test_tutorial001.py): with the override
// in place, both endpoints get skip=5 and limit=10 whatever the query says; q still
// comes from the override's own parameter.

// overrideDependency is
//
//	async def override_dependency(q: str | None = None):
//	    return {"q": q, "skip": 5, "limit": 10}
//
//docs:start override-fn
func overrideDependency(ctx context.Context, in struct {
	Q *string `query:"q"`
}) (CommonParameters, error) {
	return CommonParameters{Q: in.Q, Skip: 5, Limit: 10}, nil
}

//docs:end override-fn

// newTestApp is the app with
//
//	app.dependency_overrides[common_parameters] = override_dependency
//
//docs:start new-test-app
func newTestApp() *fastapi.App {
	app := newApp()
	fastapi.Override(app, overrideDependency)
	return app
}

//docs:end new-test-app

//docs:start test-items
func TestOverrideInItems(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newTestApp())
	c.Get("/items/").AssertStatus(200).
		AssertJSON(`{"message":"Hello Items!","params":{"q":null,"skip":5,"limit":10}}`)
	c.Get("/items/?q=foo").AssertStatus(200).
		AssertJSON(`{"message":"Hello Items!","params":{"q":"foo","skip":5,"limit":10}}`)
	c.Get("/items/?q=foo&skip=100&limit=200").AssertStatus(200).
		AssertJSON(`{"message":"Hello Items!","params":{"q":"foo","skip":5,"limit":10}}`)
}

//docs:end test-items

// The override is app-wide: the other endpoint is overridden as well.
func TestOverrideInUsers(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newTestApp())
	c.Get("/users/").AssertStatus(200).
		AssertJSON(`{"message":"Hello Users!","params":{"q":null,"skip":5,"limit":10}}`)
	c.Get("/users/?q=foo").AssertStatus(200).
		AssertJSON(`{"message":"Hello Users!","params":{"q":"foo","skip":5,"limit":10}}`)
	c.Get("/users/?q=foo&skip=100&limit=200").AssertStatus(200).
		AssertJSON(`{"message":"Hello Users!","params":{"q":"foo","skip":5,"limit":10}}`)
}

// test_normal_app: with the overrides removed (app.dependency_overrides = None) the real
// dependency answers. Overrides can be changed between requests, also after the client
// was created.
//
//docs:start test-normal
func TestNormalApp(t *testing.T) {
	t.Parallel()
	app := newTestApp()
	c := fastapitest.New(t, app)
	c.Get("/items/?q=foo&skip=100&limit=200").AssertStatus(200).
		AssertJSON(`{"message":"Hello Items!","params":{"q":"foo","skip":5,"limit":10}}`)
	app.ClearOverrides()
	c.Get("/items/?q=foo&skip=100&limit=200").AssertStatus(200).
		AssertJSON(`{"message":"Hello Items!","params":{"q":"foo","skip":100,"limit":200}}`)
}

//docs:end test-normal

// A value can replace the dependency too (OverrideValue), and ClearOverride removes the
// override of one type (del app.dependency_overrides[common_parameters]).
//
//docs:start test-value
func TestOverrideValue(t *testing.T) {
	t.Parallel()
	app := newApp()
	fastapi.OverrideValue(app, CommonParameters{Skip: 1, Limit: 2})
	c := fastapitest.New(t, app)
	c.Get("/users/?skip=9").AssertStatus(200).
		AssertJSON(`{"message":"Hello Users!","params":{"q":null,"skip":1,"limit":2}}`)
	fastapi.ClearOverride[CommonParameters](app)
	c.Get("/users/?skip=9").AssertStatus(200).
		AssertJSON(`{"message":"Hello Users!","params":{"q":null,"skip":9,"limit":100}}`)
}

//docs:end test-value
