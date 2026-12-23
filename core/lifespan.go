package core

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// LifespanFunc is the app lifespan (FastAPI: lifespan= async context manager).
// The startup part runs before the first request; the returned State is copied
// (shallowly) into every request; the returned ShutdownFunc, if non-nil, runs at
// shutdown. An error aborts startup (uvicorn exits with code 3).
type LifespanFunc func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error)

// ShutdownFunc is the shutdown part of a LifespanFunc (the code after yield).
type ShutdownFunc func(ctx context.Context) error
