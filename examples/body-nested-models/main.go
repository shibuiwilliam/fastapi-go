// Command body-nested-models ports the FastAPI tutorial page "Body - Nested
// Models" (docs/en/docs/tutorial/body-nested-models.md,
// docs_src/body_nested_models/tutorial00x.py).
//
// Tutorials 001, 002 and 009 are ported and compared with the real FastAPI
// (compat/cases/body-nested-models/NNN, see main_test.go). The others need Go
// types that FastAPI Go does not have yet and are listed in blocked:
//
//   - set[str] (003 - 007): there is no set type; a []string would not
//     deduplicate and would not carry "uniqueItems" in the OpenAPI schema.
//   - HttpUrl (005 - 008): url.URL maps to pydantic's AnyUrl, which has no
//     http(s)-only scheme check and no 2083 character limit.
//
// tutorial004 (Image.url is a plain str) only needs sets.
//
//	go run ./examples/body-nested-models
package main

import (
	"context"
	"net/url"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001: tags: list = [] (a list of anything).
func tutorial001() *fastapi.App {
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []any    `json:"tags" default:"[]"`
	}
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial002: tags: list[str] = [].
func tutorial002() *fastapi.App {
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []string `json:"tags" default:"[]"`
	}
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// The models of tutorials 003 - 008 have tags: set[str] (a []string here, which
// neither deduplicates nor reports set_type) and, from 005, url: HttpUrl (a
// url.URL with max_length 2083 here, which accepts every scheme and normalizes
// differently). The scenarios mark the known differences; see blocked.

// tutorial003: tags: set[str] = set().
func tutorial003() *fastapi.App {
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []string `json:"tags" default:"[]"`
	}
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial004: a nested Image model (url: str).
func tutorial004() *fastapi.App {
	type Image struct {
		URL  string `json:"url"`
		Name string `json:"name"`
	}
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []string `json:"tags" default:"[]"`
		Image       *Image   `json:"image"`
	}
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial005: Image.url: HttpUrl.
func tutorial005() *fastapi.App {
	type Image struct {
		URL  url.URL `json:"url" max_length:"2083"`
		Name string  `json:"name"`
	}
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []string `json:"tags" default:"[]"`
		Image       *Image   `json:"image"`
	}
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial006: images: list[Image] | None.
func tutorial006() *fastapi.App {
	type Image struct {
		URL  url.URL `json:"url" max_length:"2083"`
		Name string  `json:"name"`
	}
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []string `json:"tags" default:"[]"`
		Images      *[]Image `json:"images"`
	}
	type result struct {
		ItemID int  `json:"item_id"`
		Item   Item `json:"item"`
	}
	app := fastapi.New()
	fastapi.Put(app, "/items/{item_id}", func(ctx context.Context, in struct {
		ItemID int  `path:"item_id"`
		Item   Item `body:""`
	}) (any, error) {
		return result{in.ItemID, in.Item}, nil
	}, fastapi.Name("update_item"))
	return app
}

// tutorial007: deeply nested models, Offer -> Item -> Image.
func tutorial007() *fastapi.App {
	type Image struct {
		URL  url.URL `json:"url" max_length:"2083"`
		Name string  `json:"name"`
	}
	type Item struct {
		Name        string   `json:"name"`
		Description *string  `json:"description"`
		Price       float64  `json:"price"`
		Tax         *float64 `json:"tax"`
		Tags        []string `json:"tags" default:"[]"`
		Images      *[]Image `json:"images"`
	}
	type Offer struct {
		Name        string  `json:"name"`
		Description *string `json:"description"`
		Price       float64 `json:"price"`
		Items       []Item  `json:"items"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/offers/", func(ctx context.Context, in struct {
		Offer Offer `body:""`
	}) (any, error) {
		return in.Offer, nil
	}, fastapi.Name("create_offer"))
	return app
}

// tutorial008: the body is a list of models.
func tutorial008() *fastapi.App {
	type Image struct {
		URL  url.URL `json:"url" max_length:"2083"`
		Name string  `json:"name"`
	}
	app := fastapi.New()
	fastapi.Post(app, "/images/multiple/", func(ctx context.Context, in struct {
		Images []Image `body:""`
	}) (any, error) {
		return in.Images, nil
	}, fastapi.Name("create_multiple_images"))
	return app
}

// tutorial009: weights: dict[int, float] as the whole body. The JSON keys are
// strings; they are validated as ints and written back as the int's text.
func tutorial009() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/index-weights/", func(ctx context.Context, in struct {
		Weights map[int]float64 `body:""`
	}) (any, error) {
		return in.Weights, nil
	}, fastapi.Name("create_index_weights"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004,
	"005": tutorial005, "006": tutorial006, "007": tutorial007, "008": tutorial008, "009": tutorial009,
}

var blocked = map[string]string{}

func main() {
	uvicorn.Main(tutorial002())
}
