package params

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// InjectValues are the framework values an input struct receives by type
// (api.md 4.1). The request pipeline (P2-08) fills the ones it has; a field
// whose value is nil stays at its zero value.
//
// The values are any because this package does not know the types of package
// core (*Request, *WebSocket, HTTPConnection) and does not need to: each is
// stored with reflect.Value.Set, which accepts a concrete value for a field of
// an interface type (HTTPConnection). The caller must leave a field nil rather
// than put a typed nil pointer in it: a typed nil is not nil here and would be
// stored.
//
//   - Request is the *core.Request of an HTTP route.
//   - WebSocket is the *core.WebSocket of a WebSocket route.
//   - Conn is the core.HTTPConnection; when it is nil the field takes WebSocket,
//     or the Request when there is no WebSocket either.
//   - Response is the *responses.Response (FastAPI: the sub-response).
//   - Background is the *responses.BackgroundTasks.
type InjectValues struct {
	Request    any
	Conn       any
	WebSocket  any
	Response   any
	Background any
	Scopes     di.SecurityScopes
}

// inject sets the injected fields of root (FastAPI: the request, websocket,
// http_connection, background_tasks, response and security_scopes parameters of
// solve_dependencies).
func (d *Dependant) inject(root reflect.Value, v *InjectValues) {
	for _, in := range d.Injects {
		dst := in.of(root)
		switch in.Kind {
		case reflectx.InjectRequest:
			if v.Request != nil {
				dst.Set(reflect.ValueOf(v.Request))
			}
		case reflectx.InjectWebSocket:
			if v.WebSocket != nil {
				dst.Set(reflect.ValueOf(v.WebSocket))
			}
		case reflectx.InjectHTTPConnection:
			switch {
			case v.Conn != nil:
				dst.Set(reflect.ValueOf(v.Conn))
			case v.WebSocket != nil:
				dst.Set(reflect.ValueOf(v.WebSocket))
			case v.Request != nil:
				dst.Set(reflect.ValueOf(v.Request))
			}
		case reflectx.InjectResponse:
			if v.Response != nil {
				dst.Set(reflect.ValueOf(v.Response))
			}
		case reflectx.InjectBackgroundTasks:
			if v.Background != nil {
				dst.Set(reflect.ValueOf(v.Background))
			}
		case reflectx.InjectSecurityScopes:
			dst.Set(reflect.ValueOf(v.Scopes))
		}
	}
}
