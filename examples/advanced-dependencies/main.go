// Command advanced-dependencies ports the FastAPI page "Advanced Dependencies"
// (docs/en/docs/advanced/advanced-dependencies.md, docs_src/dependencies/tutorial011.py
// and tutorial011_non_an.py).
//
// A parameterized dependency is a callable instance: FixedContentQueryChecker("bar")
// holds the fixed content and its __call__ declares the request parameters. In Go the
// instance is a closure: newChecker takes the fixed content and returns the provider,
// whose input struct declares the parameters. The provider is registered with
// fastapi.Provide like any function.
//
//	go run ./examples/advanced-dependencies
package main

import (
	"context"
	"maps"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// FixedContentIncluded is what the checker returns (the bool of
// Annotated[bool, Depends(checker)]): a named type identifies the dependency.
//
//docs:start included
type FixedContentIncluded bool

//docs:end included

// checkerIn is the parameters of FixedContentQueryChecker.__call__.
//
//docs:start checker
type checkerIn struct {
	Q string `query:"q" default:""`
}

//docs:end checker

// newChecker is
//
//	class FixedContentQueryChecker:
//	    def __init__(self, fixed_content: str):
//	        self.fixed_content = fixed_content
//
//	    def __call__(self, q: str = ""):
//	        if q:
//	            return self.fixed_content in q
//	        return False
//
//docs:start new-checker
func newChecker(fixedContent string) func(context.Context, checkerIn) (FixedContentIncluded, error) {
	return func(ctx context.Context, in checkerIn) (FixedContentIncluded, error) {
		if in.Q != "" {
			return FixedContentIncluded(strings.Contains(in.Q, fixedContent)), nil
		}
		return false, nil
	}
}

//docs:end new-checker

// newApp is tutorial011 (and tutorial011_non_an): checker = FixedContentQueryChecker("bar").
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, newChecker("bar"))
	fastapi.Get(app, "/query-checker/", func(ctx context.Context, in struct {
		FixedContentIncluded FixedContentIncluded `depends:""`
	}) (any, error) {
		return struct {
			FixedContentInQuery bool `json:"fixed_content_in_query"`
		}{bool(in.FixedContentIncluded)}, nil
	}, fastapi.Name("read_query_check"))
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/dependencies-advanced to its app.
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{"011": newApp})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

func main() {
	uvicorn.Main(newApp())
}
