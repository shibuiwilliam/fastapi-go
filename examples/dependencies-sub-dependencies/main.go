// Command dependencies-sub-dependencies ports the FastAPI tutorial page
// "Sub-dependencies" (docs/en/docs/tutorial/dependencies/sub-dependencies.md,
// docs_src/dependencies/tutorial005.py and tutorial005_non_an.py).
//
// query_or_cookie_extractor depends on query_extractor, and the path operation depends
// on query_or_cookie_extractor. Each Python function is a provider; a provider's own
// input struct declares the sub-dependencies with `depends:""`, next to the parameters
// it reads itself. The graph is resolved from the types.
//
//	go run ./examples/dependencies-sub-dependencies
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// Query is what query_extractor returns, q. A named type identifies the dependency; ""
// stands for None, which query_or_cookie_extractor treats the same (`if not q`).
//
//docs:start query-type
type Query string

//docs:end query-type

// QueryOrCookie is what query_or_cookie_extractor returns: the query, or the cookie
// (which may be None).
//
//docs:start cookie-type
type QueryOrCookie struct{ Value *string }

//docs:end cookie-type

// queryExtractor is
//
//	def query_extractor(q: str | None = None):
//	    return q
//
//docs:start query-extractor
func queryExtractor(ctx context.Context, in struct {
	Q *string `query:"q"`
}) (Query, error) {
	if in.Q == nil {
		return "", nil
	}
	return Query(*in.Q), nil
}

//docs:end query-extractor

// queryOrCookieExtractor is
//
//	def query_or_cookie_extractor(
//	    q: Annotated[str, Depends(query_extractor)],
//	    last_query: Annotated[str | None, Cookie()] = None,
//	):
//	    if not q:
//	        return last_query
//	    return q
//
//docs:start cookie-extractor
func queryOrCookieExtractor(ctx context.Context, in struct {
	Q         Query   `depends:""`
	LastQuery *string `cookie:"last_query"`
}) (QueryOrCookie, error) {
	if in.Q == "" {
		return QueryOrCookie{in.LastQuery}, nil
	}
	q := string(in.Q)
	return QueryOrCookie{&q}, nil
}

//docs:end cookie-extractor

// newApp is tutorial005 (and tutorial005_non_an).
//
//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, queryExtractor)
	fastapi.Provide(app, queryOrCookieExtractor)
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		QueryOrDefault QueryOrCookie `depends:""`
	}) (any, error) {
		return struct {
			QOrCookie *string `json:"q_or_cookie"`
		}{in.QueryOrDefault.Value}, nil
	}, fastapi.Name("read_query"))
	return app
}

//docs:end app

// tutorials maps the case name under compat/cases/dependencies-sub-dependencies to its app.
// 100-error-order is not a tutorial file (error_order.go).
var tutorials = func() map[string]func() *fastapi.App {
	m := withNonAnnotated(map[string]func() *fastapi.App{"005": newApp})
	m["100-error-order"] = errorOrderApp
	return m
}()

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
