// Command request-files ports the FastAPI tutorial page "Request Files"
// (docs/en/docs/tutorial/request-files.md, docs_src/request_files/tutorial001.py
// to tutorial003.py).
//
// A file parameter is a struct field with the file tag. []byte reads the whole
// file into memory; *UploadFile is a spooled file (up to 1 MiB in memory, then a
// temporary file) with the filename, content type and headers, which the
// framework closes when the request is done. A file field is required unless the
// tag says ",optional".
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// tutorial001: a file as bytes and as UploadFile.
//
//	async def create_file(file: Annotated[bytes, File()])
//	async def create_upload_file(file: UploadFile)
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		File []byte `file:"file"`
	}) (any, error) {
		return map[string]any{"file_size": len(in.File)}, nil
	}, fastapi.Name("create_file"))
	fastapi.Post(app, "/uploadfile/", func(ctx context.Context, in struct {
		File *fastapi.UploadFile `file:"file"`
	}) (any, error) {
		return map[string]any{"filename": in.File.Filename}, nil
	}, fastapi.Name("create_upload_file"))
	return app
}

// tutorial001_02: optional files.
//
//	async def create_file(file: Annotated[bytes | None, File()] = None)
//	async def create_upload_file(file: UploadFile | None = None)
func tutorial00102() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		File []byte `file:"file,optional"`
	}) (any, error) {
		if len(in.File) == 0 {
			return map[string]any{"message": "No file sent"}, nil
		}
		return map[string]any{"file_size": len(in.File)}, nil
	}, fastapi.Name("create_file"))
	fastapi.Post(app, "/uploadfile/", func(ctx context.Context, in struct {
		File *fastapi.UploadFile `file:"file,optional"`
	}) (any, error) {
		if in.File == nil {
			return map[string]any{"message": "No upload file sent"}, nil
		}
		return map[string]any{"filename": in.File.Filename}, nil
	}, fastapi.Name("create_upload_file"))
	return app
}

// tutorial001_03: additional metadata (the description tag).
//
//	file: Annotated[bytes, File(description="A file read as bytes")]
func tutorial00103() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		File []byte `file:"file" description:"A file read as bytes"`
	}) (any, error) {
		return map[string]any{"file_size": len(in.File)}, nil
	}, fastapi.Name("create_file"))
	fastapi.Post(app, "/uploadfile/", func(ctx context.Context, in struct {
		File *fastapi.UploadFile `file:"file" description:"A file read as UploadFile"`
	}) (any, error) {
		return map[string]any{"filename": in.File.Filename}, nil
	}, fastapi.Name("create_upload_file"))
	return app
}

// tutorial002: multiple file uploads (the file field repeated in the form).
//
//	files: Annotated[list[bytes], File()]
//	files: list[UploadFile]
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		Files [][]byte `file:"files"`
	}) (any, error) {
		sizes := make([]int, len(in.Files))
		for i, f := range in.Files {
			sizes[i] = len(f)
		}
		return map[string]any{"file_sizes": sizes}, nil
	}, fastapi.Name("create_files"))
	fastapi.Post(app, "/uploadfiles/", func(ctx context.Context, in struct {
		Files []*fastapi.UploadFile `file:"files"`
	}) (any, error) {
		names := make([]string, len(in.Files))
		for i, f := range in.Files {
			names[i] = f.Filename
		}
		return map[string]any{"filenames": names}, nil
	}, fastapi.Name("create_upload_files"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001_02": tutorial00102, "001_03": tutorial00103, "002": tutorial002,
}

func main() {
	uvicorn.Main(tutorials["001"]())
}
