package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// Tenant, Repo and Service are the three levels of the dependency chain
// (Python: get_tenant, get_repo, get_service). A named type identifies a
// dependency.
type (
	// Tenant is read from the query string.
	Tenant string
	// Repo depends on Tenant.
	Repo string
	// Service depends on Repo.
	Service string
)

// DiOut is the response model of GET /di.
type DiOut struct {
	Tenant  string `json:"tenant"`
	Repo    string `json:"repo"`
	Service string `json:"service"`
}

// registerDI is scenario 4: handler -> Service -> Repo -> Tenant, none of them
// with a cleanup. Tenant is also asked for directly by the handler and is
// resolved once per request, as FastAPI's dependency cache does.
func registerDI(app *fastapi.App) {
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Tenant string `query:"tenant" max_length:"20" default:"default"`
	}) (Tenant, error) {
		return Tenant(in.Tenant), nil
	})
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Tenant Tenant `depends:""`
	}) (Repo, error) {
		return Repo("repo-" + string(in.Tenant)), nil
	})
	fastapi.Provide(app, func(ctx context.Context, in struct {
		Repo Repo `depends:""`
	}) (Service, error) {
		return Service("svc-" + string(in.Repo)), nil
	})
	fastapi.Get(app, "/di", func(ctx context.Context, in struct {
		Service Service `depends:""`
		Tenant  Tenant  `depends:""`
	}) (DiOut, error) {
		repo := string(in.Service)[len("svc-"):]
		return DiOut{Tenant: string(in.Tenant), Repo: repo, Service: string(in.Service)}, nil
	}, fastapi.Name("di"))
}
