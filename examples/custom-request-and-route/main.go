// Command custom-request-and-route ports the FastAPI how-to "Custom Request and
// APIRoute class" (docs/en/docs/how-to/custom-request-and-route.md,
// docs_src/custom_request_and_route/tutorial001.py to tutorial003.py). The golden files
// compare each app with the real FastAPI
// (compat/cases/custom-request-and-route/NNN, see main_test.go).
//
// FastAPI Go has no route class: the request and the response of a route are wrapped by an
// HTTP middleware (fastapi.HTTPMiddleware), which sees the request before the route, can
// replace its body, and can change the response, or by an exception handler for the errors
// of the route. A middleware belongs to the app, not to a router, so the middleware of
// tutorial003 does its work for the paths of the router only.
//
//	go run ./examples/custom-request-and-route
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"slices"
	"strconv"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:start sum-type
type sum struct {
	Sum int `json:"sum"`
}

//docs:end sum-type

// gunzip is GzipRequest: the body of a request that has a Content-Encoding header line
// "gzip" is decompressed. Python's getlist("Content-Encoding") has one element per header
// line, so "br, gzip" in one line does not match, and nor does "GZIP"; the same is done here.
// A body that is not gzip data is a 400 (the exception of request.body() is turned into
// "There was an error parsing the body").
//
//docs:start gunzip
func gunzip() fastapi.Middleware {
	return fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
		if slices.Contains(r.Header.Values("Content-Encoding"), "gzip") {
			raw, err := r.BodyBytes()
			if err != nil {
				return nil, err
			}
			zr, err := gzip.NewReader(bytes.NewReader(raw))
			var plain []byte
			if err == nil {
				plain, err = io.ReadAll(zr)
			}
			if err != nil {
				// a middleware is outside the exception handlers: answer 400 itself
				return fastapi.NewJSONResponse(400, struct {
					Detail string `json:"detail"`
				}{"There was an error parsing the body"}), nil
			}
			r.Body = io.NopCloser(bytes.NewReader(plain))
			r.ContentLength = int64(len(plain))
		}
		return next(ctx, r)
	})
}

//docs:end gunzip

// tutorial001 is
//
//	app.router.route_class = GzipRoute
//
//	@app.post("/sum")
//	async def sum_numbers(numbers: Annotated[list[int], Body()]):
//	    return {"sum": sum(numbers)}
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(gunzip())
	fastapi.Post(app, "/sum", func(ctx context.Context, in struct {
		Numbers []int `body:""`
	}) (any, error) {
		total := 0
		for _, n := range in.Numbers {
			total += n
		}
		return sum{total}, nil
	}, fastapi.Name("sum_numbers"))
	return app
}

//docs:end tutorial001

// tutorial002 is the ValidationErrorLoggingRoute: a validation error of the route becomes
// an HTTPException 422 whose detail has the errors and the body that was sent.
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	type detail struct {
		Errors []schema.ErrorDetail `json:"errors"`
		Body   string               `json:"body"`
	}
	app := fastapi.New()
	fastapi.ExceptionHandler(app, func(ctx context.Context, r *fastapi.Request, err *fastapi.RequestValidationError) (fastapi.Responder, error) {
		body, berr := r.BodyBytes()
		if berr != nil {
			return nil, berr
		}
		return fastapi.NewJSONResponse(422, struct {
			Detail detail `json:"detail"`
		}{detail{err.Errors(), string(body)}}), nil
	})
	fastapi.Post(app, "/", func(ctx context.Context, in struct {
		Numbers []int `body:""`
	}) (any, error) {
		total := 0
		for _, n := range in.Numbers {
			total += n
		}
		return total, nil
	}, fastapi.Name("sum_numbers"))
	return app
}

//docs:end tutorial002

//docs:start message-type
type message struct {
	Message string `json:"message"`
}

//docs:end message-type

// tutorial003 is the TimedRoute of a router: its routes get the header X-Response-Time (the
// seconds that the route took), the routes of the app do not. The middleware checks the path.
//
//docs:start tutorial003
func tutorial003() *fastapi.App {
	app := fastapi.New()
	app.AddMiddleware(fastapi.HTTPMiddleware(func(ctx context.Context, r *fastapi.Request, next fastapi.CallNext) (fastapi.Responder, error) {
		before := time.Now()
		response, err := next(ctx, r)
		// the route class only wraps a route that matched: not the 404 and 405 of the router
		if err != nil || r.URL.Path != "/timed" || response.StatusCode == 405 {
			return response, err
		}
		response.Headers.Set("X-Response-Time", strconv.FormatFloat(time.Since(before).Seconds(), 'g', -1, 64))
		return response, nil
	}))
	fastapi.Get(app, "/", func(ctx context.Context, _ struct{}) (any, error) {
		return message{"Not timed"}, nil
	}, fastapi.Name("not_timed"))
	router := fastapi.NewRouter()
	fastapi.Get(router, "/timed", func(ctx context.Context, _ struct{}) (any, error) {
		return message{"It's the time of my life"}, nil
	}, fastapi.Name("timed"))
	app.IncludeRouter(router)
	return app
}

//docs:end tutorial003

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002, "003": tutorial003}

func main() {
	uvicorn.Main(tutorial001())
}
