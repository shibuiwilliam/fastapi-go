// Package depgraph holds the providers of dependency injection and compiles the
// dependency graph of a route (FastAPI: the dependency-resolution preparation of
// fastapi.dependencies.utils: get_dependant, get_flat_dependant and the cache-key
// rules of solve_dependencies).
//
// A [Provider] is a compiled registration made by Provide, ProvideWithCleanup,
// ProvideValue, ProvideSecurity or Override. The providers of one router live in a
// [ProviderSet]; the providers a route sees, innermost first, are a
// [ProviderChain]; the overrides of an App are an [OverrideStore].
//
// [CompileGraph] resolves the dependency types of one [Route] into a [Graph]: the
// nodes, their scopes and cache keys, the parameters and the body of the whole
// route. [Check] compiles the graphs of every route of an App and reports the
// definition errors together: a type that nothing provides, a cycle, a scope
// violation.
//
// It is an internal package of the framework and is not part of the public API.
// It does not know the framework's App, routers or route entries: package core
// packs what the compile reads into a [Route] (docs/design/layout.md §3.5 T3) and
// hands over a security scheme as the closures of [SecurityScheme]. It depends on
// package params for the analysis of input structs and on core/di for the
// declarations (Dependency, ProvideOption, Scope).
package depgraph
