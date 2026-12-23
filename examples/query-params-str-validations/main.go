// Command query-params-str-validations ports the FastAPI tutorial page "Query
// Parameters and String Validations"
// (docs/en/docs/tutorial/query-params-str-validations.md,
// docs_src/query_params_str_validations/tutorial0xx.py).
//
// Every Python tutorial file declares the same GET /items/ operation with a
// different parameter, so each one is a separate app constructor here. The
// handlers are closures, so fastapi.Name("read_items") restores FastAPI's
// operation name.
package main

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

func itemsResult(q *string) map[string]any {
	results := map[string]any{"items": []map[string]string{{"item_id": "Foo"}, {"item_id": "Bar"}}}
	if q != nil && *q != "" {
		results["q"] = *q
	}
	return results
}

// tutorial001: q: str | None = None
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial004: q: Annotated[str | None, Query(min_length=3, max_length=50,
// pattern="^fixedquery$")] = None
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" min_length:"3" max_length:"50" pattern:"^fixedquery$"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial005: q: Annotated[str, Query(min_length=3)] = "fixedquery"
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q string `query:"q" min_length:"3" default:"fixedquery"`
	}) (any, error) {
		return itemsResult(&in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial006: q: Annotated[str, Query(min_length=3)] (required)
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q string `query:"q" min_length:"3"`
	}) (any, error) {
		return itemsResult(&in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial006c: q: Annotated[str | None, Query(min_length=3)] (required, but
// may be None). A pointer is optional by default; `required:""` makes it
// required while keeping the nullable schema.
func tutorial006c() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" min_length:"3" required:""`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial010: alias, title, description, min/max length, pattern, deprecated.
func tutorial010() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"item-query" title:"Query string" description:"Query string for the items to search in the database that have a good match" min_length:"3" max_length:"50" pattern:"^fixedquery$" deprecated:""`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial011: q: Annotated[list[str] | None, Query()] = None. A slice field
// reads repeated query keys (?q=foo&q=bar). *[]string keeps the
// "list | None = None" schema; a plain []string would be a required list.
func tutorial011() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *[]string `query:"q"`
	}) (any, error) {
		return map[string]any{"q": in.Q}, nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial012: q: Annotated[list[str], Query()] = ["foo", "bar"]. Defaults of
// non-scalar fields are written as JSON.
func tutorial012() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q []string `query:"q" default:"[\"foo\",\"bar\"]"`
	}) (any, error) {
		return map[string]any{"q": in.Q}, nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorial014: hidden_query: Annotated[str | None, Query(include_in_schema=False)] = None
func tutorial014() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		HiddenQuery *string `query:"hidden_query" hidden:""`
	}) (any, error) {
		if in.HiddenQuery != nil {
			return map[string]any{"hidden_query": *in.HiddenQuery}, nil
		}
		return map[string]any{"hidden_query": "Not found"}, nil
	}, fastapi.Name("read_items"))
	return app
}

// ItemID is a query value with a custom validator (tutorial015:
// Annotated[str | None, AfterValidator(check_valid_id)]). A Validate error is
// reported as {"type": "value_error", "msg": "Value error, <error>", ...}.
type ItemID string

// Validate implements schema.Validator.
func (id ItemID) Validate() error {
	if !strings.HasPrefix(string(id), "isbn-") && !strings.HasPrefix(string(id), "imdb-") {
		// The message is user-facing and must match FastAPI, hence capitalized.
		return errors.New(`Invalid ID format, it must start with "isbn-" or "imdb-"`) //nolint:staticcheck // ST1005: user-facing validation message
	}
	return nil
}

var data = map[ItemID]string{
	"isbn-9781529046137": "The Hitchhiker's Guide to the Galaxy",
	"imdb-tt0371724":     "The Hitchhiker's Guide to the Galaxy",
	"isbn-9781439512982": "Isaac Asimov: The Complete Stories, Vol. 2",
}

// tutorial015: custom validation.
func tutorial015() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		ID *ItemID `query:"id"`
	}) (any, error) {
		if in.ID != nil {
			item, ok := data[*in.ID]
			if !ok {
				return map[string]any{"id": *in.ID, "name": nil}, nil
			}
			return map[string]any{"id": *in.ID, "name": item}, nil
		}
		keys := make([]ItemID, 0, len(data))
		for k := range data {
			keys = append(keys, k)
		}
		id := keys[rand.IntN(len(keys))]
		return map[string]any{"id": id, "name": data[id]}, nil
	}, fastapi.Name("read_items"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "004": tutorial004, "005": tutorial005, "006": tutorial006,
	"006c": tutorial006c, "010": tutorial010, "011": tutorial011, "012": tutorial012,
	"014": tutorial014, "015": tutorial015,
}

func main() {
	uvicorn.Main(tutorials["010"]())
}
