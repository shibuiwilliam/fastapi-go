package paths

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

type Out struct{}

type ItemIn struct {
	ItemID int `path:"item_id"`
}

type NamedIn struct {
	ItemID int `path:""` // the name is derived: item_id
}

type TypoIn struct {
	ItemId int `path:"itemid"`
}

type MixedIn struct {
	UserID int    `path:"user_id"`
	ItemID int    `path:"item_id"`
	Q      string `query:"q"`
}

type QueryShadow struct {
	ItemID int `query:"item_id"`
}

type DerivedShadow struct {
	ItemID int `query:""`
}

type HeaderOK struct {
	ItemID int `header:"item_id"`
}

type Embedded struct {
	ItemIn
	Q string `query:"q"`
}

type FilePath struct {
	FilePath string `path:"file_path"`
}

type NoSource struct {
	ItemID int // no source tag: not a parameter
}

type Wrong struct {
	Name string `path:"name"`
}

func item(ctx context.Context, in ItemIn) (Out, error)              { return Out{}, nil }
func named(ctx context.Context, in NamedIn) (Out, error)            { return Out{}, nil }
func typo(ctx context.Context, in TypoIn) (Out, error)              { return Out{}, nil }
func mixed(ctx context.Context, in MixedIn) (Out, error)            { return Out{}, nil }
func shadow(ctx context.Context, in QueryShadow) (Out, error)       { return Out{}, nil }
func derived(ctx context.Context, in DerivedShadow) (Out, error)    { return Out{}, nil }
func headerOK(ctx context.Context, in HeaderOK) (Out, error)        { return Out{}, nil }
func embedded(ctx context.Context, in Embedded) (Out, error)        { return Out{}, nil }
func filePath(ctx context.Context, in FilePath) (Out, error)        { return Out{}, nil }
func noSource(ctx context.Context, in NoSource) (Out, error)        { return Out{}, nil }
func wrong(ctx context.Context, in Wrong) (Out, error)              { return Out{}, nil }
func none(ctx context.Context, in struct{}) (Out, error)            { return Out{}, nil }
func ws(ctx context.Context, w *fastapi.WebSocket, in ItemIn) error { return nil }

const prefix = "/users"

func register(app *fastapi.App, router *fastapi.APIRouter, reg fastapi.Registrar) {
	fastapi.Get(app, "/items/{item_id}", item)
	fastapi.Get(app, "/items/{item_id:int}", item)
	fastapi.Get(app, "/items", item)      // want `path parameter "item_id" \(ItemIn.ItemID\) has no \{item_id\} placeholder in "/items"`
	fastapi.Get(app, "/items/{id}", item) // want `path parameter "item_id" \(ItemIn.ItemID\) has no \{item_id\} placeholder in "/items/\{id\}" \(placeholders: id\)`
	fastapi.Get(app, "/items/{item_id}", named)
	fastapi.Get(app, "/items/{item_id}", typo) // want `path parameter "itemid" \(TypoIn.ItemId\) has no \{itemid\} placeholder in "/items/\{item_id\}" \(placeholders: item_id\)`
	fastapi.Post(app, prefix+"/{user_id}/items/{item_id}", mixed)
	fastapi.Post(app, prefix+"/{user_id}", mixed) // want `path parameter "item_id" \(MixedIn.ItemID\) has no \{item_id\} placeholder`
	fastapi.Get(app, "/files/{file_path:path}", filePath)
	fastapi.Get(app, "/files/{path}", filePath) // want `path parameter "file_path" \(FilePath.FilePath\) has no \{file_path\} placeholder`
	fastapi.Get(app, "/x", none)
	fastapi.Get(app, "/x/{item_id}", none) // a placeholder without a parameter is fine
	fastapi.Get(app, "/x/{item_id}", noSource)
	fastapi.Get(app, "/items/{item_id}", embedded)
	fastapi.Get(app, "/items", embedded) // want `path parameter "item_id" \(Embedded.ItemID\) has no \{item_id\} placeholder`

	// A query parameter named like a placeholder: FastAPI asserts "Cannot use Query for path param".
	fastapi.Get(app, "/items/{item_id}", shadow)   // want `query parameter "item_id" \(QueryShadow.ItemID\) is also the \{item_id\} placeholder of "/items/\{item_id\}": declare it with a path tag`
	fastapi.Get(app, "/items/{item_id}", derived)  // want `query parameter "item_id" \(DerivedShadow.ItemID\) is also the \{item_id\} placeholder`
	fastapi.Get(app, "/items/{item_id}", headerOK) // a header lives in its own namespace
	fastapi.Get(app, "/items", shadow)

	// A router adds a prefix that the analyzer cannot see: only the checks that
	// stay true for every prefix are made.
	fastapi.Get(router, "/items", item)
	fastapi.Get(reg, "/items", item)
	fastapi.Get(router, "/items/{item_id}", shadow) // want `query parameter "item_id" \(QueryShadow.ItemID\) is also the \{item_id\} placeholder`

	// APIRoute and WebSocketRoute.
	fastapi.APIRoute(app, "/a/{item_id}", []string{"GET"}, item)
	fastapi.APIRoute(app, "/a", []string{"GET"}, item) // want `path parameter "item_id" \(ItemIn.ItemID\) has no \{item_id\} placeholder`
	fastapi.WebSocketRoute(app, "/ws", ws)             // want `path parameter "item_id" \(ItemIn.ItemID\) has no \{item_id\} placeholder`
	fastapi.WebSocketRoute(app, "/ws/{item_id}", ws)

	// Paths that are not constants cannot be checked.
	p := "/dyn"
	fastapi.Get(app, p, item)
	fastapi.Get(app, p+"/{x}", wrong)

	// A function value that is not a plain function still gives In.
	fastapi.Get(app, "/w", func(ctx context.Context, in Wrong) (Out, error) { return Out{}, nil }) // want `path parameter "name" \(Wrong.Name\) has no \{name\} placeholder in "/w"`
	fastapi.Get[ItemIn, Out](app, "/w", item)                                                      // want `path parameter "item_id" \(ItemIn.ItemID\) has no \{item_id\} placeholder in "/w"`
	fastapi.Get(app, "/w/{item_id}", wrongPtr)
}

func wrongPtr(ctx context.Context, in ItemIn) (*Out, error) { return nil, nil }
