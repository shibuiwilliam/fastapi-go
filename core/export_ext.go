package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The bridge for the extension packages graphql/ and grpcx/ (docs/design/graphql.md
// §8.5.2, docs/design/grpc.md §9.2.3, layout.md §2.4).
//
// An extension has input structs of its own (a GraphQL resolver's In, a gRPC method's In)
// that are solved with the dependency engine of the REST routes: the providers a router
// sees, Override, the per-operation cache, lifespan dependencies, max_concurrency and the
// cleanups. The engine is private to this package (the solver, the cleanup phase and the
// graph compile all read unexported state), so the extension reaches it through the
// identifiers below, which is why they are exported and marked //fastapi:internal: they are
// not part of the public API, the root package does not re-export them, and they may change
// at any time. The extension packages import this package only in one file each (the
// depguard rule "extension-bridge" in .golangci.yml, and TestExtensionsUseOnlyTheBridge).
//
// The flow:
//
//  1. The extension makes an ExtInputs (NewExtInputs) whose Prepare lists its input structs
//     (ExtEntry) and attaches it to the routes that serve it (WithExtInputs).
//  2. App.Build calls Prepare once per ExtInputs, compiles the dependency graph of every
//     entry for every route that has the ExtInputs, reports the definition errors of all of
//     them with the routes' own (one *BuildError), and lets ExtSpec.Check add the
//     extension's own rules. Startup also starts the lifespan dependencies that only an
//     entry needs.
//  3. For one operation the extension calls NewExtSession with the connection that the
//     route handler got, Solve for each input struct it needs (from any number of
//     goroutines), and Finish, or EndFunction and End, when the operation is over.

// ExtEntry is one input struct that an extension solves (a GraphQL resolver's In).
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type ExtEntry struct {
	// Label names the entry in Build errors ("graphql field Query.item"); the label of the
	// route that has the ExtInputs follows it in parentheses.
	Label string
	// In is the input struct type.
	In reflect.Type
	// Dependencies are the Dependencies(...) entries of this input struct alone, resolved
	// before its own fields (the route's own Dependencies are not used).
	Dependencies []di.Dependency
	// Parallel resolves the independent sibling dependencies of this input struct
	// concurrently (the ParallelDependencies option of a route: api.md §5.2.6). Without it
	// the edges of the input struct are resolved in order.
	Parallel bool
}

// ExtSpec says how the entries of an ExtInputs are produced and checked. The providers of the
// entries run in an [ExtSession], where a *Response and a *BackgroundTasks field are nil and
// the context is the operation's, the same for every Solve (see ExtSession).
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type ExtSpec struct {
	// Prepare returns the entries. Build calls it once per ExtInputs, in the first Build of
	// an App that has a route with the ExtInputs attached, and keeps the result: the
	// position of an entry is the index that Solve takes. An error is part of the
	// *BuildError of every App that has the ExtInputs.
	Prepare func() ([]ExtEntry, error)
	// RootArgs: the path, query, body, form and file parameters of an entry's own input
	// struct are arguments that the caller binds (the bindArgs of Solve). The binder skips
	// them (header and cookie parameters and injected values are still bound), they are
	// not route parameters, and the graph reads no body. The parameters of the providers
	// the entry depends on are bound as usual.
	RootArgs bool
	// Owned says which top-level fields of an entry's input struct the caller fills in itself
	// (gRPC: the fields of the request message, with a pb tag, and the ones read from the
	// metadata): the binder neither binds nor checks the path, query, header, cookie, body,
	// form and file parameters of such a field, whatever its source tag says, and Check sees
	// the graph without them. It is called once per top-level field, at Build. The injected
	// values and the depends / security fields of an owned field are still resolved. Nil
	// owns nothing. RootArgs and Owned are independent; GraphQL's RootArgs is the case where
	// every path, query, body, form and file parameter is the caller's.
	Owned func(f reflect.StructField) bool
	// Check reports the extension's own definition errors in the compiled graph of an
	// entry (GraphQL: injections and source tags that a provider may not have). It is
	// called once for every route that has the ExtInputs; an error that comes back with
	// the same text for several routes is reported once, naming the routes. The graph
	// must not be modified.
	Check func(e ExtEntry, g *depgraph.Graph) []error
}

// ExtInputs is the input structs of one extension, attached to the routes that serve it
// with [WithExtInputs]. It is created by [NewExtInputs] and is safe for concurrent use.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type ExtInputs struct {
	spec ExtSpec
	// app is the App that AttachExtInputs attached it to; nil for ExtInputs that only
	// routes have.
	app atomic.Pointer[App]
	// once guards prepare (ext_inputs.go): entries, deps and errs are what it made.
	once    sync.Once
	entries []ExtEntry
	// deps[i] is the analysis of entries[i].In, nil if that failed (errs says why).
	deps []*params.Dependant
	errs []error
	// exports are what AddExport added (export_cli.go).
	exports []exportFn
}

// NewExtInputs returns the ExtInputs of spec. It panics if spec.Prepare is nil.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func NewExtInputs(spec ExtSpec) *ExtInputs {
	if spec.Prepare == nil {
		panic("fastapi: NewExtInputs: ExtSpec.Prepare is nil")
	}
	return &ExtInputs{spec: spec}
}

// WithExtInputs attaches x to an API route or a WebSocket route: Build compiles and checks
// the entries of x for the route, and a session for a connection that the route serves
// (NewExtSession) solves them with the providers the route sees. It panics if x is nil. A
// raw route (AddRoute) does not accept it.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func WithExtInputs(x *ExtInputs) RouteOption {
	if x == nil {
		panic("fastapi: WithExtInputs: nil ExtInputs")
	}
	return routeOption(func(c *routeConfig) { c.ext = x })
}

// ExtSession is the solving of the entries of one ExtInputs for one operation of one
// connection: all the Solve calls of the operation share one dependency cache (a
// dependency that two entries need is resolved once), and the cleanups of what ran
// are kept until the operation ends. It is safe for concurrent use, except that the
// ending calls (EndFunction, End, Finish) must come after every Solve has returned.
//
// What a provider of a session gets differs from a route's in two ways. A *Response and a
// *BackgroundTasks field of a provider's input are nil: the operation has no sub-response to
// fill in and no tasks to run after it (the extension has its own response and its own
// way to run work afterwards). And the context of Solve is the operation's context, the same
// one for every Solve of the session: a dependency is resolved once, by the first Solve that
// wants it, and the cache cell keeps the values of that call's context (a value that a
// provider derived from it, a transaction bound to it) for the other Solves, so a Solve that
// passes a context with other values or another deadline gets the first one's in what it
// shares. Pass the operation's context (or one derived from it for cancellation only).
//
// A session that ends in none of the ways above is not lost: without own the request takes
// its cleanups over when the handler of the route returns, also by panic; with own the caller
// has to end it. A Solve that is still running when the session ends cleans up what it
// resolved at once and fails.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
type ExtSession struct {
	// plan, eg and the rest are set by newExtSession (ext_session.go).
	plan *extPlan
	eg   *extGraphs
	ctx  context.Context
	hr   *http.Request
	conn HTTPConnection
	req  params.Request
	inj  params.InjectValues
	life *lifespanValues
	pc   *parCache
	own  bool

	mu       sync.Mutex
	cleanups []pendingCleanup
	holds    []*depgraph.Semaphore
	// signal is closed (and made again when needed) when holds grows: see waitUnit.
	signal chan struct{}
	// fnDone: the function scoped cleanups ran; endDone: the request scoped ones were started;
	// finished: Finish, or without own any ending call, ended the session; reclaimed: the
	// request took the cleanups of a session that is not owned (reclaim).
	fnDone, endDone, finished, reclaimed bool
}

// NewExtSession starts solving the entries of x for one operation of conn. conn is the
// *Request or *WebSocket of the route that is serving: the route must have x attached
// ([WithExtInputs]) and the App must be built (a request being served is enough). Or x is
// attached to the App ([AttachExtInputs]) and conn is any request, also one that no route
// serves (a protocol of [ExtProtocol]): then the session needs own, and a *Request whose
// context has no connection information of the App (a request made from the metadata of a
// dedicated port) is replaced in the session by a copy that has it (the caller's request is
// not changed); the App is built if it was not. ctx is the operation's context; the cleanups
// get its values without its cancellation.
//
// With own the caller ends the session (EndFunction, End or Finish). Without own the
// session is registered with the request and its cleanups run as the route's own
// dependencies do (function scope before the response is written, request scope after),
// whatever the handler does: Finish, EndFunction and End only say that the operation is
// over, and a handler that panics or returns without them has its session ended by the
// request. NewExtSession must then be called before the handler returns (it fails after),
// and the ending calls too (they report an error, or log it for End, after). A WebSocket
// connection requires own.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func NewExtSession(ctx context.Context, conn HTTPConnection, x *ExtInputs, own bool) (*ExtSession, error) {
	return newExtSession(ctx, conn, x, own)
}

// Solve builds the input struct of entry i of the ExtInputs: the entry's Dependencies and
// the depends / security fields in order (each resolved with the session's cache), then its
// header and cookie parameters and its injected values, then, if bindArgs is not nil,
// bindArgs on the input (an addressable struct value) for the arguments the caller binds.
// The order of errs is that of a REST route's 422: the dependencies first (the deepest
// first), then the entry's own header and cookie parameters, then what bindArgs reports.
// in is valid whenever the entry could be analysed, also when errs is not empty; it is
// meaningful only without errs.
//
// A dependency whose subtree has validation errors does not run, but the others do, as in
// a route; a failing dependency is the error err, which stops this Solve (the other
// Solves of the session are not affected). Solve may be called from many goroutines. ctx is
// the operation's context, the same for every Solve (see ExtSession). A Solve that waits for a
// dependency another Solve is running stops waiting when its ctx is done. A Solve of a session
// that has ended, or that ends while it runs, returns an error (the cleanups of what it
// resolved have run).
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func (s *ExtSession) Solve(ctx context.Context, i int, bindArgs func(in reflect.Value) []schema.ErrorDetail) (in reflect.Value, errs []schema.ErrorDetail, err error) {
	return s.solve(ctx, i, bindArgs)
}

// SolveInto is Solve for an input struct that the caller made and filled in: in is a
// pointer to the entry's input struct (a gRPC request message that the caller decoded
// before its own interceptors ran) and the fields of it that the engine does not own
// (ExtSpec.Owned) keep their values. The engine sets the depends / security fields, the
// header and cookie parameters that are not owned, and the injected values. inputErrs are
// the caller's validation errors of the input (the message), and they come last: the order
// of errs is that of Solve, the dependencies first (the deepest first), then the entry's own
// header and cookie parameters, then inputErrs. A dependency runs when its own subtree has no
// validation error, whatever inputErrs say, as in a route. The rules of Solve apply to the
// rest (concurrency, the context, a failing dependency is the error err, a session that has
// ended). It returns an error if in is not a non-nil pointer to the entry's type.
//
// A Solve that returns an error leaves the cleanups of what ran with the session: the caller
// ends it all the same.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func (s *ExtSession) SolveInto(ctx context.Context, i int, in reflect.Value, inputErrs []schema.ErrorDetail) (errs []schema.ErrorDetail, err error) {
	return s.solveInto(ctx, i, in, inputErrs)
}

// EndFunction runs the function scoped cleanups of the session (last resolved first) with
// err, which is the error in flight, nil for success. It returns the error that a cleanup
// left in place of err, nil if none did. It is for an owned session, before the result is
// written; later calls are ignored. For a session without own it ends the session for the
// request to clean up, as Finish does.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func (s *ExtSession) EndFunction(err error) error { return s.endFunction(err) }

// End runs the request scoped cleanups of an owned session with err, on a goroutine that the
// App tracks (App.Shutdown waits for it), so that it can be called when the result has been
// sent and the client does not wait. A failure is reported like the failure of a
// request's cleanup after its response. If EndFunction was not called its work is done
// first. Later calls are ignored. For a session without own it ends the session for the
// request to clean up, as Finish does, and logs the error that Finish returns after the
// handler returned.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func (s *ExtSession) End(err error) { s.end(err) }

// Finish ends the session at once: the function scoped, then the request scoped cleanups
// (each last first) with err, on the calling goroutine. It returns the error that a cleanup
// left in place of err, nil if none did. Without own it ends the session for the request to
// clean up when the handler returns, and returns nil, except that it returns an error if the
// handler has returned already (the request has the cleanups and runs them). Later calls (of
// Finish, EndFunction or End) are ignored.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func (s *ExtSession) Finish(err error) error { return s.finish(err) }

// errExtNotAttached is returned by NewExtSession for a route without the ExtInputs.
var errExtNotAttached = errors.New("fastapi: NewExtSession: the ExtInputs are not attached to the route that serves this connection (register the route with WithExtInputs) nor to an App (AttachExtInputs)")

func extErrorf(format string, args ...any) error {
	return fmt.Errorf("fastapi: NewExtSession: "+format, args...)
}
