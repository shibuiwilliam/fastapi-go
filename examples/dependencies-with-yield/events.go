package main

// The apps of this file are the event-log cases of compat/cases/dependencies-with-yield
// (007-db, 008-chain, 008e-scopes): the tutorial's dependencies with yield, completed
// with endpoints that show when the code after the yield runs. Every app has a Tracer
// (the Python apps' LOG). GET /log answers the events recorded since the previous GET /log
// and forgets them; "send" (the response starts) is recorded around the app by
// golden.WithSendLog, as the Python apps do by wrapping the ASGI send.

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// newEventApp returns an app that has a Tracer and the /log endpoint (left out of OpenAPI).
//
//docs:start event-app
func newEventApp() (*fastapi.App, *Tracer) {
	app := fastapi.New()
	tr := &Tracer{}
	fastapi.ProvideValue(app, tr)
	fastapi.Get(app, "/log", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
	}) (any, error) {
		return in.Trace.Take(), nil
	}, fastapi.Name("read_log"), fastapi.IncludeInSchema(false))
	return app, tr
}

//docs:end event-app

// traceIn is the input of a provider that records its events.
type traceIn struct {
	Trace *Tracer `depends:""`
}

// ---------------------------------------------------------------------------
// 007-db: tutorial007 get_db and tutorial010 (a context manager in the dependency).

// eventDB is the DBSession of the event apps: it records when it is opened and closed.
type eventDB struct {
	name  string
	trace *Tracer
}

func openEventDB(t *Tracer, name string) *eventDB {
	t.Add(name + ":open")
	return &eventDB{name: name, trace: t}
}

func (d *eventDB) close() { d.trace.Add(d.name + ":close") }

// PlainDB is what get_db yields, and ContextDB what get_db_cm yields: two dependencies
// that yield the same Python class are two types here.
type (
	PlainDB   struct{ *eventDB }
	ContextDB struct{ *eventDB }
)

// tutorial007Events is tutorial007 (get_db with try/finally) and tutorial010 (get_db_cm,
// a context manager) with endpoints around them.
func tutorial007Events() (*fastapi.App, *Tracer) {
	app, tr := newEventApp()
	// async def get_db():
	//     db = DBSession()
	//     try:
	//         yield db
	//     finally:
	//         db.close()
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (PlainDB, fastapi.Cleanup, error) {
		db := openEventDB(in.Trace, "db")
		return PlainDB{db}, func(ctx context.Context, err error) error { db.close(); return nil }, nil
	})
	// async def get_db_cm():
	//     with MySuperContextManager() as db:
	//         yield db
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (ContextDB, fastapi.Cleanup, error) {
		db := openEventDB(in.Trace, "cm")
		return ContextDB{db}, func(ctx context.Context, err error) error { db.close(); return nil }, nil
	})

	type dbOut struct {
		DB string `json:"db"`
	}
	fastapi.Get(app, "/items/", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		DB    PlainDB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return dbOut{in.DB.name}, nil
	}, fastapi.Name("read_items"))
	fastapi.Get(app, "/context-manager/", func(ctx context.Context, in struct {
		Trace *Tracer   `depends:""`
		DB    ContextDB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return dbOut{in.DB.name}, nil
	}, fastapi.Name("read_context_manager"))
	fastapi.Get(app, "/items/{item_id}", func(ctx context.Context, in struct {
		Trace  *Tracer `depends:""`
		ItemID string  `path:"item_id"`
		DB     PlainDB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		if in.ItemID == "missing" {
			return nil, fastapi.NewHTTPException(http.StatusNotFound, "Item not found")
		}
		return struct {
			ItemID string `json:"item_id"`
			DB     string `json:"db"`
		}{in.ItemID, in.DB.name}, nil
	}, fastapi.Name("read_item"))
	fastapi.Get(app, "/boom/", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		DB    PlainDB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return nil, errors.New("boom")
	}, fastapi.Name("boom"))
	fastapi.Get(app, "/validated/", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		DB    PlainDB `depends:""`
		N     int     `query:"n"`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			N int `json:"n"`
		}{in.N}, nil
	}, fastapi.Name("validated"))
	// a and b are one session: the dependency is cached for the request.
	//docs:start twice
	fastapi.Get(app, "/twice/", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		A     PlainDB `depends:""`
		B     PlainDB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			Same bool `json:"same"`
		}{in.A.eventDB == in.B.eventDB}, nil
	}, fastapi.Name("twice"))
	//docs:end twice
	// Depends(get_db, use_cache=False): another session.
	//docs:start twice-nocache
	fastapi.Get(app, "/twice-nocache/", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		A     PlainDB `depends:""`
		B     PlainDB `depends:"nocache"`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			Same bool `json:"same"`
		}{in.A.eventDB == in.B.eventDB}, nil
	}, fastapi.Name("twice_nocache"))
	//docs:end twice-nocache
	fastapi.Get(app, "/both/", func(ctx context.Context, in struct {
		Trace *Tracer   `depends:""`
		DB    PlainDB   `depends:""`
		CM    ContextDB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			DB string `json:"db"`
			CM string `json:"cm"`
		}{in.DB.name, in.CM.name}, nil
	}, fastapi.Name("both"))
	return app, tr
}

// ---------------------------------------------------------------------------
// 008-chain: tutorial008's dependency_a, dependency_b(dep_a) and dependency_c(dep_b).

// ChainA, ChainB and ChainC are the values of dependency_a, dependency_b and dependency_c:
// A, then A+"B", then A+"B"+"C". FailingB is the value of a dependency that fails before
// its yield, and Plain the value of one without yield.
type (
	ChainA   string
	ChainB   string
	ChainC   string
	FailingB string
	Plain    string
)

// started records "<name>:start" and returns the code after the yield, which records how
// the dependency ended: "ok", or "error" when the request failed (the Python code catches
// BaseException around the yield).
//
//docs:start started
func started(t *Tracer, name string) fastapi.Cleanup {
	t.Add(name + ":start")
	return func(ctx context.Context, err error) error {
		if err != nil {
			t.Add(name + ":exit(error)")
		} else {
			t.Add(name + ":exit(ok)")
		}
		return nil
	}
}

//docs:end started

// tutorial008Events is the chain of tutorial008 with endpoints that share, repeat and fail it.
func tutorial008Events() (*fastapi.App, *Tracer) {
	app, tr := newEventApp()
	//docs:start chain
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (ChainA, fastapi.Cleanup, error) {
		return "A", started(in.Trace, "A"), nil
	})
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		A     ChainA  `depends:""`
	}) (ChainB, fastapi.Cleanup, error) {
		return ChainB(string(in.A) + "B"), started(in.Trace, "B"), nil
	})
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		B     ChainB  `depends:""`
	}) (ChainC, fastapi.Cleanup, error) {
		return ChainC(string(in.B) + "C"), started(in.Trace, "C"), nil
	})
	//docs:end chain
	// A dependency that raises before its yield: dependency_a has started, and exits with the error.
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		A     ChainA  `depends:""`
	}) (FailingB, fastapi.Cleanup, error) {
		in.Trace.Add("failing_b:start")
		return "", nil, fastapi.NewHTTPException(http.StatusForbidden, "failing_b")
	})
	fastapi.Provide(app, func(ctx context.Context, in traceIn) (Plain, error) {
		in.Trace.Add("plain")
		return "plain", nil
	})

	fastapi.Get(app, "/chain", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		C     ChainC  `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			C string `json:"c"`
		}{string(in.C)}, nil
	}, fastapi.Name("read_chain"))
	fastapi.Get(app, "/chain/error", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		C     ChainC  `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return nil, fastapi.NewHTTPException(http.StatusTeapot, "I'm a teapot")
	}, fastapi.Name("read_chain_error"))
	// dependency_b is used by dependency_c and again here: it runs once (cached).
	fastapi.Get(app, "/chain/shared", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		C     ChainC  `depends:""`
		B     ChainB  `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			C string `json:"c"`
			B string `json:"b"`
		}{string(in.C), string(in.B)}, nil
	}, fastapi.Name("read_chain_shared"))
	fastapi.Get(app, "/chain/shared-reversed", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		B     ChainB  `depends:""`
		C     ChainC  `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			B string `json:"b"`
			C string `json:"c"`
		}{string(in.B), string(in.C)}, nil
	}, fastapi.Name("read_chain_shared_reversed"))
	// Depends(dependency_b, use_cache=False): B runs a second time, A stays cached.
	fastapi.Get(app, "/chain/nocache", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		C     ChainC  `depends:""`
		B     ChainB  `depends:"nocache"`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			C string `json:"c"`
			B string `json:"b"`
		}{string(in.C), string(in.B)}, nil
	}, fastapi.Name("read_chain_nocache"))
	fastapi.Get(app, "/chain/fails-before-yield", func(ctx context.Context, in struct {
		Trace *Tracer  `depends:""`
		B     FailingB `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			B string `json:"b"`
		}{string(in.B)}, nil
	}, fastapi.Name("read_chain_fails"))
	fastapi.Get(app, "/chain/invalid", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		C     ChainC  `depends:""`
		N     int     `query:"n"`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			C string `json:"c"`
			N int    `json:"n"`
		}{string(in.C), in.N}, nil
	}, fastapi.Name("read_chain_invalid"))
	fastapi.Get(app, "/chain/plain", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		C     ChainC  `depends:""`
		P     Plain   `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			C string `json:"c"`
			P string `json:"p"`
		}{string(in.C), string(in.P)}, nil
	}, fastapi.Name("read_chain_plain"))
	return app, tr
}

// ---------------------------------------------------------------------------
// 008e-scopes: get_username with scope="function" and with the default scope.

// Other is the value of a second dependency with yield.
type Other string

// withEvents registers a dependency with yield that records "<name>:start" and
// "<name>:exit" (try/finally: the exit does not look at the error).
//
//docs:start with-events
func withEvents[T ~string](app *fastapi.App, name string, v T) {
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (T, fastapi.Cleanup, error) {
		in.Trace.Add(name + ":start")
		return v, func(ctx context.Context, err error) error {
			in.Trace.Add(name + ":exit")
			return nil
		}, nil
	})
}

//docs:end with-events

// tutorial008eEvents is tutorial008e with the function scope and the request scope side
// by side, and with errors, streaming and background tasks.
func tutorial008eEvents() (*fastapi.App, *Tracer) {
	app, tr := newEventApp()
	withEvents(app, "username", Username("Rick"))
	withEvents(app, "other", Other("Morty"))

	// route registers GET path with a handler that records "handler" and returns what do returns.
	//docs:start scope-routes
	type in1 = struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:"scope=function"`
	}
	fastapi.Get(app, "/users/me", func(ctx context.Context, in in1) (any, error) {
		in.Trace.Add("handler")
		return string(in.Username), nil
	}, fastapi.Name("get_user_me"))
	fastapi.Get(app, "/users/me/request", func(ctx context.Context, in struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return string(in.Username), nil
	}, fastapi.Name("get_user_me_request"))
	//docs:end scope-routes
	fastapi.Get(app, "/users/me/request-explicit", func(ctx context.Context, in struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:"scope=request"`
	}) (any, error) {
		in.Trace.Add("handler")
		return string(in.Username), nil
	}, fastapi.Name("get_user_me_request_explicit"))
	fastapi.Get(app, "/users/me/mixed", func(ctx context.Context, in struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:"scope=function"`
		Other    Other    `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			Username string `json:"username"`
			Other    string `json:"other"`
		}{string(in.Username), string(in.Other)}, nil
	}, fastapi.Name("get_user_me_mixed"))
	// The same dependency in both scopes runs twice: the cache key includes the scope.
	fastapi.Get(app, "/users/me/both-scopes", func(ctx context.Context, in struct {
		Trace          *Tracer  `depends:""`
		FunctionScoped Username `depends:"scope=function"`
		RequestScoped  Username `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return []string{string(in.FunctionScoped), string(in.RequestScoped)}, nil
	}, fastapi.Name("get_user_me_both_scopes"))
	fastapi.Get(app, "/users/me/error", func(ctx context.Context, in in1) (any, error) {
		in.Trace.Add("handler")
		return nil, fastapi.NewHTTPException(http.StatusNotFound, "function scope error")
	}, fastapi.Name("get_user_me_error"))
	fastapi.Get(app, "/users/me/request-error", func(ctx context.Context, in struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return nil, fastapi.NewHTTPException(http.StatusNotFound, "request scope error")
	}, fastapi.Name("get_user_me_request_error"))
	stream := func(t *Tracer) *fastapi.StreamingResponse {
		return fastapi.NewStreamingResponse(fastapi.StreamChunks(func(yield func(string) bool) {
			for _, ch := range "ab" {
				t.Add("chunk:" + string(ch))
				if !yield(string(ch)) {
					return
				}
			}
		}), "")
	}
	fastapi.Get(app, "/users/me/stream", func(ctx context.Context, in in1) (any, error) {
		in.Trace.Add("handler")
		return stream(in.Trace), nil
	}, fastapi.Name("get_user_me_stream"))
	fastapi.Get(app, "/users/me/stream-request", func(ctx context.Context, in struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return stream(in.Trace), nil
	}, fastapi.Name("get_user_me_stream_request"))
	//docs:start background-route
	fastapi.Get(app, "/users/me/background", func(ctx context.Context, in struct {
		Trace      *Tracer `depends:""`
		Background *fastapi.BackgroundTasks
		Username   Username `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		in.Background.AddTask(func(context.Context) error { in.Trace.Add("task"); return nil })
		return string(in.Username), nil
	}, fastapi.Name("get_user_me_background"))
	//docs:end background-route
	fastapi.Get(app, "/users/me/background-function", func(ctx context.Context, in struct {
		Trace      *Tracer `depends:""`
		Background *fastapi.BackgroundTasks
		Username   Username `depends:"scope=function"`
	}) (any, error) {
		in.Trace.Add("handler")
		in.Background.AddTask(func(context.Context) error { in.Trace.Add("task"); return nil })
		return string(in.Username), nil
	}, fastapi.Name("get_user_me_background_function"))
	fastapi.Get(app, "/users/me/invalid", func(ctx context.Context, in struct {
		Trace    *Tracer  `depends:""`
		Username Username `depends:"scope=function"`
		N        int      `query:"n"`
	}) (any, error) {
		in.Trace.Add("handler")
		return in.N, nil
	}, fastapi.Name("get_user_me_invalid"))

	// Exits that raise: a dependency whose code after the yield raises an exception.
	type (
		failing string
		boom    string
	)
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (failing, fastapi.Cleanup, error) {
		in.Trace.Add("failing:start")
		return "x", func(ctx context.Context, err error) error {
			in.Trace.Add("failing:exit")
			return fastapi.NewHTTPException(http.StatusBadRequest, "exit failed")
		}, nil
	})
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (boom, fastapi.Cleanup, error) {
		in.Trace.Add("boom:start")
		return "x", func(ctx context.Context, err error) error {
			in.Trace.Add("boom:exit")
			return errors.New("exit boom")
		}, nil
	})
	fastapi.Get(app, "/exit-raises/function", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		X     failing `depends:"scope=function"`
	}) (any, error) {
		in.Trace.Add("handler")
		return string(in.X), nil
	}, fastapi.Name("exit_raises_function"))
	fastapi.Get(app, "/exit-raises/request", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		X     failing `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return string(in.X), nil
	}, fastapi.Name("exit_raises_request"))
	fastapi.Get(app, "/exit-raises/function-after-handler-error", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		X     failing `depends:"scope=function"`
	}) (any, error) {
		in.Trace.Add("handler")
		return nil, fastapi.NewHTTPException(http.StatusNotFound, "handler failed")
	}, fastapi.Name("exit_raises_function_after_error"))
	fastapi.Get(app, "/exit-raises/request-after-handler-error", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		X     failing `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return nil, fastapi.NewHTTPException(http.StatusNotFound, "handler failed")
	}, fastapi.Name("exit_raises_request_after_error"))
	fastapi.Get(app, "/exit-raises/runtime-error-function", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		X     boom    `depends:"scope=function"`
	}) (any, error) {
		in.Trace.Add("handler")
		return string(in.X), nil
	}, fastapi.Name("exit_boom_function"))
	fastapi.Get(app, "/exit-raises/runtime-error-request", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		X     boom    `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return string(in.X), nil
	}, fastapi.Name("exit_boom_request"))
	fastapi.Get(app, "/exit-raises/both", func(ctx context.Context, in struct {
		Trace *Tracer `depends:""`
		A     boom    `depends:"scope=function"`
		B     failing `depends:"scope=function"`
	}) (any, error) {
		in.Trace.Add("handler")
		return []string{string(in.A), string(in.B)}, nil
	}, fastapi.Name("exit_raises_both"))
	return app, tr
}

// ---------------------------------------------------------------------------
// 010c-lifespan: tutorial010b's lifespan-scoped dependency with an event log.

// Client stands in for the HTTP client of tutorial010b; Number counts the clients created.
type Client struct{ Number int }

// PerRequest is the value of a request-scoped dependency that uses the client.
type PerRequest string

// tutorial010cEvents is an app whose lifespan dependency is created by App.Startup (the
// caller starts the app, as Starlette's TestClient does), once, and shared by every request.
func tutorial010cEvents() (*fastapi.App, *Tracer) {
	app, tr := newEventApp()
	var created int
	//docs:start lifespan
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in traceIn) (*Client, fastapi.Cleanup, error) {
		created++
		in.Trace.Add("client:start")
		c := &Client{Number: created}
		return c, func(context.Context, error) error { in.Trace.Add("client:close"); return nil }, nil
	}, fastapi.ProvideScope(fastapi.ScopeLifespan))
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in struct {
		Trace  *Tracer `depends:""`
		Client *Client `depends:""`
	}) (PerRequest, fastapi.Cleanup, error) {
		in.Trace.Add("request:start")
		return PerRequest("request-of-client-" + strconv.Itoa(in.Client.Number)), func(context.Context, error) error {
			in.Trace.Add("request:exit")
			return nil
		}, nil
	})
	//docs:end lifespan
	fastapi.Get(app, "/client", func(ctx context.Context, in struct {
		Trace  *Tracer `depends:""`
		Client *Client `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			Client int `json:"client"`
		}{in.Client.Number}, nil
	}, fastapi.Name("read_client"))
	fastapi.Get(app, "/per-request", func(ctx context.Context, in struct {
		Trace   *Tracer    `depends:""`
		Request PerRequest `depends:""`
		Client  *Client    `depends:""`
	}) (any, error) {
		in.Trace.Add("handler")
		return struct {
			Request string `json:"request"`
			Client  int    `json:"client"`
		}{string(in.Request), in.Client.Number}, nil
	}, fastapi.Name("read_per_request"))
	return app, tr
}
