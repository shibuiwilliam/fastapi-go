package templating

import (
	"errors"
	"html/template"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// TemplateResponse is a rendered template, ready to be written (Starlette:
// _TemplateResponse). It is a fastapi.HTMLResponse whose content is the rendered
// template, so StatusCode, Headers, MediaType and Background can be adjusted
// before it is written, and it remembers the template and the context it was
// rendered with.
//
// Return it from a handler (Out = *templating.TemplateResponse) together with
// fastapi.ResponseClass[fastapi.HTMLResponse]() to document text/html.
type TemplateResponse struct {
	*fastapi.HTMLResponse
	name    string
	tmpl    *template.Template
	context map[string]any
}

// Name returns the template name given to TemplateResponse (Starlette:
// response.template.name).
func (r *TemplateResponse) Name() string { return r.name }

// Template returns the parsed template (Starlette: response.template). It is
// shared with the cache: do not modify it.
func (r *TemplateResponse) Template() *template.Template { return r.tmpl }

// Context returns the data the template was rendered with, including "request"
// and the context processors' values (Starlette: response.context). Do not
// modify it.
func (r *TemplateResponse) Context() map[string]any { return r.context }

// ResponseClass implements fastapi.ResponseClassType (text/html).
func (TemplateResponse) ResponseClass() fastapi.ResponseClassInfo {
	return fastapi.HTMLResponse{}.ResponseClass()
}

// DebugReceiver can be implemented by an http.ResponseWriter, or by a writer it
// wraps through an Unwrap() http.ResponseWriter method, to learn which template
// and context a response was rendered with. A test client implements it to
// provide response.template and response.context (Starlette: the
// "http.response.debug" ASGI extension, which the test client enables).
type DebugReceiver interface {
	TemplateRendered(name string, tmpl *template.Template, context map[string]any)
}

// WriteResponse implements fastapi.Responder: it reports the template to a
// DebugReceiver, if the writer has one, and then writes the HTML response.
func (r *TemplateResponse) WriteResponse(w http.ResponseWriter, req *http.Request) error {
	if r == nil || r.HTMLResponse == nil {
		return errors.New("templating: WriteResponse on a TemplateResponse that was not created by TemplateResponse")
	}
	for cur := w; cur != nil; {
		if d, ok := cur.(DebugReceiver); ok {
			d.TemplateRendered(r.name, r.tmpl, r.context)
			break
		}
		u, ok := cur.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			break
		}
		cur = u.Unwrap()
	}
	return r.HTMLResponse.WriteResponse(w, req)
}
