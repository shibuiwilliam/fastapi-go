// Command extra-data-types ports the FastAPI tutorial page "Extra Data Types"
// (docs/en/docs/tutorial/extra-data-types.md, docs_src/extra_data_types/tutorial001.py).
// The golden files compare the app with the real FastAPI
// (compat/cases/extra-data-types/001 and 001-non-an, see main_test.go).
//
// Python type -> Go type: UUID -> schema.UUID, datetime -> time.Time (a datetime
// without an offset is "naive": schema.IsNaive), timedelta -> time.Duration. The
// handler returns the timedelta values as float seconds, which is what FastAPI's
// jsonable_encoder makes of them (timedelta.total_seconds()).
//
// time (a time of day) has no Go counterpart. repeat_at stays text (a string with
// format "time"): the OpenAPI schema is the same, but the value is neither
// validated nor normalized, so the scenario marks the requests that depend on it
// as known differences.
//
//	go run ./examples/extra-data-types
package main

import (
	"context"
	"errors"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001 is
//
//	@app.put("/items/{item_id}")
//	async def read_items(
//	    item_id: UUID,
//	    start_datetime: Annotated[datetime, Body()],
//	    end_datetime: Annotated[datetime, Body()],
//	    process_after: Annotated[timedelta, Body()],
//	    repeat_at: Annotated[time | None, Body()] = None,
//	):
//	    start_process = start_datetime + process_after
//	    duration = end_datetime - start_process
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID        schema.UUID   `path:"item_id"`
		StartDatetime time.Time     `body:""`
		EndDatetime   time.Time     `body:""`
		ProcessAfter  time.Duration `body:""`
		RepeatAt      *string       `body:"" format:"time"`
	}) (any, error) {
		// Python cannot subtract a naive datetime from an aware one (TypeError, a 500).
		if schema.IsNaive(in.StartDatetime) != schema.IsNaive(in.EndDatetime) {
			return nil, errors.New("TypeError: can't subtract offset-naive and offset-aware datetimes")
		}
		startProcess := in.StartDatetime.Add(in.ProcessAfter)
		// The result is a dict, which jsonable_encoder writes with isoformat() for the
		// datetimes ("+00:00", not "Z") and total_seconds() for the timedeltas. An
		// ordered object keeps the key order but does not convert its values, so
		// they go through schema.JSONable first.
		var repeatAt any
		if in.RepeatAt != nil {
			repeatAt = *in.RepeatAt
		}
		jsonable := func(v any) any {
			j, err := schema.JSONable(v)
			if err != nil {
				panic(err) // a time.Time or a UUID always encodes
			}
			return j
		}
		return schema.NewObject(
			schema.Member{Key: "item_id", Value: jsonable(in.ItemID)},
			schema.Member{Key: "start_datetime", Value: jsonable(in.StartDatetime)},
			schema.Member{Key: "end_datetime", Value: jsonable(in.EndDatetime)},
			schema.Member{Key: "process_after", Value: in.ProcessAfter.Seconds()},
			schema.Member{Key: "repeat_at", Value: repeatAt},
			schema.Member{Key: "start_process", Value: jsonable(startProcess)},
			schema.Member{Key: "duration", Value: in.EndDatetime.Sub(startProcess).Seconds()},
		), nil
	}, fastapi.Name("read_items"))
	return app
}

// tutorials maps the tutorial number to its app; "001-non-an" is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "001-non-an": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
