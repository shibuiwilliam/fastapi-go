// Package responses implements the response classes of package fastapi
// (github.com/shibuiwilliam/fastapi-go), after Starlette's responses.py and
// background.py: the Responder interface, the Response, JSONResponse,
// HTMLResponse, PlainTextResponse, RedirectResponse, FileResponse,
// StreamingResponse and EventSourceResponse classes, cookies and
// BackgroundTasks.
//
// This is an implementation package. Do not import it: import
// github.com/shibuiwilliam/fastapi-go, which re-exports the API under the same
// names (fastapi.JSONResponse is the same type as JSONResponse). The package
// has no compatibility guarantee; identifiers in export.go exist only for the
// framework's own packages and may change at any time.
package responses
