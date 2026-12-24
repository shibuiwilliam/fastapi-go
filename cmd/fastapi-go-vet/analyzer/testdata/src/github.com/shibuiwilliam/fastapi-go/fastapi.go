// Package fastapi is a stub of the public API of github.com/shibuiwilliam/fastapi-go
// that has just the shapes the analyzer looks at.
package fastapi

import "context"

type App struct{}

type APIRouter struct{}

type Registrar interface{ registrar() }

func (*App) registrar()       {}
func (*APIRouter) registrar() {}

type RouteOption func()

type Opt[T any] struct {
	v   T
	set bool
}

type Union2[A, B any] struct {
	a A
	b B
}

type Request struct{}

func New() *App                    { return &App{} }
func NewRouter() *APIRouter        { return &APIRouter{} }
func Name(name string) RouteOption { return nil }

func Get[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
}
func Post[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
}
func Delete[In, Out any](r Registrar, path string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
}
func APIRoute[In, Out any](r Registrar, path string, methods []string, h func(ctx context.Context, in In) (Out, error), opts ...RouteOption) {
}
func WebSocketRoute[In any](r Registrar, path string, h func(ctx context.Context, ws *WebSocket, in In) error, opts ...RouteOption) {
}

type WebSocket struct{}
