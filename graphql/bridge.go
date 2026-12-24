package graphql

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync/atomic"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/core"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The bridge to the dependency engine of the REST routes (docs/design/graphql.md
// 8.5). This is the only file of package graphql, with the bridge_*.go files, that
// imports package core (depguard and core/ext_boundary_test.go enforce it): the
// rest of the package sees the DI session as a bridge value and an
// operationSession.
//
// The resolvers of a schema are the entries of one core.ExtInputs. App.Build asks
// for them (prepare), compiles the dependency graph of every resolver with the
// providers that the route (or the App) sees, and reports what is wrong, together
// with the errors of the routes. For one operation the transport starts a session
// (begin), the executor solves the input struct of each resolver in it (Solve), and
// the transport ends it.

// bridgeConfig is the configuration of one mount: what Mount (P10-08) passes down.
type bridgeConfig struct {
	// exec is the executor's configuration; Inputs, Presenter and MaskErrors are set
	// by the bridge.
	exec exec.Config
	// maskErrors is the MaskErrors option; nil means "mask unless the App is in debug
	// mode" (docs/design/graphql.md 8.4.8).
	maskErrors *bool
	// presenter is the WithErrorPresenter option.
	presenter ErrorPresenter
	// traceFields is the TraceFields option.
	traceFields bool
}

// bridge binds one Schema to the dependency engine of an App for one mount. It
// is a exec.Inputs.
type bridge struct {
	s   *Schema
	cfg bridgeConfig
	x   *core.ExtInputs
	// st is what prepare made; nil until the App was built.
	st atomic.Pointer[bridgeState]
}

// bridgeState is the result of prepare: the executor and the position of each
// resolver among the entries.
type bridgeState struct {
	eng   *exec.Engine
	index map[*resolverImpl]int
}

var _ exec.Inputs = (*bridge)(nil)

// newBridge returns the bridge of s. Nothing is built yet: the App that the
// bridge is attached to builds the schema when it is built (graphql.Mount is a
// registration, not a Build; docs/design/graphql.md 8.2.2).
func newBridge(s *Schema, cfg bridgeConfig) *bridge {
	b := &bridge{s: s, cfg: cfg}
	b.x = core.NewExtInputs(core.ExtSpec{
		Prepare:  b.prepare,
		RootArgs: true,
		Check:    checkEntry,
	})
	return b
}

// routeOption attaches the bridge to a route: the route serves the connections that
// sessions are made for, and App.Build checks the resolvers with the providers
// the route sees.
func (b *bridge) routeOption() fastapi.RouteOption { return core.WithExtInputs(b.x) }

// attach attaches the bridge to the App itself, without a route. Sessions for it
// must be owned.
func (b *bridge) attach(app *fastapi.App) { core.AttachExtInputs(app, b.x) }

// prepare is core.ExtSpec.Prepare: build the schema (type and SDL errors are Build
// errors of the App), make the executor, and list the resolvers as entries.
func (b *bridge) prepare() ([]core.ExtEntry, error) {
	// The resolvers are listed from the registrations, not from the built schema, so
	// that the dependency errors are reported together with the schema's.
	schemaErr := b.s.Build()
	var entries []core.ExtEntry
	index := map[*resolverImpl]int{}
	for _, r := range b.s.registered() {
		if r.impl.invalid { // Build reported what is wrong with its input
			continue
		}
		index[r.impl] = len(entries)
		entries = append(entries, core.ExtEntry{
			Label:        "graphql field " + r.label,
			In:           r.impl.in,
			Dependencies: r.impl.dependencies,
		})
	}
	if schemaErr != nil {
		return entries, schemaErr
	}
	cfg := b.cfg.exec
	cfg.Inputs = b
	cfg.Presenter = b.present
	cfg.MaskErrors = true // the presenter decides; see present
	eng, err := exec.New(b.s.model(), cfg)
	if err != nil {
		return entries, err
	}
	b.st.Store(&bridgeState{eng: eng, index: index})
	return entries, nil
}

// checkEntry is core.ExtSpec.Check: the rules of GraphQL for the providers an
// entry depends on (docs/design/graphql.md 8.2.6). The input struct of the entry
// itself was checked at its registration.
func checkEntry(_ core.ExtEntry, g *depgraph.Graph) []error {
	var errs []error
	g.Walk(func(n *depgraph.Node) {
		if n == g.Root || n.Dep == nil {
			return
		}
		d := n.Dep
		for _, in := range d.Injects {
			switch in.Kind {
			case reflectx.InjectRequest, reflectx.InjectWebSocket, reflectx.InjectResponse, reflectx.InjectBackgroundTasks:
				errs = append(errs, fmt.Errorf("%s: %s: %s is not available in GraphQL; use fastapi.HTTPConnection (an operation has no single HTTP request or response)",
					n.Desc, params.InjectDesc(d, in), injectNames[in.Kind]))
			}
		}
		for _, p := range d.Query {
			errs = append(errs, fmt.Errorf("%s: %s: a query parameter is not available in a provider of a GraphQL resolver (the arguments belong to the resolver's own input; a provider may read path, header and cookie parameters)", n.Desc, p.Desc))
		}
		for _, p := range d.Body {
			errs = append(errs, fmt.Errorf("%s: %s: a body, form or file parameter is not available in a provider of a GraphQL resolver (the arguments belong to the resolver's own input; a provider may read path, header and cookie parameters)", n.Desc, p.Desc))
		}
	})
	return errs
}

// engine returns the executor. It exists once the App was built.
func (b *bridge) engine() (*exec.Engine, error) {
	st := b.st.Load()
	if st == nil {
		return nil, errors.New("graphql: the schema is not built: build the App first (App.Build, or serve a request)")
	}
	return st.eng, nil
}

type sessionKey struct{}

// operationSession is the dependency session of one operation (core.ExtSession).
type operationSession struct{ s *core.ExtSession }

// EndFunction runs the function scoped cleanups with err and returns the error that a
// cleanup left in place of err. For an owned session, before the result is written.
func (o *operationSession) EndFunction(err error) error { return o.s.EndFunction(err) }

// End runs the request scoped cleanups of an owned session on a goroutine that the App
// tracks, once the result has been sent.
func (o *operationSession) End(err error) { o.s.End(err) }

// Finish ends both scopes on the calling goroutine. For a session that is not owned
// it only says that the operation is over: the route runs the cleanups as its own
// (the function scoped ones before the response is written, the request scoped
// ones after).
func (o *operationSession) Finish(err error) error { return o.s.Finish(err) }

// begin starts the session of one operation of conn, the connection of a route that has
// the bridge attached (or any request, when the bridge belongs to the App and own is
// true). The returned context carries the session: pass it to the executor. With own
// the caller ends the session (EndFunction, End or Finish).
func (b *bridge) begin(ctx context.Context, conn fastapi.HTTPConnection, own bool) (context.Context, *operationSession, error) {
	s, err := core.NewExtSession(ctx, conn, b.x, own)
	if err != nil {
		return ctx, nil, err
	}
	ctx = context.WithValue(ctx, sessionKey{}, s)
	if app := conn.App(); app != nil {
		ctx = withDebug(ctx, app.Debug())
	}
	// An observed request: the operation is traced (observe.go). An unobserved one pays
	// nothing for it.
	if t := newOpTracer(ctx, b.cfg.traceFields); t != nil {
		ctx = exec.WithTracer(ctx, t)
	}
	return ctx, &operationSession{s}, nil
}

// execute runs one operation of an HTTP request with a session that the route
// takes over (graphql.Mount's POST and GET). The cleanups run as the route's own.
func (b *bridge) execute(ctx context.Context, conn fastapi.HTTPConnection, req exec.Request) (*exec.Response, error) {
	eng, err := b.engine()
	if err != nil {
		return nil, err
	}
	ctx, sess, err := b.begin(ctx, conn, false)
	if err != nil {
		return nil, err
	}
	// The executor raises http.ErrAbortHandler again; the session is over either way.
	defer func() { _ = sess.Finish(nil) }()
	return eng.Execute(ctx, req), nil
}

// Solve implements exec.Inputs: it builds the input struct of the resolver of f
// in the session of the operation that ctx belongs to.
func (b *bridge) Solve(ctx context.Context, f *model.Field, bind func(in reflect.Value) []schema.ErrorDetail) (reflect.Value, []schema.ErrorDetail, error) {
	s, _ := ctx.Value(sessionKey{}).(*core.ExtSession)
	st := b.st.Load()
	if s == nil || st == nil {
		return reflect.Value{}, nil, errors.New("graphql: no dependency session for this operation")
	}
	impl, _ := f.Impl.(*resolverImpl)
	i, ok := st.index[impl]
	if !ok {
		return reflect.Value{}, nil, fmt.Errorf("graphql: field %s is not a resolver of this schema", f.Name)
	}
	return s.Solve(ctx, i, bind)
}
