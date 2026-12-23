package core

import (
	"context"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// Middleware is a standard net/http middleware. Any func(http.Handler)
// http.Handler, including those of package middleware and third-party
// libraries, can be passed to App.AddMiddleware.
type Middleware = func(http.Handler) http.Handler

// CallNext calls the rest of the stack from an HTTPMiddleware (Starlette:
// call_next). The returned response streams the downstream body; its status and
// headers can be changed before it is returned.
type CallNext func(ctx context.Context, r *Request) (*responses.StreamingResponse, error)

// HTTPMiddleware adapts a function middleware (FastAPI: @app.middleware("http"),
// Starlette: BaseHTTPMiddleware).
//
//	app.AddMiddleware(fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
//		start := time.Now()
//		res, err := next(ctx, r)
//		if err != nil {
//			return nil, err
//		}
//		res.Headers.Set("X-Process-Time", time.Since(start).String())
//		return res, nil
//	}))
func HTTPMiddleware(fn func(ctx context.Context, r *Request, next CallNext) (responses.Responder, error)) Middleware {
	panic(notImplemented)
}
