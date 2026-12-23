// Package user checks, from a consumer's point of view, that the generated
// facade keeps type identity, methods, errors.As, sealed interfaces and
// generic inference intact.
package user

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"example.com/fx"
	"example.com/fx/core"
	"example.com/fx/core/datastructures"
	"example.com/fx/core/di"
	"example.com/fx/core/responses"
)

type token struct{ User string }

type tokenScheme struct{}

func (tokenScheme) Authenticate(ctx context.Context, c fx.HTTPConnection) (token, error) {
	return token{User: c.Header("X-User")}, nil
}

type conn struct{}

func (conn) Header(string) string { return "ada" }

// embedsApp promotes the unexported method of core.App, so it is a Registrar
// even though the interface is sealed.
type embedsApp struct{ *fx.App }

func TestTypeIdentity(t *testing.T) {
	var a *fx.App = core.New(fx.Title("t"))
	var b *core.App = a
	if a != b || a.Title != "t" {
		t.Fatal("alias identity")
	}
	var _ fx.AppOption = core.Title("x")
	var _ core.AppOption = fx.Title("x")
	var _ fx.Registrar = a
	var _ fx.Registrar = embedsApp{a}
	var _ core.Registrar = embedsApp{a}
	var _ http.Handler = a
	var _ fx.Handler = fx.LifespanFunc(func(context.Context, *fx.App) error { return nil })
	var _ core.LifespanFunc = fx.Handler(nil)
	var _ func(http.Handler) http.Handler = fx.Middleware(nil)
	var _ fx.Headers = core.HeadersOf(http.Header{})
	var _ datastructures.Headers = fx.HeadersOf(http.Header{})
	var _ responses.Responder = &fx.JSONResponse{Status: 200}
	var _ fx.Responder = &responses.JSONResponse{}
	if fmt.Sprintf("%T", a) != "*core.App" {
		t.Fatalf("%%T = %T", a)
	}
}

func TestErrors(t *testing.T) {
	err := fx.New().Build()
	var be *fx.BuildError
	if !errors.As(err, &be) || len(be.Problems) != 1 {
		t.Fatalf("errors.As: %v", err)
	}
	var ce *core.BuildError = be
	_ = ce
	if !errors.Is(fx.ErrClosed, core.ErrClosed) || !errors.Is(fx.ErrFirst, core.ErrFirst) || !errors.Is(fx.ErrSecond, core.ErrSecond) {
		t.Fatal("sentinel errors must be the same values")
	}
	if !errors.Is(fmt.Errorf("wrapped: %w", fx.ErrClientDisconnect), responses.ErrClientDisconnect) {
		t.Fatal("ErrClientDisconnect")
	}
	if wrapped := errors.Join(err); !errors.As(wrapped, &be) {
		t.Fatal("errors.As through Join")
	}
}

func TestGenericWrappers(t *testing.T) {
	a := fx.New()
	// In and Out are inferred from the handler through the wrapper.
	fx.Get(a, "/x", func(ctx context.Context, in struct{ Q string }) (string, error) { return in.Q, nil })
	fx.Get[struct{}, int](a, "/y", func(context.Context, struct{}) (int, error) { return 1, nil })
	// ResponseModel[T]() cannot be inferred.
	var _ core.RouteOption = fx.ResponseModel[int]()
	// The interface method gives T = token.
	fx.ProvideSecurity(a, tokenScheme{})
	var sc fx.SecurityScheme[token] = tokenScheme{}
	if tok, _ := sc.Authenticate(context.Background(), conn{}); tok.User != "ada" {
		t.Fatalf("Authenticate = %+v", tok)
	}
	// A union constraint is copied.
	if n := fx.StreamChunks(a, make(chan string)); n != 0 {
		t.Fatal(n)
	}
	if n := fx.StreamChunks(a, make(chan []byte)); n != 0 {
		t.Fatal(n)
	}
	fx.Noop("x", 1, 2)
	fx.Quiet()
	if got := fx.Override[int](a, 3, context.Background()); got != 0 {
		t.Fatal(got)
	}
	if got := fx.Convert([]int{1, 2}); len(got) != 2 {
		t.Fatal(got)
	}
}

func TestGenericTypes(t *testing.T) {
	var o fx.Opt[int] = core.Some(3)
	if v, ok := o.Get(); !ok || v != 3 {
		t.Fatal(v, ok)
	}
	var _ core.Opt[string] = fx.Opt[string]{V: "a", Set: true}
	var _ fx.Stat[float64] = core.Stat[float64]{Sum: 1.5}
	var _ fx.Constrained[int] = fx.Stat[int]{}
	var _ fx.Pair[string, []int] = core.Pair[string, []int]{}
	var _ fx.Cleanup = func(context.Context) error { return nil }
	var _ di.Cleanup = fx.Cleanup(nil)
}

func TestConstsAndVars(t *testing.T) {
	var s fx.Scope = fx.ScopeRequest
	if s != di.ScopeRequest || s.String() != "request" {
		t.Fatal(s)
	}
	switch fx.Scope(0) {
	case fx.ScopeFunction:
	default:
		t.Fatal("ScopeFunction must be 0")
	}
	if fx.ScopeLifespan != 2 || fx.MaxDepth != 32 {
		t.Fatal("constant values")
	}
	var m fx.Mode = fx.ModeB
	if m != "b" {
		t.Fatal(m)
	}
	var _ = fx.Dep(nil...)
}
