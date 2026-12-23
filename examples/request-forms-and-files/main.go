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
func newApp(opts ...fastapi.AppOption) *fastapi.App {
	app := fastapi.New(opts...)
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		File  []byte              `file:"file"`
		Fileb *fastapi.UploadFile `file:"fileb"`
		Token string              `form:"token"`
	}) (any, error) {
		return map[string]any{
			"file_size":          len(in.File),
			"token":              in.Token,
			"fileb_content_type": in.Fileb.ContentType(),
		}, nil
	}, fastapi.Name("create_file"))
	return app
}

func main() {
	// At most 5 files and 10 text fields in a request, each text field at most 4 KiB.
	uvicorn.Main(newApp(fastapi.MaxFormFiles(5), fastapi.MaxFormFields(10), fastapi.MaxFormPartSize(4096)))
}
