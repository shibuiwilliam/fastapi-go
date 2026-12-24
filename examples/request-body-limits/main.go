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
// (MaxFormFields, MaxFormFiles, MaxFormPartSize) are independent of it. SafeLimits() sets
// all of them at once to values that suit a public server (see safeLimits below).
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
//
//docs:start app-limit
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

//docs:end app-limit

// tutorial002 is
//
//	app = FastAPI(form_limits={"max_fields": 5})
//
//	@app.post("/notes")
//	@app.post("/documents", form_limits={"max_part_size": 2 * 1024 * 1024})
//
//docs:start form-limits
func tutorial002() *fastapi.App {
	app := fastapi.New(fastapi.MaxFormFields(5))
	type size struct {
		Size int `json:"size"`
	}
	handler := func(ctx context.Context, in struct {
		Text string `form:"text"`
	}) (any, error) {
		return size{len(in.Text)}, nil
	}
	fastapi.Post(app, "/notes", handler, fastapi.Name("create_note"))
	fastapi.Post(app, "/documents", handler, fastapi.Name("create_document"), fastapi.MaxFormPartSize(2*1024*1024))
	return app
}

//docs:end form-limits

// safeLimits is the same kind of upload app with the opt-in SafeLimits (a FastAPI Go
// extension; FastAPI has no such option and its defaults stay unlimited otherwise):
// 100 MiB for the whole body, at most 100 files and 1000 fields in a form, and 1 MiB for a
// text part of a form. Each limit that the app sets itself keeps its value, and a router or
// a route that takes more sets its own MaxBodySize, as POST /archive does. The bodies and the
// files that go over a limit are answered like the single limits would: 413 for the body, 400
// for the form limits ("Too many files. Maximum number of files is 100.").
//
//	app = FastAPI()   # nothing is limited
//	app = fastapi.New(fastapi.SafeLimits())
//
//docs:start safe-limits
func safeLimits() *fastapi.App {
	app := fastapi.New(fastapi.SafeLimits())
	type upload struct {
		Files []*fastapi.UploadFile `file:"files"`
	}
	handler := func(ctx context.Context, in upload) (any, error) {
		return map[string]any{"files": len(in.Files)}, nil
	}
	fastapi.Post(app, "/upload", handler, fastapi.Name("upload"))
	fastapi.Post(app, "/archive", handler, fastapi.Name("archive"), fastapi.MaxBodySize(1<<30))
	return app
}

//docs:end safe-limits

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial001())
}
