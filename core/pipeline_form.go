package core

import (
	"math"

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
// middleware's exit stack (file_stack), which unwinds after the response, the
// background tasks and the request-scoped cleanups of the dependencies, and after the
// handler for exceptions has answered. The cleanup phase of the pipeline closes them
// (pipeline_cleanup.go): the last of the request scope, or, when the request failed,
// when the exception layer is done with it (trackedWriter.deferClose).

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
