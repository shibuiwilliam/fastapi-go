package core

import (
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

type encItem struct {
	Name  string             `json:"name"`
	Price float64            `json:"price"`
	Tax   *float64           `json:"tax"`
	Note  schema.Opt[string] `json:"note"`
	At    time.Time          `json:"at"`
	Wait  time.Duration      `json:"wait"`
}

func TestJSONableEncoder(t *testing.T) {
	t.Parallel()
	at := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	item := encItem{Name: "n", Price: 1.5, At: at, Wait: 90 * time.Second}

	got, err := JSONableEncoder(item)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"name": "n", "price": 1.5, "tax": nil, "note": nil,
		"at": "2020-01-02T03:04:05Z", "wait": "PT1M30S", // inside a model: pydantic's formats
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("model:\n got %#v\nwant %#v", got, want)
	}

	// The options of the schema package apply.
	got, err = JSONableEncoder(item, schema.ExcludeNone(true), schema.ExcludeUnset(true), schema.Exclude("at", "wait"))
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]any{"name": "n", "price": 1.5}; !reflect.DeepEqual(got, want) {
		t.Errorf("options:\n got %#v\nwant %#v", got, want)
	}

	// Outside a model the encoders of fastapi.encoders.ENCODERS_BY_TYPE apply.
	got, err = JSONableEncoder([]any{at, 90 * time.Second, []byte("hi"), nil, int64(3), "s"})
	if err != nil {
		t.Fatal(err)
	}
	want2 := []any{"2020-01-02T03:04:05+00:00", 90.0, "hi", nil, int64(3), "s"}
	if !reflect.DeepEqual(got, want2) {
		t.Errorf("bare values:\n got %#v\nwant %#v", got, want2)
	}

	// The result is JSON-compatible: encoding/json writes the same document that
	// the serializer would.
	b, err := json.Marshal(got)
	if err != nil || string(b) != `["2020-01-02T03:04:05+00:00",90,"hi",null,3,"s"]` {
		t.Errorf("json.Marshal(result) = %s, %v", b, err)
	}
}

func TestJSONableEncoderErrors(t *testing.T) {
	t.Parallel()
	if _, err := JSONableEncoder(math.NaN()); err == nil {
		t.Error("NaN cannot be rendered by a JSONResponse and must be an error")
	}
	if _, err := JSONableEncoder(map[string]any{"f": func() {}}); err == nil {
		t.Error("a function must be an error")
	}
	if v, err := JSONableEncoder(nil); err != nil || v != nil {
		t.Errorf("nil: %v, %v", v, err)
	}
}
