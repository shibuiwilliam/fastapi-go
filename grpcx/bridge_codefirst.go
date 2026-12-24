package grpcx

import (
	"context"
	"fmt"
	"reflect"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/core"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The dependency engine of the code-first methods (docs/design/grpc.md §9.2.3 and §9.7). Like
// bridge.go, this file imports package core: the input structs of the methods are the entries
// of one core.ExtInputs that belongs to the App, App.Build compiles and checks them with the
// providers of the App, and a call that needs the engine makes a session (NewExtSession) in
// which SolveInto resolves the dependencies of the In struct that grpcx has filled in already.

// codeFirstBridge is the ExtInputs of one Server.
type codeFirstBridge struct {
	x *core.ExtInputs
}

// newCodeFirstBridge attaches the ExtInputs of a Server to app. entries lists the inputs after
// the BuildProtocol of the Build.
func newCodeFirstBridge(app *fastapi.App, entries func() ([]engineEntry, error)) *codeFirstBridge {
	b := &codeFirstBridge{}
	b.x = core.NewExtInputs(core.ExtSpec{
		Prepare: func() ([]core.ExtEntry, error) {
			es, err := entries()
			out := make([]core.ExtEntry, len(es))
			for i, e := range es {
				out[i] = core.ExtEntry{Label: e.label, In: e.in, Dependencies: e.deps, Parallel: e.parallel}
			}
			return out, err
		},
		Owned: ownedField,
		Check: checkEntry,
	})
	core.AttachExtInputs(app, b.x)
	return b
}

// session is the dependency session of one call (core.ExtSession, owned: grpcx ends it).
type session struct{ s *core.ExtSession }

// begin starts the session of one call; conn is the request of the call.
func (b *codeFirstBridge) begin(ctx context.Context, conn fastapi.HTTPConnection) (*session, error) {
	s, err := core.NewExtSession(ctx, conn, b.x, true)
	if err != nil {
		return nil, err
	}
	return &session{s}, nil
}

// solveInto resolves the dependencies of entry i for in (a pointer to the In struct, whose
// request message is filled in), after inputErrs, the validation errors of the message.
func (s *session) solveInto(ctx context.Context, i int, in reflect.Value, inputErrs []schema.ErrorDetail) ([]schema.ErrorDetail, error) {
	return s.s.SolveInto(ctx, i, in, inputErrs)
}

// endFunction runs the function scoped cleanups, before the response is written.
func (s *session) endFunction(err error) error { return s.s.EndFunction(err) }

// end runs the request scoped cleanups (on a goroutine that the App tracks).
func (s *session) end(err error) { s.s.End(err) }

// finish ends the session whatever state it is in; calls after an ending are ignored.
func (s *session) finish(err error) error { return s.s.Finish(err) }

// injectNames are the names that messages use for the injection types.
var injectNames = map[reflectx.InjectKind]string{
	reflectx.InjectRequest:         "*fastapi.Request",
	reflectx.InjectWebSocket:       "*fastapi.WebSocket",
	reflectx.InjectResponse:        "*fastapi.Response",
	reflectx.InjectBackgroundTasks: "*fastapi.BackgroundTasks",
}

// checkEntry is core.ExtSpec.Check: the rules of gRPC for an input struct and the providers it
// depends on (docs/design/grpc.md §9.4): no HTTP request, response, WebSocket or background
// tasks to inject (use fastapi.HTTPConnection), and no path, query, body, form or file
// parameter outside the request message. The fields with a pb tag are not in the graph (they are
// owned). The rules of the metadata tag are in metadata.go.
func checkEntry(e core.ExtEntry, g *depgraph.Graph) []error {
	var errs []error
	g.Walk(func(n *depgraph.Node) {
		d := n.Dep
		if d == nil {
			return
		}
		for _, in := range d.Injects {
			switch in.Kind {
			case reflectx.InjectRequest, reflectx.InjectWebSocket, reflectx.InjectResponse, reflectx.InjectBackgroundTasks:
				errs = append(errs, fmt.Errorf("%s: %s: %s is not available in gRPC; use fastapi.HTTPConnection (the call has no HTTP response of its own to fill in, and the request body is the gRPC stream)",
					e.Label, params.InjectDesc(d, in), injectNames[in.Kind]))
			}
		}
		var bad []*params.Param
		bad = append(bad, d.Path...)
		bad = append(bad, d.Query...)
		bad = append(bad, d.Body...)
		for _, p := range bad {
			hint := "write pb:\"N\" on the field to make it part of the request message, or pb:\"-\" to leave it to REST"
			if n != g.Root {
				hint = "a provider of a gRPC method may read header and cookie parameters (the metadata); the request message belongs to the In struct of the method"
			}
			errs = append(errs, fmt.Errorf("%s: %s: a path, query, body, form or file parameter is not available in gRPC: %s", e.Label, p.Desc, hint))
		}
	})
	return errs
}
