// Command request-files ports the FastAPI tutorial page "Request Files"
// (docs/en/docs/tutorial/request-files.md, docs_src/request_files/tutorial001.py
// to tutorial003.py).
//
// A file parameter is a struct field with the file tag. []byte reads the whole
// file into memory; *UploadFile is a spooled file (up to 1 MiB in memory, then a
// temporary file) with the filename, content type and headers, which the
// framework closes when the request is done. A file field is required unless the
// tag says ",optional".
//
// The size and the number of uploads are not limited unless you ask: a public server uses
// fastapi.SafeLimits() (100 MiB body, 100 files, 1000 fields, 1 MiB per text part; see
// examples/request-body-limits) or sets MaxBodySize, MaxFormFiles and the other form limits.
package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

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
	fastapi.Get(app, "/", uploadForms, fastapi.Name("main"))
	return app
}

// uploadForms is the HTML page of tutorials 002 and 003.
func uploadForms(ctx context.Context, _ struct{}) (fastapi.Responder, error) {
	content := `
<body>
<form action="/files/" enctype="multipart/form-data" method="post">
<input name="files" type="file" multiple>
<input type="submit">
</form>
<form action="/uploadfiles/" enctype="multipart/form-data" method="post">
<input name="files" type="file" multiple>
<input type="submit">
</form>
</body>
    `
	return fastapi.NewHTMLResponse(200, content), nil
}

// tutorial003: the same with descriptions (the description tag).
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/files/", func(ctx context.Context, in struct {
		Files [][]byte `file:"files" description:"Multiple files as bytes"`
	}) (any, error) {
		sizes := make([]int, len(in.Files))
		for i, f := range in.Files {
			sizes[i] = len(f)
		}
		return map[string]any{"file_sizes": sizes}, nil
	}, fastapi.Name("create_files"))
	fastapi.Post(app, "/uploadfiles/", func(ctx context.Context, in struct {
		Files []*fastapi.UploadFile `file:"files" description:"Multiple files as UploadFile"`
	}) (any, error) {
		names := make([]string, len(in.Files))
		for i, f := range in.Files {
			names[i] = f.Filename
		}
		return map[string]any{"filenames": names}, nil
	}, fastapi.Name("create_upload_files"))
	fastapi.Get(app, "/", uploadForms, fastapi.Name("main"))
	return app
}

// SaveUpload copies f into dir and returns the path it wrote.
//
// UploadFile.Filename is whatever the client sent, "../../etc/cron.d/x" or "C:\\x"
// included, so it must never be joined to a directory as it is. This keeps only
// its last element (both kinds of separator), refuses what is no name, and does
// not overwrite an existing file. An application that does not need the client's
// name should generate its own and keep Filename as metadata.
func SaveUpload(dir string, f *fastapi.UploadFile) (string, error) {
	name := f.Filename[strings.LastIndexAny(f.Filename, `/\`)+1:]
	if name == "" || name == "." || name == ".." || strings.ContainsRune(name, 0) {
		return "", errors.New("invalid file name")
	}
	path := filepath.Join(dir, filepath.Base(name))
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, f); err != nil {
		out.Close()
		return "", err
	}
	return path, out.Close()
}

// saveApp saves uploads to dir. For a route that takes uploads, also bound what
// an unauthenticated client can make the server hold: the form is parsed before
// the dependencies run, and each file takes memory (up to 1 MiB) or a temporary
// file and a descriptor.
func saveApp(dir string) *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/save/", func(ctx context.Context, in struct {
		File *fastapi.UploadFile `file:"file"`
	}) (any, error) {
		path, err := SaveUpload(dir, in.File)
		if err != nil {
			return nil, fastapi.NewHTTPException(400, err.Error())
		}
		return map[string]any{"saved": filepath.Base(path)}, nil
	}, fastapi.Name("save_upload"), fastapi.MaxFormFiles(1), fastapi.MaxFormFields(10))
	return app
}

// tutorials maps the tutorial number to its app; a "-non-an" twin is the same
// tutorial written without Annotated, which is the same app in Go.
var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001-non-an": tutorial001,
	"001_02": tutorial00102, "001_02-non-an": tutorial00102,
	"001_03": tutorial00103, "001_03-non-an": tutorial00103,
	"002": tutorial002, "002-non-an": tutorial002,
	"003": tutorial003, "003-non-an": tutorial003,
}

func main() {
	uvicorn.Main(tutorials["001"]())
}
