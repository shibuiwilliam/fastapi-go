package core

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// injectValues are the framework values an input struct receives by type
// (api.md 4.1). The request pipeline (P2-08) fills the ones it has; a field
// whose value is nil stays at its zero value. The HTTPConnection field takes
// conn, or the request when conn is nil.
type injectValues struct {
	request  *Request
	conn     HTTPConnection
	ws       *WebSocket
	response *responses.Response
	bg       *responses.BackgroundTasks
	scopes   di.SecurityScopes
}

// inject sets the injected fields of root (FastAPI: the request, websocket,
// http_connection, background_tasks, response and security_scopes parameters of
// solve_dependencies).
func (d *dependant) inject(root reflect.Value, v *injectValues) {
	for _, in := range d.injects {
		dst := in.of(root)
		switch in.kind {
		case reflectx.InjectRequest:
			if v.request != nil {
				dst.Set(reflect.ValueOf(v.request))
			}
		case reflectx.InjectWebSocket:
			if v.ws != nil {
				dst.Set(reflect.ValueOf(v.ws))
			}
		case reflectx.InjectHTTPConnection:
			switch {
			case v.conn != nil:
				dst.Set(reflect.ValueOf(v.conn))
			case v.ws != nil:
				dst.Set(reflect.ValueOf(HTTPConnection(v.ws)))
			case v.request != nil:
				dst.Set(reflect.ValueOf(HTTPConnection(v.request)))
			}
		case reflectx.InjectResponse:
			if v.response != nil {
				dst.Set(reflect.ValueOf(v.response))
			}
		case reflectx.InjectBackgroundTasks:
			if v.bg != nil {
				dst.Set(reflect.ValueOf(v.bg))
			}
		case reflectx.InjectSecurityScopes:
			dst.Set(reflect.ValueOf(v.scopes))
		}
	}
}
