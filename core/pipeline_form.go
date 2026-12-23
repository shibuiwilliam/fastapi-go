package core

import (
	"context"
	"math"
	"net/http"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// Forms in the pipeline (P5-01).
//
// Form limits: Request.FormData applies the limits of the App (the connection
// info the server layer installed) overridden, key by key, by the ones the route
// resolved from its routers, includes and own options (commonFormLimits). In FastAPI
// the same happens through the form_limits of the scope and of the route.
//
// Files: the files of a parsed form (spooled uploads, possibly open temporary
// files) are closed when the request is done: FastAPI pushes form.close on the
// middleware's exit stack (file_stack), which unwinds after the response and the
// background tasks. Until the request-scoped cleanup phase exists (P3-04), the
// pipeline closes them itself: when ServeHTTP returns, or, when the response has
// background tasks, after the last task (they may read the uploads). P3-04 folds
// this into its cleanup phase.

// commonFormLimits converts the form limits of a resolved route. A limit that no
// level set stays unset (the Starlette default).
func commonFormLimits(c *commonConfig) (l conninfo.FormLimits) {
	if c.maxFormFiles != nil {
		l = l.WithFiles(*c.maxFormFiles)
	}
	if c.maxFormFields != nil {
		l = l.WithFields(*c.maxFormFields)
	}
	if c.maxFormPartSize != nil {
		l = l.WithPartSize(int(min(*c.maxFormPartSize, math.MaxInt)))
	}
	return l
}

// formCleanup closes the form of a request that has one. The pipeline puts it in
// the request context when the form has been parsed, so that runAfter can take
// the closing over (handed) and run it after the background tasks.
type formCleanup struct {
	req    *Request
	handed bool
}

type formCleanupKey struct{}

// withFormCleanup returns r carrying a formCleanup for req's form.
func withFormCleanup(r *http.Request, req *Request) (*http.Request, *formCleanup) {
	fc := &formCleanup{req: req}
	return r.WithContext(context.WithValue(r.Context(), formCleanupKey{}, fc)), fc
}

// formCleanupOf returns the formCleanup of the request context, nil if the
// request has no parsed form.
func formCleanupOf(r *http.Request) *formCleanup {
	fc, _ := r.Context().Value(formCleanupKey{}).(*formCleanup)
	return fc
}
