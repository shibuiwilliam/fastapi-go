// Command custom-response ports the FastAPI tutorial page "Custom Response - HTML,
// Stream, File, others" (docs/en/docs/advanced/custom-response.md,
// docs_src/custom_response/tutorialNNN.py).
//
// ResponseClass[R]() is response_class=R (and default_response_class= on the App or a
// router): it decides how a result that is not a Responder is rendered and which media
// type OpenAPI documents. A handler may also return any Responder itself.
//
// Not ported: tutorial001 and tutorial001b (UJSONResponse and ORJSONResponse, which are
// deprecated in FastAPI; encoding/json is the codec here) and tutorial009c (a response
// class that renders with orjson; a Go class implements ResponseClassType the same way
// and would call its own encoder).
//
//	go run ./examples/custom-response
package main

import (
	"context"
	"iter"
	"net/http"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// someFilePath is "large-video-file.mp4" of the tutorial. The tests point it at a
// temporary file.
var someFilePath = "large-video-file.mp4"

const htmlContent = `
    <html>
        <head>
            <title>Some HTML in here</title>
        </head>
        <body>
            <h1>Look ma! HTML!</h1>
        </body>
    </html>
    `

// tutorial002: response_class=HTMLResponse; the str that the handler returns is the body.
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct{}) (string, error) {
		return htmlContent, nil
	}, fastapi.Name("read_items"), fastapi.ResponseClass[fastapi.HTMLResponse]())
	return app
}

// tutorial003: the handler returns an HTMLResponse, which is written as it is (and
// OpenAPI says application/json, as FastAPI does when there is no response_class).
func tutorial003() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct{}) (*fastapi.HTMLResponse, error) {
		return fastapi.NewHTMLResponse(http.StatusOK, htmlContent), nil
	}, fastapi.Name("read_items"))
	return app
}

func generateHTMLResponse() *fastapi.HTMLResponse {
	return fastapi.NewHTMLResponse(http.StatusOK, htmlContent)
}

// tutorial004: both: response_class=HTMLResponse documents text/html and the handler
// returns an HTMLResponse.
func tutorial004() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct{}) (*fastapi.HTMLResponse, error) {
		return generateHTMLResponse(), nil
	}, fastapi.Name("read_items"), fastapi.ResponseClass[fastapi.HTMLResponse]())
	return app
}

// tutorial005: response_class=PlainTextResponse.
func tutorial005() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (string, error) {
		return "Hello World", nil
	}, fastapi.Name("main"), fastapi.ResponseClass[fastapi.PlainTextResponse]())
	return app
}

// tutorial006: a RedirectResponse (307).
func tutorial006() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/typer", func(ctx context.Context, in struct{}) (*fastapi.RedirectResponse, error) {
		return fastapi.NewRedirectResponse("https://typer.tiangolo.com"), nil
	}, fastapi.Name("redirect_typer"))
	return app
}

// tutorial006b: response_class=RedirectResponse; the str is the URL.
func tutorial006b() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/fastapi", func(ctx context.Context, in struct{}) (string, error) {
		return "https://fastapi.tiangolo.com", nil
	}, fastapi.Name("redirect_fastapi"), fastapi.ResponseClass[fastapi.RedirectResponse]())
	return app
}

// tutorial006c: the same with status_code=302.
func tutorial006c() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/pydantic", func(ctx context.Context, in struct{}) (string, error) {
		return "https://docs.pydantic.dev/", nil
	}, fastapi.Name("redirect_pydantic"), fastapi.ResponseClass[fastapi.RedirectResponse](), fastapi.Status(http.StatusFound))
	return app
}

// tutorial007: a StreamingResponse of a generator (an iter.Seq2 of chunks).
func tutorial007() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (*fastapi.StreamingResponse, error) {
		fakeVideoStreamer := func(yield func(string) bool) {
			for range 10 {
				if !yield("some fake video bytes") {
					return
				}
			}
		}
		return fastapi.NewStreamingResponse(fastapi.StreamChunks(iter.Seq[string](fakeVideoStreamer)), ""), nil
	}, fastapi.Name("main"))
	return app
}

// tutorial008: a StreamingResponse of a file-like object (an io.Reader), with a media
// type. StreamReader closes the file when the stream ends, whatever the reason.
func tutorial008() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (*fastapi.StreamingResponse, error) {
		f, err := os.Open(someFilePath)
		if err != nil {
			return nil, err
		}
		return fastapi.NewStreamingResponse(fastapi.StreamReader(ctx, f), "video/mp4"), nil
	}, fastapi.Name("main"))
	return app
}

// tutorial009: a FileResponse.
func tutorial009() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (*fastapi.FileResponse, error) {
		return fastapi.NewFileResponse(someFilePath), nil
	}, fastapi.Name("main"))
	return app
}

// tutorial009b: response_class=FileResponse; the str is the path.
func tutorial009b() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(ctx context.Context, in struct{}) (string, error) {
		return someFilePath, nil
	}, fastapi.Name("main"), fastapi.ResponseClass[fastapi.FileResponse]())
	return app
}

// tutorial010: default_response_class=HTMLResponse on the App.
func tutorial010() *fastapi.App {
	app := fastapi.New(fastapi.ResponseClass[fastapi.HTMLResponse]())
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct{}) (string, error) {
		return "<h1>Items</h1><p>This is a list of items.</p>", nil
	}, fastapi.Name("read_items"))
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
	"006": tutorial006, "006b": tutorial006b, "006c": tutorial006c,
	"007": tutorial007, "008": tutorial008, "009": tutorial009, "009b": tutorial009b,
	"010": tutorial010,
}

func main() {
	uvicorn.Main(tutorial010())
}
