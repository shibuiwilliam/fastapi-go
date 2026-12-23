// Command request-forms-and-files ports the FastAPI tutorial page "Request Forms
// and Files" (docs/en/docs/tutorial/request-forms-and-files.md,
// docs_src/request_forms_and_files/tutorial001.py).
//
// File and form fields share one multipart/form-data body. The form limits
// (MaxFormFields, MaxFormFiles, MaxFormPartSize; FastAPI: form_limits) can be set
// on the App, a router, an include or a route, and each key is inherited
// independently; a body over a limit is answered with 400.
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// newApp is
//
//	@app.post("/files/")
//	async def create_file(
//	    file: Annotated[bytes, File()],
//	    fileb: Annotated[UploadFile, File()],
//	    token: Annotated[str, Form()],
//	):
//	    return {"file_size": len(file), "token": token, "fileb_content_type": fileb.content_type}
//
// The dict is a struct, so that its keys keep their order.
//
//docs:start result
type result struct {
	FileSize         int     `json:"file_size"`
	Token            string  `json:"token"`
	FilebContentType *string `json:"fileb_content_type"`
}

//docs:end result

//docs:start new-app

func newApp(opts ...fastapi.AppOption) *fastapi.App {
	app := fastapi.New(opts...)
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		File  []byte              `file:"file"`
		Fileb *fastapi.UploadFile `file:"fileb"`
		Token string              `form:"token"`
	}) (any, error) {
		r := result{FileSize: len(in.File), Token: in.Token}
		if ct := in.Fileb.ContentType(); ct != "" { // UploadFile.content_type is None without a header
			r.FilebContentType = &ct
		}
		return r, nil
	}, fastapi.Name("create_file"))
	return app
}

//docs:end new-app

// tutorials maps the tutorial number to its app; "001-non-an" is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{
	"001": func() *fastapi.App { return newApp() }, "001-non-an": func() *fastapi.App { return newApp() },
}

//docs:start main
func main() {
	// At most 5 files and 10 text fields in a request, each text field at most 4 KiB.
	uvicorn.Main(newApp(fastapi.MaxFormFiles(5), fastapi.MaxFormFields(10), fastapi.MaxFormPartSize(4096)))
}

//docs:end main
