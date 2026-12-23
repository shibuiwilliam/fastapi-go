package openapi_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"os"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// The openapi.json that FastAPI 0.168.4 produces for an application with union
// parameters, bodies and response models (schema/testdata/gen_union_golden.py,
// openapi_golden), compared with the document of the same application written
// with fastapi.Union2.

type (
	ugA struct {
		X int `json:"x"`
	}
	ugB struct {
		X string `json:"x"`
	}
	ugItem struct {
		Name  string  `json:"name"`
		Price float64 `json:"price"`
	}
	ugCat struct {
		PetType string `json:"pet_type" enum:"cat"`
		Meows   int    `json:"meows"`
	}
	ugDog struct {
		PetType string  `json:"pet_type" enum:"dog"`
		Barks   float64 `json:"barks"`
	}
)

func unionApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/u", func(ctx context.Context, in struct {
		Item fastapi.Union2[ugA, ugB] `body:""`
	}) (any, error) {
		return map[string]any{}, nil
	}, fastapi.Name("u"))
	fastapi.Post(app, "/d", func(ctx context.Context, in struct {
		Pet fastapi.Union2[ugCat, ugDog] `body:"" discriminator:"pet_type"`
	}) (any, error) {
		return map[string]any{}, nil
	}, fastapi.Name("d"))
	fastapi.Get(app, "/q", func(ctx context.Context, in struct {
		V fastapi.Union2[int, string] `query:"v"`
	}) (any, error) {
		return map[string]any{}, nil
	}, fastapi.Name("q"))
	fastapi.Get(app, "/ql", func(ctx context.Context, in struct {
		V fastapi.Union2[[]int, int] `query:"v"`
	}) (any, error) {
		return map[string]any{}, nil
	}, fastapi.Name("ql"))
	fastapi.Get(app, "/qopt", func(ctx context.Context, in struct {
		V *fastapi.Union2[int, string] `query:"v"`
	}) (any, error) {
		return map[string]any{}, nil
	}, fastapi.Name("qopt"))
	fastapi.Get(app, "/r", func(ctx context.Context, in struct{}) (fastapi.Union2[ugCat, ugDog], error) {
		return fastapi.Union2[ugCat, ugDog]{}, nil
	}, fastapi.Name("r"))
	{
		// the same models with the type-level discriminator mark: Python's
		// Annotated[Union[ugCat, ugDog], Field(discriminator="pet_type")]
		type ugCat struct {
			PetType string `json:"pet_type" enum:"cat" discriminator:""`
			Meows   int    `json:"meows"`
		}
		type ugDog struct {
			PetType string  `json:"pet_type" enum:"dog" discriminator:""`
			Barks   float64 `json:"barks"`
		}
		fastapi.Get(app, "/rd", func(ctx context.Context, in struct{}) (fastapi.Union2[ugCat, ugDog], error) {
			return fastapi.Union2[ugCat, ugDog]{}, nil
		}, fastapi.Name("rd"))
	}
	fastapi.Get(app, "/rl", func(ctx context.Context, in struct{}) ([]fastapi.Union2[ugA, ugB], error) {
		return []fastapi.Union2[ugA, ugB]{}, nil
	}, fastapi.Name("rl"))
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID string `path:"item_id"`
	}) (fastapi.Union2[ugItem, ugA], error) {
		return fastapi.Union2[ugItem, ugA]{}, nil
	}, fastapi.Name("items"))
	fastapi.Post(app, "/lst", func(ctx context.Context, in struct {
		Item fastapi.Union2[ugItem, []ugItem] `body:""`
	}) (any, error) {
		return map[string]any{}, nil
	}, fastapi.Name("lst"))
	return app
}

func TestUnionOpenAPIMatchesFastAPI(t *testing.T) {
	f, err := os.Open("../schema/testdata/union_golden_jsonschema.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	var g struct {
		OpenAPI map[string]string `json:"openapi"`
	}
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	want := g.OpenAPI["app"]
	got, err := unionApp().OpenAPIJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(bytes.TrimSpace(got)) != want {
		// show the first difference on a readable scale
		i := 0
		for i < len(got) && i < len(want) && got[i] == want[i] {
			i++
		}
		lo := max(i-150, 0)
		t.Errorf("openapi.json differs from FastAPI at byte %d\n got: ...%s\nwant: ...%s", i, got[lo:min(i+250, len(got))], want[lo:min(i+250, len(want))])
	}
}
