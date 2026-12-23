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
	"maps"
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
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial001

// tutorial002: q: Annotated[str | None, Query(max_length=50)] = None
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" max_length:"50"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial002

// tutorial003: Query(min_length=3, max_length=50)
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" min_length:"3" max_length:"50"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial003

// tutorial004: q: Annotated[str | None, Query(min_length=3, max_length=50,
// pattern="^fixedquery$")] = None
//
//docs:start tutorial004
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" min_length:"3" max_length:"50" pattern:"^fixedquery$"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial004

// tutorial005: q: Annotated[str, Query(min_length=3)] = "fixedquery"
//
//docs:start tutorial005
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q string `query:"q" min_length:"3" default:"fixedquery"`
	}) (any, error) {
		return itemsResult(&in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial005

// tutorial006: q: Annotated[str, Query(min_length=3)] (required)
//
//docs:start tutorial006
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q string `query:"q" min_length:"3"`
	}) (any, error) {
		return itemsResult(&in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial006

// tutorial006c: q: Annotated[str | None, Query(min_length=3)] (required, but
// may be None). A pointer is optional by default; `required:""` makes it
// required while keeping the nullable schema.
//
//docs:start tutorial006c
func tutorial006c() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" min_length:"3" required:""`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial006c

// tutorial007: Query(title="Query string", min_length=3)
//
//docs:start tutorial007
func tutorial007() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" title:"Query string" min_length:"3"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial007

// tutorial008: title, description and min_length.
//
//docs:start tutorial008
func tutorial008() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"q" title:"Query string" description:"Query string for the items to search in the database that have a good match" min_length:"3"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial008

// tutorial009: Query(alias="item-query")
//
//docs:start tutorial009
func tutorial009() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"item-query"`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial009

// tutorial010: alias, title, description, min/max length, pattern, deprecated.
//
//docs:start tutorial010
func tutorial010() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *string `query:"item-query" title:"Query string" description:"Query string for the items to search in the database that have a good match" min_length:"3" max_length:"50" pattern:"^fixedquery$" deprecated:""`
	}) (any, error) {
		return itemsResult(in.Q), nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial010

// tutorial011: q: Annotated[list[str] | None, Query()] = None. A slice field
// reads repeated query keys (?q=foo&q=bar). *[]string keeps the
// "list | None = None" schema; a plain []string would be a required list.
//
//docs:start tutorial011
func tutorial011() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q *[]string `query:"q"`
	}) (any, error) {
		return map[string]any{"q": in.Q}, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial011

// tutorial012: q: Annotated[list[str], Query()] = ["foo", "bar"]. Defaults of
// non-scalar fields are written as JSON.
//
//docs:start tutorial012
func tutorial012() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q []string `query:"q" default:"[\"foo\",\"bar\"]"`
	}) (any, error) {
		return map[string]any{"q": in.Q}, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial012

// tutorial013: q: Annotated[list, Query()] = []. A bare list is a list of
// anything, so []any.
//
//docs:start tutorial013
func tutorial013() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Q []any `query:"q" default:"[]"`
	}) (any, error) {
		return map[string]any{"q": in.Q}, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial013

// tutorial014: hidden_query: Annotated[str | None, Query(include_in_schema=False)] = None
//
//docs:start tutorial014
func tutorial014() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		HiddenQuery *string `query:"hidden_query" hidden:""`
	}) (any, error) {
		if in.HiddenQuery != nil && *in.HiddenQuery != "" { // Python: if hidden_query:
			return map[string]any{"hidden_query": *in.HiddenQuery}, nil
		}
		return map[string]any{"hidden_query": "Not found"}, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial014

// ItemID is a query value with a custom validator (tutorial015:
// Annotated[str | None, AfterValidator(check_valid_id)]). A Validate error is
// reported as {"type": "value_error", "msg": "Value error, <error>", ...}.
//
//docs:start item-id
type ItemID string

// Validate implements schema.Validator.
func (id ItemID) Validate() error {
	if !strings.HasPrefix(string(id), "isbn-") && !strings.HasPrefix(string(id), "imdb-") {
		// The message is user-facing and must match FastAPI, hence capitalized.
		return errors.New(`Invalid ID format, it must start with "isbn-" or "imdb-"`) //nolint:staticcheck // ST1005: user-facing validation message
	}
	return nil
}

//docs:end item-id

//docs:start data
var data = map[ItemID]string{
	"isbn-9781529046137": "The Hitchhiker's Guide to the Galaxy",
	"imdb-tt0371724":     "The Hitchhiker's Guide to the Galaxy",
	"isbn-9781439512982": "Isaac Asimov: The Complete Stories, Vol. 2",
}

//docs:end data

// tutorial015: custom validation.
//
//docs:start tutorial015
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

//docs:end tutorial015

// tutorials maps the tutorial number to its app. A "-non-an" entry is the
// same tutorial written without Annotated (docs_src/.../tutorialNNN_non_an.py),
// which is the same app in Go. compat/cases/query-params-str-validations/<key>
// holds the golden files (see main_test.go).
var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
	"005": tutorial005, "006": tutorial006, "006c": tutorial006c, "007": tutorial007,
	"008": tutorial008, "009": tutorial009, "010": tutorial010, "011": tutorial011,
	"012": tutorial012, "013": tutorial013, "014": tutorial014, "015": tutorial015,
})

// withNonAnnotated adds the "-non-an" twin of every tutorial except 001 and 015,
// which have no twin.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		if k != "001" && k != "015" {
			m[k+"-non-an"] = v
		}
	}
	return m
}

func main() {
	uvicorn.Main(tutorials["010"]())
}
