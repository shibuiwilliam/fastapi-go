package main

import (
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// apps are the two apps of the golden files: 001 is the production app (its database
// already holds "Prod Hero"), 002 is the same app with the Session dependency overridden by
// an empty test database.
var apps = map[string]func() *fastapi.App{
	"001": func() *fastapi.App { return newApp(productionDatabase()) },
	"002": func() *fastapi.App {
		app := newApp(productionDatabase())
		withTestDatabase(app)
		return app
	},
}

// TestGolden replays compat/cases/testing-database/* and compares status, headers, body
// and /openapi.json with what the real FastAPI answered (the Python apps of the cases).
// The override does not change the OpenAPI document.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "testing-database", apps, nil)
}

// TestOverrideIsolatesTheTest is what a test of the page does: it creates a hero through
// the API and finds it in the test database, and the production database does not change.
//
//docs:start test
func TestOverrideIsolatesTheTest(t *testing.T) {
	t.Parallel()
	prod := productionDatabase()
	app := newApp(prod)
	testDB := withTestDatabase(app)
	c := fastapitest.New(t, app)

	c.Post("/heroes/", fastapitest.JSON(map[string]any{"name": "Deadpond", "secret_name": "Dive Wilson"})).
		AssertStatus(200).
		AssertJSON(`{"id":1,"name":"Deadpond","age":null}`)

	if got := len(testDB.rows); got != 1 || testDB.rows[0].SecretName != "Dive Wilson" {
		t.Errorf("test database rows = %+v, want the hero that was created", testDB.rows)
	}
	if got := len(prod.rows); got != 1 || prod.rows[0].Name != "Prod Hero" {
		t.Errorf("production database rows = %+v, want only Prod Hero", prod.rows)
	}
}

//docs:end test

// TestEachTestHasItsOwnDatabase: two apps over the same production database, each with
// its own override, do not see each other's heroes, and run in parallel.
func TestEachTestHasItsOwnDatabase(t *testing.T) {
	t.Parallel()
	prod := productionDatabase()
	for _, name := range []string{"a", "b"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app := newApp(prod)
			withTestDatabase(app)
			c := fastapitest.New(t, app)
			c.Get("/heroes/").AssertStatus(200).AssertJSON(`[]`)
			c.Post("/heroes/", fastapitest.JSON(map[string]any{"name": name, "secret_name": "s"})).
				AssertStatus(200).AssertJSON(`{"id":1,"name":"` + name + `","age":null}`)
			c.Get("/heroes/").AssertStatus(200).AssertJSON(`[{"id":1,"name":"` + name + `","age":null}]`)
		})
	}
}

// TestWithoutOverrideTheProductionDatabaseAnswers: the override is what makes the
// difference, and ClearOverrides (app.dependency_overrides.clear()) takes it away.
//
//docs:start clear
func TestWithoutOverrideTheProductionDatabaseAnswers(t *testing.T) {
	t.Parallel()
	app := newApp(productionDatabase())
	withTestDatabase(app)
	c := fastapitest.New(t, app)
	c.Get("/heroes/").AssertStatus(200).AssertJSON(`[]`)
	app.ClearOverrides()
	c.Get("/heroes/").AssertStatus(200).AssertJSON(`[{"id":1,"name":"Prod Hero","age":99}]`)
}

//docs:end clear
