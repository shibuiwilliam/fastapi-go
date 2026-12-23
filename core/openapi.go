package core

import (
	"fmt"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// The OpenAPI document of the App (FastAPI: FastAPI.openapi(), fastapi.openapi.utils.get_openapi).
//
// Build generates the document once, after the other definition checks have passed, when
// the app serves it (OpenAPIURL is not ""). A schema that cannot be generated (a type
// the JSON Schema generator does not support) is then a Build error, in keeping with
// "report definition errors at startup" (FastAPI would fail on the first request of
// /openapi.json instead). An app that disables the document generates it on the first
// call of OpenAPI or OpenAPIJSON. The result is immutable and shared.

// oaResult is the generation of one Build: the document, made at most once.
type oaResult struct {
	once sync.Once
	doc  *openapi.Document
	err  error
	gen  func() (*openapi.Document, error)
}

// get generates the document on the first call. A panic of the generator (a hook of a
// user type, say) is kept as the error, like Build keeps it, so that every later call
// returns the same error instead of a nil document.
func (r *oaResult) get() (*openapi.Document, error) {
	r.once.Do(func() {
		defer func() {
			if v := recover(); v != nil {
				r.doc = nil
				r.err = joinBuildErrors([]error{fmt.Errorf("fastapi: OpenAPI generation panicked: %v\n%s", v, debug.Stack())})
			}
		}()
		r.doc, r.err = r.gen()
	})
	return r.doc, r.err
}

// OpenAPI returns the OpenAPI 3.1 document of the app (FastAPI: app.openapi()), building
// the app first. The document is generated once per Build and shared: do not modify it.
// It does not contain the request's root_path; see the servers rule in the OpenAPI
// endpoint (FastAPI.setup).
//
// Not covered, compared with FastAPI: include_in_schema=False on a model field, and the
// aliases of a form model (_get_form_model_schema). The named examples of parameters and
// of the body come from ParameterExamples and BodyExamples; see docs/design/api.md
// section 8.3.
func (a *App) OpenAPI() (*openapi.Document, error) {
	b := a.built.Load()
	if b == nil {
		b = a.build()
	}
	if b.err != nil {
		return nil, b.err
	}
	return b.oa.get()
}

// OpenAPIJSON returns the OpenAPI document as JSON with FastAPI's key order
// (FastAPI: json.dumps(app.openapi()), the body of GET /openapi.json).
func (a *App) OpenAPIJSON() ([]byte, error) {
	doc, err := a.OpenAPI()
	if err != nil {
		return nil, err
	}
	return doc.AppendJSON(nil)
}

// openAPIForRootPath is what GET openapi_url answers for a request with the given
// root_path (FastAPI.setup's openapi endpoint), as JSON: with RootPathInServers, a
// root_path that is not already a server URL is put in front of the servers. FastAPI
// edits the dict of the cached document, so a document that has no servers gets the
// "servers" member at the end.
func (a *App) openAPIForRootPath(rootPath string) ([]byte, error) {
	doc, err := a.OpenAPI()
	if err != nil {
		return nil, err
	}
	rp := strings.TrimRight(rootPath, "/")
	if rp == "" || !a.cfg.rootPathInServers {
		return doc.AppendJSON(nil)
	}
	for _, s := range doc.Servers {
		if s != nil && s.URL == rp {
			return doc.AppendJSON(nil)
		}
	}
	root := &openapi.Server{URL: rp}
	if len(doc.Servers) > 0 {
		cp := *doc
		cp.Servers = append([]*openapi.Server{root}, doc.Servers...)
		return cp.AppendJSON(nil)
	}
	b, err := doc.AppendJSON(nil)
	if err != nil {
		return nil, err
	}
	sj, err := root.MarshalJSON()
	if err != nil {
		return nil, err
	}
	// The document is an object that has at least "openapi", "info" and "paths".
	out := make([]byte, 0, len(b)+len(sj)+16)
	out = append(out, b[:len(b)-1]...)
	out = append(out, `,"servers":[`...)
	out = append(out, sj...)
	return append(out, "]}"...), nil
}
