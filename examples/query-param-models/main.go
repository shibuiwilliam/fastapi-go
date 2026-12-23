// Command query-param-models ports the FastAPI tutorial page "Query Parameter
// Models" (docs/en/docs/tutorial/query-param-models.md,
// docs_src/query_param_models/tutorial00x.py).
//
// Every Python tutorial file is one app constructor here; tutorials maps the
// tutorial number (and its "-non-an" twin) to it. The golden files compare each
// app with the real FastAPI (compat/cases/query-param-models/NNN, see
// main_test.go). Tutorial 004's date is fastapi.Date.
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
//
//docs:start filter-params
type FilterParams struct {
	Limit   int      `json:"limit" default:"100" gt:"0" le:"100"`
	Offset  int      `json:"offset" default:"0" ge:"0"`
	OrderBy string   `json:"order_by" enum:"created_at,updated_at" default:"created_at"`
	Tags    []string `json:"tags" default:"[]"`
}

//docs:end filter-params

// tutorial001: filter_query: Annotated[FilterParams, Query()].
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		FilterQuery FilterParams `query:""`
	}) (any, error) {
		return in.FilterQuery, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial001

// ForbidFilterParams is FilterParams with model_config = {"extra": "forbid"}.
//
//docs:start forbid-filter-params
type ForbidFilterParams struct {
	_       struct{} `extra:"forbid"`
	Limit   int      `json:"limit" default:"100" gt:"0" le:"100"`
	Offset  int      `json:"offset" default:"0" ge:"0"`
	OrderBy string   `json:"order_by" enum:"created_at,updated_at" default:"created_at"`
	Tags    []string `json:"tags" default:"[]"`
}

//docs:end forbid-filter-params

// tutorial002: extra="forbid".
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		FilterQuery ForbidFilterParams `query:""`
	}) (any, error) {
		return in.FilterQuery, nil
	}, fastapi.Name("read_items"))
	return app
}

//docs:end tutorial002

// Pagination is
//
//	class Pagination(BaseModel):
//	    limit: int = Field(10, ge=1)
//	    offset: int = Field(0, ge=0)
//
//docs:start pagination
type Pagination struct {
	Limit  int `json:"limit" default:"10" ge:"1"`
	Offset int `json:"offset" default:"0" ge:"0"`
}

//docs:end pagination

// Filters is
//
//	class Filters(BaseModel):
//	    tags: list[str] = []
//
//docs:start filters
type Filters struct {
	Tags []string `json:"tags" default:"[]"`
}

//docs:end filters

// tutorial003: two query models and a plain query parameter in one endpoint.
//
//docs:start tutorial003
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

//docs:end tutorial003

// DateRange is
//
//	class DateRange(BaseModel):
//	    start: date
//	    end: date
//
// A date is fastapi.Date (time.Time is a datetime).
//
//docs:start date-range
type DateRange struct {
	Start fastapi.Date `json:"start"`
	End   fastapi.Date `json:"end"`
}

//docs:end date-range

// tutorial004: date_range: Annotated[DateRange | None, Query()] = None next to a
// plain limit. The model is only built when the request has one of its keys.
//
//docs:start tutorial004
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

//docs:end tutorial004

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
