package main

import (
	"context"
	"iter"
	"strconv"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Row is one line of the JSON Lines stream (Python: class Row(BaseModel)).
type Row struct {
	ID    int      `json:"id"`
	Name  string   `json:"name"`
	Price float64  `json:"price"`
	Tags  []string `json:"tags"`
}

// registerJSONL is scenario 5: GET /jsonl streams 1000 validated rows as
// application/jsonl (Python: async generator annotated AsyncIterable[Row]).
func registerJSONL(app *fastapi.App) {
	fastapi.Get(app, "/jsonl", func(ctx context.Context, in struct{}) (iter.Seq[Row], error) {
		return func(yield func(Row) bool) {
			for i := range 1000 {
				row := Row{ID: i, Name: "row " + strconv.Itoa(i), Price: float64(i) + 0.25, Tags: []string{"a", "b"}}
				if !yield(row) {
					return
				}
			}
		}, nil
	}, fastapi.Name("jsonl"))
}
