package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// TestGolden replays compat/cases/graphql/* against the answers of FastAPI with
// Strawberry (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "graphql", tutorials, nil)
}

// test_tutorial/test_graphql/test_tutorial001 of FastAPI: test_query.
//
//docs:start test-query
func TestQuery(t *testing.T) {
	t.Parallel()
	fastapitest.New(t, newApp()).
		Post("/graphql", fastapitest.JSON(map[string]string{"query": "{ user { name, age } }"})).
		AssertStatus(200).
		AssertJSON(`{"data": {"user": {"name": "Patrick", "age": 100}}}`)
}

//docs:end test-query
