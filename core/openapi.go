package core

import (
	"container/list"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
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
//
// The JSON of the document is cached with it (FastAPI: app.openapi_schema, plus the
// json.dumps that JSONResponse does on every request): the bytes of GET openapi_url are
// made once per Build and per root_path, and a registration after Build makes the next
// Build generate the document, and its bytes, again.

// maxRootPathVariants bounds the root paths whose JSON is cached. A root path comes from
// the server or from the mounts, so a handful exist; but a mount with a path parameter
// ("/{tenant}/api") gives one per value, which a client chooses. The cache therefore keeps
// the most recently used ones (LRU), so a client that asks for many different values pushes
// out only the entries that nobody uses; the memory stays bounded.
const maxRootPathVariants = 32

// oaJSON is the JSON of the document for one root path, made once.
type oaJSON struct {
	key  string
	once sync.Once
	json []byte
	resp *responses.Response
	err  error
}

// oaResult is the generation of one Build: the document, made at most once, and its JSON.
type oaResult struct {
	once sync.Once
	doc  *openapi.Document
	err  error
	gen  func() (*openapi.Document, error)
	// done is set when the document is ready; owner is the goroutine generating it, so
	// that a generator that asks for the document it is making fails instead of waiting
	// for itself.
	done  atomic.Bool
	owner atomic.Uint64

	mu       sync.Mutex
	variants map[string]*list.Element // of *oaJSON, most recently used at the front
	lru      list.List
}

// get generates the document on the first call. A panic of the generator (a hook of a
// user type, say) is kept as the error, like Build keeps it, so that every later call
// returns the same error instead of a nil document.
func (r *oaResult) get() (*openapi.Document, error) {
	if !r.done.Load() && r.owner.Load() == goroutineID() {
		return nil, errors.New("fastapi: the OpenAPI function asked for the document it is generating (call App.GenerateOpenAPI instead of App.OpenAPI)")
	}
	r.once.Do(func() {
		r.owner.Store(goroutineID())
		defer func() {
			if v := recover(); v != nil {
				r.doc = nil
				r.err = joinBuildErrors([]error{fmt.Errorf("fastapi: OpenAPI generation panicked: %v\n%s", v, debug.Stack())})
			}
			r.owner.Store(0)
			r.done.Store(true)
		}()
		r.doc, r.err = r.gen()
	})
	return r.doc, r.err
}

// body returns the JSON of the document for the root path (already trimmed of its trailing
// slashes; "" means the document as it is). rootPathInServers says whether the root path
// goes into the servers: when it does not, every root path has the same bytes.
func (r *oaResult) body(rootPath string, rootPathInServers bool) (*oaJSON, error) {
	doc, err := r.get()
	if err != nil {
		return nil, err
	}
	if !rootPathInServers {
		rootPath = ""
	}
	var b *oaJSON
	r.mu.Lock()
	if e, ok := r.variants[rootPath]; ok {
		r.lru.MoveToFront(e)
		b = e.Value.(*oaJSON)
	} else {
		if r.variants == nil {
			r.variants = make(map[string]*list.Element, 2)
		}
		if r.lru.Len() >= maxRootPathVariants {
			// A request that is rendering the evicted entry keeps its pointer.
			old := r.lru.Remove(r.lru.Back()).(*oaJSON)
			delete(r.variants, old.key)
		}
		b = &oaJSON{key: rootPath}
		r.variants[rootPath] = r.lru.PushFront(b)
	}
	r.mu.Unlock()
	b.once.Do(func() {
		b.json, b.err = renderOpenAPIJSON(doc, rootPath)
		if b.err == nil {
			b.resp = responses.NewResponse(200, b.json, "application/json")
		}
	})
	return b, b.err
}

// oaOf returns the OpenAPI result of the current build, building the app first.
func (a *App) oaOf() (*oaResult, error) {
	b := a.built.Load()
	if b == nil {
		b = a.build()
	}
	if b.err != nil {
		return nil, b.err
	}
	return b.oa, nil
}

// OpenAPI returns the OpenAPI 3.1 document of the app (FastAPI: app.openapi()), building
// the app first. The document is generated once per Build and shared: do not modify it.
// It does not contain the request's root_path; see the servers rule in the OpenAPI
// endpoint (FastAPI.setup).
//
// The generator can be replaced with SetOpenAPIFunc.
//
// Not covered, compared with FastAPI: include_in_schema=False on a model field, and the
// aliases of a form model (_get_form_model_schema). The named examples of parameters and
// of the body come from ParameterExamples and BodyExamples; see docs/design/api.md
// section 8.3.
func (a *App) OpenAPI() (*openapi.Document, error) {
	oa, err := a.oaOf()
	if err != nil {
		return nil, err
	}
	return oa.get()
}

// OpenAPIJSON returns the OpenAPI document as JSON with FastAPI's key order
// (FastAPI: json.dumps(app.openapi()), the body of GET /openapi.json without a root_path).
// The bytes are made once per Build; the caller gets its own copy.
func (a *App) OpenAPIJSON() ([]byte, error) {
	oa, err := a.oaOf()
	if err != nil {
		return nil, err
	}
	b, err := oa.body("", false)
	if err != nil {
		return nil, err
	}
	return slices.Clone(b.json), nil
}

// GenerateOpenAPI generates the OpenAPI document of the app now, with the built-in
// generator (FastAPI: fastapi.openapi.utils.get_openapi(routes=app.routes, ...)). Unlike
// OpenAPI the result is new, so the caller may change it, and it is neither cached nor
// affected by SetOpenAPIFunc. It is what a function given to SetOpenAPIFunc starts from.
//
// Every call generates the document again, and everything the document holds (the values
// of ParameterExamples, BodyExamples, OpenAPIExtra, Responses, Servers, Contact, defaults
// and examples of models, ...) is copied on the way: no pointer, map or slice is shared
// with the application's definitions, another document or the cached bytes.
func (a *App) GenerateOpenAPI() (*openapi.Document, error) { return a.generateOpenAPI() }

// SetOpenAPIFunc replaces the generation of the OpenAPI document (FastAPI: assigning
// app.openapi = custom_openapi, "Extending OpenAPI"). Build calls fn once and keeps
// the result, which App.OpenAPI, App.OpenAPIJSON, the openapi_url route and the docs
// pages use; this is the effect of the app.openapi_schema cache in FastAPI's recipe. A
// route registered later makes the next Build call fn again.
//
// fn usually calls app.GenerateOpenAPI, changes the document (info, x-logo, tags, ...)
// and returns it; it must not call App.OpenAPI or OpenAPIJSON (that is an error, not a
// deadlock). The returned document is shared by every request and must not be modified
// afterwards. An error or a nil document is a Build error. nil restores the built-in
// generator.
func (a *App) SetOpenAPIFunc(fn func(app *App) (*openapi.Document, error)) {
	a.mu.Lock()
	a.openAPIFn = fn
	a.mu.Unlock()
	a.invalidate()
}

// openAPIGenerator is the function that makes the document of a build.
func (a *App) openAPIGenerator() func() (*openapi.Document, error) {
	a.mu.Lock()
	fn := a.openAPIFn
	a.mu.Unlock()
	if fn == nil {
		return a.generateOpenAPI
	}
	return func() (*openapi.Document, error) {
		doc, err := fn(a)
		if err != nil {
			return nil, fmt.Errorf("fastapi: SetOpenAPIFunc: %w", err)
		}
		if doc == nil {
			return nil, errors.New("fastapi: SetOpenAPIFunc: the function returned a nil document")
		}
		return doc, nil
	}
}

// openAPIForRootPath is what GET openapi_url answers for a request with the given
// root_path (FastAPI.setup's openapi endpoint), as JSON: with RootPathInServers, a
// root_path that is not already a server URL is put in front of the servers. The bytes
// are shared; do not modify them.
func (a *App) openAPIForRootPath(rootPath string) ([]byte, error) {
	oa, err := a.oaOf()
	if err != nil {
		return nil, err
	}
	b, err := oa.body(strings.TrimRight(rootPath, "/"), a.cfg.rootPathInServers)
	if err != nil {
		return nil, err
	}
	return b.json, nil
}

// openAPIResponse is the response of GET openapi_url (JSONResponse(schema)) for the root
// path of the request; it is made once per root path and shared.
func (a *App) openAPIResponse(rootPath string) (*responses.Response, error) {
	oa, err := a.oaOf()
	if err != nil {
		return nil, err
	}
	b, err := oa.body(strings.TrimRight(rootPath, "/"), a.cfg.rootPathInServers)
	if err != nil {
		return nil, err
	}
	return b.resp, nil
}

// renderOpenAPIJSON is json.dumps of the document that FastAPI.setup's openapi endpoint
// answers for the root path rp (without trailing slashes): rp, if it is not empty and
// not already a server URL, is put in front of the servers. FastAPI edits the dict of the
// cached document, so a document that has no servers gets the "servers" member at the
// end.
func renderOpenAPIJSON(doc *openapi.Document, rp string) ([]byte, error) {
	if rp == "" {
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
