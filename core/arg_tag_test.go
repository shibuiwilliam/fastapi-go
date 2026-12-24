package core_test

import (
	"context"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The arg tag (docs/design/graphql.md §8.2.6, P10-12). An input struct with a field that
// has arg and no source tag is accepted by the extension bridge (GraphQL resolvers and gRPC
// methods have such arguments, with constraint tags) and is a Build error everywhere else:
// a REST route, a WebSocket route, a provider's input and a struct dependency never set it.

type (
	argEntry struct {
		ID   int    `arg:"id" ge:"1"`
		Name string `arg:"name" max_length:"10"`
		Tag  string `header:"x-tag"`
	}
	argRESTIn struct {
		Limit int `arg:"limit" ge:"1"`
	}
	argDepStruct struct {
		Limit int `arg:"limit" ge:"1"`
		Q     int `query:"q"`
	}
	argUser string
)

func argBuildErr(t *testing.T, app *core.App) string {
	t.Helper()
	err := app.Build()
	if err == nil {
		t.Fatal("Build succeeded, want an error about the arg tag")
	}
	return err.Error()
}

func TestArgTagInAnExtensionEntryBuilds(t *testing.T) {
	t.Parallel()
	app := core.New()
	x := core.NewExtInputs(core.ExtSpec{
		RootArgs: true,
		Prepare: func() ([]core.ExtEntry, error) {
			return []core.ExtEntry{{Label: "test field Query.a", In: reflect.TypeFor[argEntry]()}}, nil
		},
	})
	core.Get(app, "/ext", func(ctx context.Context, in exReqIn) (string, error) {
		s, err := core.NewExtSession(ctx, in.Req, x, false)
		if err != nil {
			return "", err
		}
		v, errs, err := s.Solve(ctx, 0, func(v reflect.Value) []schema.ErrorDetail {
			v.FieldByName("ID").SetInt(7) // the caller binds and validates the arguments
			return nil
		})
		if err != nil || len(errs) != 0 {
			return "", fmt.Errorf("%v %v", errs, err)
		}
		e := v.Interface().(argEntry)
		return fmt.Sprintf("%d|%q|%s", e.ID, e.Name, e.Tag), s.Finish(nil)
	}, core.Name("ext"), core.WithExtInputs(x))
	if err := app.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
	req := httptest.NewRequest("GET", "/ext", nil)
	req.Header.Set("X-Tag", "t")
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != `"7|\"\"|t"` {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
}

func TestArgTagInASubDependencyOfAnEntryIsRejected(t *testing.T) {
	t.Parallel()
	type entry struct {
		Dep argDepStruct `depends:""`
	}
	app := core.New()
	x := core.NewExtInputs(core.ExtSpec{
		RootArgs: true,
		Prepare: func() ([]core.ExtEntry, error) {
			return []core.ExtEntry{{Label: "test field Query.a", In: reflect.TypeFor[entry]()}}, nil
		},
	})
	core.Get(app, "/ext", func(context.Context, struct{}) (string, error) { return "", nil },
		core.Name("ext"), core.WithExtInputs(x))
	msg := argBuildErr(t, app)
	for _, want := range []string{"argDepStruct.Limit", `arg:"limit"`, "only valid in GraphQL and gRPC inputs"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not contain %q:\n%s", want, msg)
		}
	}
}

func TestArgTagInARESTRouteIsABuildError(t *testing.T) {
	t.Parallel()
	app := core.New()
	core.Get(app, "/items", func(context.Context, argRESTIn) (string, error) { return "", nil }, core.Name("items"))
	msg := argBuildErr(t, app)
	for _, want := range []string{"GET /items", "argRESTIn.Limit", `arg:"limit"`, "only valid in GraphQL and gRPC inputs"} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not contain %q:\n%s", want, msg)
		}
	}
}

func TestArgTagInAWebSocketRouteIsABuildError(t *testing.T) {
	t.Parallel()
	app := core.New()
	core.WebSocketRoute(app, "/ws", func(context.Context, *core.WebSocket, argRESTIn) error { return nil }, core.Name("ws"))
	msg := argBuildErr(t, app)
	if !strings.Contains(msg, "argRESTIn.Limit") || !strings.Contains(msg, "only valid in GraphQL and gRPC inputs") {
		t.Errorf("error:\n%s", msg)
	}
}

func TestArgTagWithASourceTagIsAcceptedInREST(t *testing.T) {
	t.Parallel()
	// The field of a handler that GraphQL and REST share: REST reads query:"limit",
	// GraphQL names the argument by arg.
	type in struct {
		Limit int `query:"limit" arg:"first" ge:"1" default:"10"`
	}
	app := core.New()
	core.Get(app, "/items", func(_ context.Context, in in) (int, error) { return in.Limit, nil }, core.Name("items"))
	if err := app.Build(); err != nil {
		t.Fatalf("Build: %v", err)
	}
	req := httptest.NewRequest("GET", "/items?limit=3", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != "3" {
		t.Errorf("= %d %s", rec.Code, rec.Body)
	}
}

func TestArgTagInAProviderIsABuildError(t *testing.T) {
	t.Parallel()
	app := core.New()
	core.Provide(app, func(_ context.Context, in argRESTIn) (argUser, error) { return "u", nil })
	core.Get(app, "/me", func(_ context.Context, in struct {
		U argUser `depends:""`
	}) (string, error) {
		return string(in.U), nil
	}, core.Name("me"))
	msg := argBuildErr(t, app)
	if !strings.Contains(msg, "argRESTIn.Limit") || !strings.Contains(msg, "only valid in GraphQL and gRPC inputs") {
		t.Errorf("error:\n%s", msg)
	}
}

func TestArgTagInAStructDependencyIsABuildError(t *testing.T) {
	t.Parallel()
	app := core.New()
	core.Get(app, "/items", func(_ context.Context, in struct {
		D argDepStruct `depends:""`
	}) (int, error) {
		return in.D.Q, nil
	}, core.Name("items"))
	msg := argBuildErr(t, app)
	if !strings.Contains(msg, "argDepStruct.Limit") || !strings.Contains(msg, "only valid in GraphQL and gRPC inputs") {
		t.Errorf("error:\n%s", msg)
	}
}
