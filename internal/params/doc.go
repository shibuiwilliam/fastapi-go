// Package params analyses the input struct of a route and binds a request to it
// (FastAPI: fastapi.dependencies.models.Dependant and the parameter part of
// fastapi.dependencies.utils: get_dependant, analyze_param, request_params_to_args
// and request_body_to_args).
//
// [DependantOf] reads the tags of a struct type once and compiles a [Dependant]:
// the path, query, header, cookie, body, form and file parameters, the fields
// that receive framework values by type, and the sub-dependencies. [BindInput]
// then builds the input struct from a [Request]: it reads the body once, binds
// the parameters in FastAPI's order and returns the 422 errors it collected, in
// the order of FastAPI's "detail".
//
// It is an internal package of the framework and is not part of the public API.
// It does not know the framework's App, route or request types: the request is
// the small interface [Request], and the values injected into the input struct
// are any ([InjectValues]) that package core fills in.
package params
