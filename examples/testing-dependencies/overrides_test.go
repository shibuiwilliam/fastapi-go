package main

import (
	"context"
	"net/http"
	"slices"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// The app of compat/cases/dependencies-testing/002-overrides: app.dependency_overrides
// beyond the tutorial's single override. An override has its own parameters, which are
// validated instead of the original's (OpenAPI still documents the original's); it can
// replace a dependency with a header, one with yield, a sub-dependency (the parent is
// not overridden) and a dependency of dependencies=[...]. GET /log answers the events
// recorded since the previous GET /log, which golden.WithSendLog adds "send" to.

// eventLog is the LOG of the Python app.
type eventLog struct {
	mu     sync.Mutex
	events []string
}

func (l *eventLog) Add(event string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, event)
}

func (l *eventLog) take() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	events := slices.Clone(l.events)
	l.events = nil
	if events == nil {
		events = []string{}
	}
	return events
}

type (
	// CurrentUser is what current_user returns (it reads the token header).
	CurrentUser string
	// DB is what get_db yields.
	DB string
	// Child and Parent are the values of the sub-dependency child and of parent(child).
	Child  int
	Parent int
)

// VerifyKey is
//
//	async def verify(x_key: Annotated[str, Header()]):
//	    if x_key != "fake-super-secret-key":
//	        raise HTTPException(status_code=400, detail="X-Key header invalid")
type VerifyKey struct {
	XKey string `header:"x-key"`
}

// Resolve implements fastapi.ResolveHook.
func (v *VerifyKey) Resolve(ctx context.Context) error {
	if v.XKey != "fake-super-secret-key" {
		return fastapi.NewHTTPException(http.StatusBadRequest, "X-Key header invalid")
	}
	return nil
}

// overridesApp is the app with the overrides in place.
func overridesApp() (*fastapi.App, *eventLog) {
	app := fastapi.New()
	log := &eventLog{}
	fastapi.ProvideValue(app, log)
	fastapi.Get(app, "/log", func(ctx context.Context, in struct {
		Log *eventLog `depends:""`
	}) (any, error) {
		return in.Log.take(), nil
	}, fastapi.Name("read_log"), fastapi.IncludeInSchema(false))

	// The dependencies.
	fastapi.Provide(app, commonParameters)
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Token string `header:"token"`
	}) (CurrentUser, error) {
		return CurrentUser("user:" + in.Token), nil
	})
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, in struct {
		Log *eventLog `depends:""`
	}) (DB, fastapi.Cleanup, error) {
		in.Log.Add("db:open")
		return "real-db", func(context.Context, error) error { in.Log.Add("db:close"); return nil }, nil
	})
	fastapi.Provide(app, func(ctx context.Context, in struct {
		X int `query:"x" default:"1"`
	}) (Child, error) {
		return Child(in.X), nil
	})
	fastapi.Provide(app, func(ctx context.Context, in struct {
		C Child `depends:""`
	}) (Parent, error) {
		return Parent(in.C * 10), nil
	})

	// The path operations.
	fastapi.Get(app, "/items/", func(ctx context.Context, in commonIn) (any, error) {
		return in.Commons, nil
	}, fastapi.Name("read_items"))
	fastapi.Get(app, "/me", func(ctx context.Context, in struct {
		User CurrentUser `depends:""`
	}) (any, error) {
		return struct {
			User string `json:"user"`
		}{string(in.User)}, nil
	}, fastapi.Name("read_me"))
	fastapi.Get(app, "/db", func(ctx context.Context, in struct {
		Log *eventLog `depends:""`
		DB  DB        `depends:""`
	}) (any, error) {
		in.Log.Add("handler")
		return struct {
			DB string `json:"db"`
		}{string(in.DB)}, nil
	}, fastapi.Name("read_db"))
	fastapi.Get(app, "/chain", func(ctx context.Context, in struct {
		P Parent `depends:""`
	}) (any, error) {
		return struct {
			P int `json:"p"`
		}{int(in.P)}, nil
	}, fastapi.Name("read_chain"))
	fastapi.Get(app, "/guarded", func(ctx context.Context, _ struct{}) (any, error) {
		return struct {
			OK bool `json:"ok"`
		}{true}, nil
	}, fastapi.Name("read_guarded"), fastapi.Dependencies(fastapi.Dep[VerifyKey]()))

	//docs:start overrides
	// app.dependency_overrides[...] = ...
	fastapi.Override(app, func(ctx context.Context, in struct {
		Page int `query:"page" default:"1"`
	}) (CommonParameters, error) {
		q := "overridden"
		return CommonParameters{Q: &q, Skip: (in.Page - 1) * 10, Limit: 10}, nil
	})
	fastapi.Override(app, func(ctx context.Context, _ struct{}) (CurrentUser, error) { return "fake-user", nil })
	fastapi.OverrideWithCleanup(app, func(ctx context.Context, in struct {
		Log *eventLog `depends:""`
	}) (DB, fastapi.Cleanup, error) {
		in.Log.Add("fake-db:open")
		return "fake-db", func(context.Context, error) error { in.Log.Add("fake-db:close"); return nil }, nil
	})
	fastapi.Override(app, func(ctx context.Context, in struct {
		Y int `query:"y" default:"2"`
	}) (Child, error) {
		return Child(in.Y * 100), nil
	})
	fastapi.Override(app, func(ctx context.Context, _ struct{}) (VerifyKey, error) { return VerifyKey{}, nil })
	//docs:end overrides
	return app, log
}
