// Command request-body-limits ports the FastAPI page "Request Body Limits"
// (docs/en/docs/advanced/request-body-limits.md, docs_src/request_body_limits/tutorial001.py).
//
// MaxBodySize(n) is an option of the app, of a router, of an include and of a route; the
// innermost one that is set wins, and a mounted app inherits the limit of its parent.
// The limit applies to the whole body in bytes (all the files and fields of a multipart
// form together), counted as it is read, whatever Content-Length says. A body over it
// is answered with 413 Content Too Large: {"detail":"Content Too Large"} when the
// handler or the binder reads it and fails, and the plain text "Content Too Large" when
// the declared Content-Length is over the limit (the response of the handler, whatever it
// is, is replaced when it starts). Without any MaxBodySize the size is not limited by the
// framework (limit it with http.Server settings or a reverse proxy); the form limits
// (MaxFormFields, MaxFormFiles, MaxFormPartSize) are independent of it.
//
//	go run ./examples/request-body-limits --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001 is
//
//	app = FastAPI(max_body_size=1 * 1024 * 1024)
//	uploads = APIRouter(prefix="/uploads", max_body_size=100 * 1024 * 1024)
//
//	@app.post("/items")                      # the 1 MiB of the app
//	@uploads.post("/")                       # the 100 MiB of the router
//	@uploads.post("/small", max_body_size=10 * 1024 * 1024)
func tutorial001() *fastapi.App {
	app := fastapi.New(fastapi.MaxBodySize(1 * 1024 * 1024))
	uploads := fastapi.NewRouter(fastapi.Prefix("/uploads"), fastapi.MaxBodySize(100*1024*1024))

	fastapi.Post(app, "/items", func(ctx context.Context, in struct {
		Item map[string]any `body:""`
	}) (any, error) {
		return in.Item, nil
	}, fastapi.Name("create_item"))

	type upload struct {
		File *fastapi.UploadFile `file:"file"`
	}
	handler := func(ctx context.Context, in upload) (any, error) {
		return map[string]any{"filename": in.File.Filename, "size": in.File.Size}, nil
	}
	fastapi.Post(uploads, "/", handler, fastapi.Name("upload"))
	fastapi.Post(uploads, "/small", handler, fastapi.Name("small_upload"), fastapi.MaxBodySize(10*1024*1024))

	app.IncludeRouter(uploads)
	return app
}

func main() {
	uvicorn.Main(tutorial001())
}
