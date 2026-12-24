package schema

import (
	"testing"
	"time"
)

// An ordered object (a Python dict) that is the result as a whole goes through
// jsonable_encoder like a map[string]any: its values get the same rules, its
// members keep the insertion order.
func TestEncodeOrderedObjectJSONable(t *testing.T) {
	t.Parallel()
	zero := 0.0
	d := 90 * time.Second
	build := func() *Object {
		return NewObject(
			Member{Key: "z", Value: gT1},
			Member{Key: "a", Value: d},
			Member{Key: "f", Value: &zero},
			Member{Key: "nested", Value: NewObject(Member{Key: "t", Value: gT1}, Member{Key: "n", Value: nil})},
			Member{Key: "list", Value: []any{gT1, NewObject(Member{Key: "d", Value: d})}},
		)
	}
	const want = `{"z":"2020-01-02T03:04:05+00:00","a":90.0,"f":0.0,"nested":{"t":"2020-01-02T03:04:05+00:00","n":null},"list":["2020-01-02T03:04:05+00:00",{"d":90.0}]}`
	if got := mustDumpJSONable(t, build()); got != want {
		t.Errorf("*Object:\n got %s\nwant %s", got, want)
	}
	if got := mustDumpJSONable(t, *build()); got != want {
		t.Errorf("Object value:\n got %s\nwant %s", got, want)
	}
	if got := mustDumpJSONable(t, map[string]any{"o": build()}); got != `{"o":`+want+`}` {
		t.Errorf("object in a map: %s", got)
	}
	// ExcludeNone drops the null members of every dict jsonable_encoder reaches.
	if got := mustDumpJSONable(t, NewObject(Member{Key: "a", Value: nil}, Member{Key: "b", Value: int64(1)}), ExcludeNone(true)); got != `{"b":1}` {
		t.Errorf("exclude_none: %s", got)
	}
	// A nil *Object is null.
	var none *Object
	if got := mustDumpJSONable(t, none); got != `null` {
		t.Errorf("nil: %s", got)
	}
	// dump_json is pydantic everywhere: a time is "Z".
	if got := mustDump(t, NewObject(Member{Key: "t", Value: gT1})); got != `{"t":"2020-01-02T03:04:05Z"}` {
		t.Errorf("dump_json: %s", got)
	}
}
