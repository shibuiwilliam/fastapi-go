// Command query-param-models ports the FastAPI tutorial page "Query Parameter
// Models" (docs/en/docs/tutorial/query-param-models.md,
// docs_src/query_param_models/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (and its "-non-an" twin) to it. The golden files compare each
// app with the real FastAPI (compat/cases/query-param-models/NNN, see
// main_test.go). Tutorial 004 needs pydantic's date type, which Go has no
// counterpart for (time.Time is a datetime): its dates are strings with format
// "date", and the requests that depend on a date's value are known differences.
//
//	go run ./examples/query-param-models
package main

import (
	"context"
	"maps"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// FilterParams is
//
//	class FilterParams(BaseModel):
//	    limit: int = Field(100, gt=0, le=100)
//	    offset: int = Field(0, ge=0)
//	    order_by: Literal["created_at", "updated_at"] = "created_at"
//	    tags: list[str] = []
type FilterParams struct {
	Limit   int      `json:"limit" default:"100" gt:"0" le:"100"`
	Offset  int      `json:"offset" default:"0" ge:"0"`
	OrderBy string   `json:"order_by" enum:"created_at,updated_at" default:"created_at"`
	Tags    []string `json:"tags" default:"[]"`
}

// tutorial001: filter_query: Annotated[FilterParams, Query()].
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		FilterQuery FilterParams `query:""`
	}) (any, error) {
		return in.FilterQuery, nil
	}, fastapi.Name("read_items"))
	return app
}

// ForbidFilterParams is FilterParams with model_config = {"extra": "forbid"}.
type ForbidFilterParams struct {
	_       struct{} `extra:"forbid"`
	Limit   int      `json:"limit" default:"100" gt:"0" le:"100"`
	Offset  int      `json:"offset" default:"0" ge:"0"`
	OrderBy string   `json:"order_by" enum:"created_at,updated_at" default:"created_at"`
	Tags    []string `json:"tags" default:"[]"`
}

// tutorial002: extra="forbid".
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		FilterQuery ForbidFilterParams `query:""`
	}) (any, error) {
		return in.FilterQuery, nil
	}, fastapi.Name("read_items"))
	return app
}

// Pagination is
//
//	class Pagination(BaseModel):
//	    limit: int = Field(10, ge=1)
//	    offset: int = Field(0, ge=0)
type Pagination struct {
	Limit  int `json:"limit" default:"10" ge:"1"`
	Offset int `json:"offset" default:"0" ge:"0"`
}

// Filters is
//
//	class Filters(BaseModel):
//	    tags: list[str] = []
type Filters struct {
	Tags []string `json:"tags" default:"[]"`
}

// tutorial003: two query models and a plain query parameter in one endpoint.
func tutorial003() *fastapi.App {
	type result struct {
		Pagination Pagination `json:"pagination"`
		Filters    Filters    `json:"filters"`
		Search     *string    `json:"search"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Pagination Pagination `query:""`
		Filters    Filters    `query:""`
		Search     *string    `query:"search"`
	}) (any, error) {
		return result{in.Pagination, in.Filters, in.Search}, nil
	}, fastapi.Name("read_items"))
	return app
}

// DateRange is
//
//	class DateRange(BaseModel):
//	    start: date
//	    end: date
//
// There is no date type in Go (time.Time is a datetime), so the dates are strings
// with format "date": the OpenAPI schema is the same, but a value is neither
// validated nor normalized (the scenarios skip the requests that depend on it).
type DateRange struct {
	Start string `json:"start" format:"date"`
	End   string `json:"end" format:"date"`
}

// tutorial004: date_range: Annotated[DateRange | None, Query()] = None next to a
// plain limit. The model is only built when the request has one of its keys.
func tutorial004() *fastapi.App {
	type result struct {
		Limit     int        `json:"limit"`
		DateRange *DateRange `json:"date_range"`
	}
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Limit     int        `query:"limit" default:"10"`
		DateRange *DateRange `query:""`
	}) (any, error) {
		return result{in.Limit, in.DateRange}, nil
	}, fastapi.Name("read_items"))
	return app
}

var tutorials = withNonAnnotated(map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
})

// withNonAnnotated adds the "-non-an" twin of every tutorial.
func withNonAnnotated(m map[string]func() *fastapi.App) map[string]func() *fastapi.App {
	for k, v := range maps.Clone(m) {
		m[k+"-non-an"] = v
	}
	return m
}

var blocked map[string]string // none: every variant is ported

func main() {
	uvicorn.Main(tutorials["001"]())
}
