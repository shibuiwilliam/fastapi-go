package core_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/core"
	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/schema"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// The gRPC side of the extension bridge (P11-11; docs/design/grpc.md §9.2.3): a protocol
// that the App serves before its middleware (ExtProtocol), ExtInputs that belong to the App
// and not to a route, fields that the caller owns (ExtSpec.Owned), SolveInto, and sessions
// that live outside any route. The tests are written the way grpcx uses the bridge, from
// outside package core.

const pxGRPC = "application/grpc"

func pxIsGRPC(r *http.Request) bool {
	return strings.HasPrefix(r.Header.Get("Content-Type"), pxGRPC)
}

// pxProto is a protocol for the tests: it matches by Content-Type and serves with serve.
type pxProto struct {
	match func(*http.Request) bool
	serve func(http.ResponseWriter, *http.Request)
	build func(*core.App) error
	http2 bool

	builds atomic.Int32
}

func (p *pxProto) MatchRequest(r *http.Request) bool {
	if p.match == nil {
		return pxIsGRPC(r)
	}
	return p.match(r)
}

func (p *pxProto) ServeHTTP(w http.ResponseWriter, r *http.Request) { p.serve(w, r) }

func (p *pxProto) BuildProtocol(app *core.App) error {
	p.builds.Add(1)
	if p.build != nil {
		return p.build(app)
	}
	return nil
}

func (p *pxProto) RequiresHTTP2() bool { return p.http2 }

func pxPost(app http.Handler, path, ct string, hdr http.Header) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, nil)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	for k, v := range hdr {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

// --- (A) the protocol is served before the middleware -----------------------------------

func TestExtProtocolIsServedBeforeTheMiddleware(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	app := core.New()
	app.AddMiddleware(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			log.add("mw")
			w.Header().Set("X-MW", "1")
			next.ServeHTTP(w, r)
		})
	})
	core.Get(app, "/rest", func(context.Context, struct{}) (string, error) { return "rest", nil }, core.Name("rest"))
	core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{serve: func(w http.ResponseWriter, r *http.Request) {
			log.add("proto " + r.URL.Path)
			// The App's connection information is in the request.
			if core.NewRequest(r).App() != app {
				log.add("no-app")
			}
			w.Header().Set("Content-Type", pxGRPC)
			w.WriteHeader(200)
		}}
	})

	rec := pxPost(app, "/pkg.Svc/Do", pxGRPC+"+proto", nil)
	if rec.Code != 200 || rec.Header().Get("X-MW") != "" || log.all() != "proto /pkg.Svc/Do" {
		t.Errorf("gRPC: code %d, X-MW %q, log %q", rec.Code, rec.Header().Get("X-MW"), log.all())
	}
	// A request that no protocol matches is REST: the middleware runs, and a gRPC path
	// without the Content-Type is a 404 of the router.
	rec = pxPost(app, "/rest", "", nil)
	rec2 := pxPost(app, "/pkg.Svc/Do", "application/json", nil)
	if rec.Code != 405 && rec.Code != 200 {
		t.Errorf("REST: %d", rec.Code)
	}
	if rec2.Code != 404 || rec2.Header().Get("X-MW") != "1" {
		t.Errorf("non-gRPC to a gRPC path: %d, X-MW %q", rec2.Code, rec2.Header().Get("X-MW"))
	}
	if got := log.all(); got != "proto /pkg.Svc/Do,mw,mw" {
		t.Errorf("log = %q", got)
	}
}

// pxInstr records where the protocol is served relative to the telemetry layer.
type pxInstr struct {
	log *exLog
	// status is what the layer saw.
	status atomic.Int32
}

func (i *pxInstr) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		i.log.add("wrap-in")
		sw := &pxStatusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		i.status.Store(int32(sw.code))
		i.log.add("wrap-out")
	})
}
func (i *pxInstr) Startup(context.Context)  {}
func (i *pxInstr) Shutdown(context.Context) {}

type pxStatusWriter struct {
	http.ResponseWriter
	code int
}

func (w *pxStatusWriter) WriteHeader(c int) {
	w.code = c
	w.ResponseWriter.WriteHeader(c)
}

func TestExtProtocolIsInsideInstrumentationWrap(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	instr := &pxInstr{log: log}
	app := core.New(core.Telemetry(instr))
	core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{serve: func(w http.ResponseWriter, r *http.Request) {
			log.add("proto")
			w.WriteHeader(202)
		}}
	})
	pxPost(app, "/pkg.Svc/Do", pxGRPC, nil)
	if got := log.all(); got != "wrap-in,proto,wrap-out" || instr.status.Load() != 202 {
		t.Errorf("log = %q, status seen by the wrapper = %d", got, instr.status.Load())
	}
}

// The protocol sees the path without root_path, as the router does; the request that the
// App's own layers have is not changed.
func TestExtProtocolGetsThePathWithoutRootPath(t *testing.T) {
	t.Parallel()
	var got, orig string
	app := core.New()
	core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{serve: func(w http.ResponseWriter, r *http.Request) { got = r.URL.Path }}
	})
	for _, tt := range []struct{ root, path, want string }{
		{"", "/pkg.Svc/Do", "/pkg.Svc/Do"},
		{"/api", "/api/pkg.Svc/Do", "/pkg.Svc/Do"},
		{"/api", "/other/pkg.Svc/Do", "/other/pkg.Svc/Do"},
	} {
		req := httptest.NewRequest("POST", tt.path, nil)
		req.Header.Set("Content-Type", pxGRPC)
		orig = req.URL.Path
		if tt.root != "" {
			req = conninfo.With(req, &conninfo.Info{RootPath: tt.root})
		}
		got = ""
		app.ServeHTTP(httptest.NewRecorder(), req)
		if got != tt.want {
			t.Errorf("root %q path %q: the protocol got %q, want %q", tt.root, tt.path, got, tt.want)
		}
		if req.URL.Path != orig {
			t.Errorf("the caller's request was changed: %q", req.URL.Path)
		}
	}
}

func TestExtProtocolsInOrderOfAttachment(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	app := core.New()
	first := core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{serve: func(http.ResponseWriter, *http.Request) { log.add("first") }}
	})
	// The same type again returns the one that is attached; newP is not called.
	again := core.UseExtProtocol(app, func() *pxProto { t.Error("newP called for a type that is attached"); return nil })
	if again != first {
		t.Error("UseExtProtocol must return the attached protocol of the type")
	}
	core.UseExtProtocol(app, func() *pxSecond {
		return &pxSecond{pxProto{serve: func(http.ResponseWriter, *http.Request) { log.add("second") }}}
	})
	pxPost(app, "/x", pxGRPC, nil)
	if log.all() != "first" {
		t.Errorf("both match: the first attached wins, log = %q", log.all())
	}
}

type pxSecond struct{ pxProto }

func TestUseExtProtocolAfterBuild(t *testing.T) {
	t.Parallel()
	app := core.New()
	first := core.UseExtProtocol(app, func() *pxProto { return &pxProto{} })
	if err := app.Build(); err != nil {
		t.Fatal(err)
	}
	// What is attached can still be looked up; a new protocol cannot be added.
	if core.UseExtProtocol(app, func() *pxProto { return nil }) != first {
		t.Error("a protocol that is attached is returned after Build")
	}
	defer func() {
		if recover() == nil {
			t.Error("attaching a new protocol after Build must panic")
		}
	}()
	core.UseExtProtocol(app, func() *pxSecond { return &pxSecond{} })
}

// BuildProtocol runs at the start of Build, before the routes and the entries of the
// ExtInputs are compiled, and its error is part of the *BuildError with the others.
func TestExtProtocolBuild(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	app := core.New()
	proto := core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{build: func(a *core.App) error {
			if a != app {
				t.Error("BuildProtocol got another App")
			}
			log.add("build-protocol")
			return errors.New("the service is invalid")
		}}
	})
	core.AttachExtInputs(app, core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		log.add("prepare")
		return nil, nil
	}}))
	type needs struct {
		U pxUser `depends:""`
	}
	core.Get(app, "/g", func(context.Context, needs) (string, error) { return "", nil }, core.Name("g"))
	err := app.Build()
	if err == nil {
		t.Fatal("Build must fail")
	}
	msg := err.Error()
	for _, want := range []string{"the service is invalid", "no provider for type core_test.pxUser"} {
		if !strings.Contains(msg, want) {
			t.Errorf("the Build error lacks %q:\n%s", want, msg)
		}
	}
	if got := log.all(); got != "build-protocol,prepare" {
		t.Errorf("order = %q, want BuildProtocol before the entries are prepared", got)
	}
	if proto.builds.Load() != 1 {
		t.Errorf("BuildProtocol ran %d times", proto.builds.Load())
	}
	// A request to an app that failed to build is the 500 of the failed build, not the protocol.
	rec := pxPost(app, "/x", pxGRPC, nil)
	if rec.Code != 500 {
		t.Errorf("request to a failed app = %d", rec.Code)
	}
}

// --- (A) RequiresHTTP2 ------------------------------------------------------------------

var _ uvicorn.HTTP2Requirer = (*core.App)(nil)

func TestAppRequiresHTTP2(t *testing.T) {
	t.Parallel()
	app := core.New()
	if app.RequiresHTTP2() {
		t.Error("an App without a protocol does not require HTTP/2")
	}
	core.UseExtProtocol(app, func() *pxProto { return &pxProto{} })
	if app.RequiresHTTP2() {
		t.Error("a protocol that says false")
	}
	core.UseExtProtocol(app, func() *pxSecond { return &pxSecond{pxProto{http2: true}} })
	if !app.RequiresHTTP2() {
		t.Error("one protocol that requires HTTP/2 is enough")
	}
}

// uvicorn enables h2c on its own for an App that has such a protocol: a client that speaks
// HTTP/2 with prior knowledge is served as HTTP/2, and a client of HTTP/1.1 as before.
func TestUvicornServesH2CForAProtocolThatRequiresIt(t *testing.T) {
	t.Parallel()
	app := core.New()
	core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{http2: true, serve: func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, r.Proto)
		}}
	})
	core.Get(app, "/rest", func(context.Context, struct{}) (string, error) { return "rest", nil }, core.Name("rest"))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	srv := uvicorn.NewServer(app, uvicorn.Config{Listener: ln, LogWriter: io.Discard})
	go func() { done <- srv.Serve(ctx) }()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Error("the server did not stop")
		}
	}()
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := srv.WaitStarted(wctx); err != nil {
		t.Fatal(err)
	}

	var h2 http.Protocols
	h2.SetUnencryptedHTTP2(true)
	c2 := &http.Client{Transport: &http.Transport{Protocols: &h2}}
	defer c2.CloseIdleConnections()
	req, _ := http.NewRequest("POST", "http://"+ln.Addr().String()+"/pkg.Svc/Do", strings.NewReader(""))
	req.Header.Set("Content-Type", pxGRPC)
	resp, err := c2.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.ProtoMajor != 2 || string(body) != "HTTP/2.0" {
		t.Errorf("h2c: response proto %q, handler saw %q", resp.Proto, body)
	}

	resp, err = http.Get("http://" + ln.Addr().String() + "/rest")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.ProtoMajor != 1 || string(body) != `"rest"` {
		t.Errorf("HTTP/1.1: %s %s", resp.Proto, body)
	}
}

// --- (B) ExtInputs that belong to the App ------------------------------------------------

type (
	pxDB   struct{ id int }
	pxUser string
	pxTx   struct{ id int }

	// pxEntry is the input of a method: pb fields are the request message (the caller's),
	// metadata fields are filled by the caller, the rest is the engine's.
	pxEntry struct {
		DB   *pxDB  `depends:""`
		Tx   *pxTx  `depends:""`
		User pxUser `depends:""`
		Tag  string `header:"x-tag"`
		// ID is an argument of the message: no source tag, with a constraint.
		ID int `pb:"1" ge:"1"`
		// Meta is read from the metadata by the caller.
		Meta string `metadata:"x-meta"`
		// Q is a REST parameter that the caller owns when the method is served as gRPC.
		Q int `query:"q" pb:"2"`
		// Token is a REST header that gRPC ignores.
		Token string `header:"x-token" pb:"3"`
	}
)

func pxOwned(f reflect.StructField) bool {
	_, pb := f.Tag.Lookup("pb")
	_, md := f.Tag.Lookup("metadata")
	return pb || md
}

// pxWorld is an app with a database per request (closed after the response) and a
// transaction per function scope (closed before the response), and a user from a header.
type pxWorld struct {
	app    *core.App
	log    *exLog
	x      *core.ExtInputs
	opened atomic.Int32
	// checked collects what ExtSpec.Check saw.
	checked sync.Map
}

func newPxWorld(owned func(reflect.StructField) bool) *pxWorld {
	w := &pxWorld{app: core.New(), log: &exLog{}}
	core.ProvideWithCleanup(w.app, func(context.Context, struct{}) (*pxDB, di.Cleanup, error) {
		id := int(w.opened.Add(1))
		w.log.add(fmt.Sprintf("open%d", id))
		return &pxDB{id}, func(_ context.Context, err error) error {
			w.log.add(fmt.Sprintf("close%d(%v)", id, err))
			return nil
		}, nil
	}, di.ProvideScope(di.ScopeRequest))
	core.ProvideWithCleanup(w.app, func(_ context.Context, in struct {
		DB *pxDB `depends:""`
	}) (*pxTx, di.Cleanup, error) {
		w.log.add(fmt.Sprintf("tx%d", in.DB.id))
		return &pxTx{in.DB.id}, func(_ context.Context, err error) error {
			w.log.add(fmt.Sprintf("tx-close%d(%v)", in.DB.id, err))
			return nil
		}, nil
	}, di.ProvideScope(di.ScopeFunction))
	core.Provide(w.app, func(_ context.Context, in struct {
		DB   *pxDB  `depends:""`
		Name string `header:"x-user"`
	}) (pxUser, error) {
		return pxUser(fmt.Sprintf("%s#%d", in.Name, in.DB.id)), nil
	})
	w.x = core.NewExtInputs(core.ExtSpec{
		Prepare: func() ([]core.ExtEntry, error) {
			return []core.ExtEntry{{Label: "test method Svc/Do", In: reflect.TypeFor[pxEntry]()}}, nil
		},
		Owned: owned,
		Check: func(e core.ExtEntry, g *depgraph.Graph) []error {
			w.checked.Store(e.Label, g)
			return nil
		},
	})
	core.AttachExtInputs(w.app, w.x)
	return w
}

func pxHeaders(kv ...string) http.Header {
	h := http.Header{}
	for i := 0; i < len(kv); i += 2 {
		h.Set(kv[i], kv[i+1])
	}
	return h
}

// A session of ExtInputs that belong to the App, in a protocol that is served before the
// routes: it solves the dependencies of the REST engine (the providers of the App, Override,
// the cleanups in two stages), and the message fields stay as the caller left them.
func TestAppExtInputsSessionOutsideRoutes(t *testing.T) {
	t.Parallel()
	w := newPxWorld(pxOwned)
	var got pxEntry
	var gotErrs []schema.ErrorDetail
	core.UseExtProtocol(w.app, func() *pxProto {
		return &pxProto{serve: func(rw http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			s, err := core.NewExtSession(ctx, core.NewRequest(r), w.x, true)
			if err != nil {
				t.Errorf("NewExtSession: %v", err)
				return
			}
			in := reflect.New(reflect.TypeFor[pxEntry]())
			in.Elem().FieldByName("ID").SetInt(7)
			in.Elem().FieldByName("Meta").SetString("from-metadata")
			gotErrs, err = s.SolveInto(ctx, 0, in, nil)
			if err != nil {
				t.Errorf("SolveInto: %v", err)
			}
			got = in.Elem().Interface().(pxEntry)
			if err := s.EndFunction(nil); err != nil {
				t.Errorf("EndFunction: %v", err)
			}
			w.log.add("send")
			rw.WriteHeader(200)
			s.End(nil)
			w.log.add("returned")
		}}
	})

	rec := pxPost(w.app, "/pkg.Svc/Do", pxGRPC, pxHeaders("x-user", "ann", "x-tag", "t"))
	if rec.Code != 200 {
		t.Fatalf("= %d", rec.Code)
	}
	if err := w.app.WaitBackground(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(gotErrs) != 0 {
		t.Fatalf("errs = %+v", gotErrs)
	}
	if got.ID != 7 || got.Meta != "from-metadata" || got.Q != 0 || got.Token != "" {
		t.Errorf("the owned fields were touched: %+v", got)
	}
	if got.User != "ann#1" || got.Tag != "t" || got.DB == nil || got.Tx == nil || got.Tx.id != 1 {
		t.Errorf("the engine's fields: %+v", got)
	}
	// The function scoped cleanup runs before "send", the request scoped one after it (End
	// is asynchronous: it may run before "returned").
	if l := w.log.all(); !strings.HasPrefix(l, "open1,tx1,tx-close1(<nil>),send,") || !strings.Contains(l, "close1(<nil>)") {
		t.Errorf("log = %s", l)
	}

	// Override applies to the sessions of the App as to a route.
	core.OverrideValue[pxUser](w.app, "fake")
	pxPost(w.app, "/pkg.Svc/Do", pxGRPC, pxHeaders("x-user", "ann", "x-tag", "t"))
	if got.User != "fake" {
		t.Errorf("overridden: %q", got.User)
	}
	core.ClearOverride[pxUser](w.app)
	pxPost(w.app, "/pkg.Svc/Do", pxGRPC, pxHeaders("x-user", "bob", "x-tag", "t"))
	if got.User != "bob#3" {
		t.Errorf("cleared: %q", got.User)
	}
	_ = w.app.WaitBackground(context.Background())
}

// Owned fields are not bound and not reported, whatever their source tag says; the fields
// of the engine are. Without Owned the query parameter and the header are required.
func TestExtOwnedFieldsAreNotBound(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		owned func(reflect.StructField) bool
		want  string // the loc of each error
	}{
		{"owned", pxOwned, "[header x-tag]"},
		{"not owned", nil, "[query q] [header x-tag] [header x-token]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			w := newPxWorld(tt.owned)
			var errs []schema.ErrorDetail
			core.UseExtProtocol(w.app, func() *pxProto {
				return &pxProto{serve: func(rw http.ResponseWriter, r *http.Request) {
					ctx := r.Context()
					s, err := core.NewExtSession(ctx, core.NewRequest(r), w.x, true)
					if err != nil {
						t.Errorf("NewExtSession: %v", err)
						return
					}
					defer s.Finish(nil)
					in := reflect.New(reflect.TypeFor[pxEntry]())
					// RootArgs is off: the path, query and body parameters that are not owned are
					// bound from the request as in a route.
					errs, err = s.SolveInto(ctx, 0, in, nil)
					if err != nil {
						t.Errorf("SolveInto: %v", err)
					}
				}}
			})
			pxPost(w.app, "/pkg.Svc/Do", pxGRPC, pxHeaders("x-user", "ann"))
			var locs []string
			for _, e := range errs {
				locs = append(locs, fmt.Sprint(e.Loc))
			}
			if got := strings.Join(locs, " "); got != tt.want {
				t.Errorf("errors at %s, want %s", got, tt.want)
			}
			// Check sees the graph without the owned parameters.
			v, ok := w.checked.Load("test method Svc/Do")
			if !ok {
				t.Fatal("Check was not called for the entry of the App")
			}
			dep := v.(*depgraph.Graph).Root.Dep
			wantQ := 1
			if tt.owned != nil {
				wantQ = 0
			}
			if len(dep.Query) != wantQ {
				t.Errorf("Check sees %d query parameters at the root, want %d", len(dep.Query), wantQ)
			}
		})
	}
}

// The order of the errors of SolveInto is that of Solve: the dependencies first (the deepest
// first), the entry's own header and cookie parameters, then the errors of the caller.
func TestSolveIntoErrorOrder(t *testing.T) {
	t.Parallel()
	w := newPxWorld(pxOwned)
	var errs []schema.ErrorDetail
	var inErr error
	core.UseExtProtocol(w.app, func() *pxProto {
		return &pxProto{serve: func(rw http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			s, err := core.NewExtSession(ctx, core.NewRequest(r), w.x, true)
			if err != nil {
				t.Errorf("NewExtSession: %v", err)
				return
			}
			defer s.Finish(nil)
			caller := []schema.ErrorDetail{{Type: "int_parsing", Loc: schema.Loc{"body", "id"}, Msg: "bad"}}
			errs, inErr = s.SolveInto(ctx, 0, reflect.New(reflect.TypeFor[pxEntry]()), caller)
		}}
	})
	pxPost(w.app, "/pkg.Svc/Do", pxGRPC, nil) // no x-user (a dependency), no x-tag (the entry)
	if inErr != nil {
		t.Fatal(inErr)
	}
	var got []string
	for _, e := range errs {
		got = append(got, fmt.Sprint(e.Loc))
	}
	if want := "[header x-user] [header x-tag] [body id]"; strings.Join(got, " ") != want {
		t.Errorf("errors = %v, want %s", got, want)
	}
	_ = w.app.WaitBackground(context.Background())
}

func TestSolveIntoRejectsAWrongValue(t *testing.T) {
	t.Parallel()
	w := newPxWorld(pxOwned)
	var errs [3]error
	core.UseExtProtocol(w.app, func() *pxProto {
		return &pxProto{serve: func(rw http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			s, err := core.NewExtSession(ctx, core.NewRequest(r), w.x, true)
			if err != nil {
				t.Errorf("NewExtSession: %v", err)
				return
			}
			defer s.Finish(nil)
			_, errs[0] = s.SolveInto(ctx, 0, reflect.ValueOf(pxEntry{}), nil)          // not a pointer
			_, errs[1] = s.SolveInto(ctx, 0, reflect.ValueOf(&struct{ X int }{}), nil) // another type
			_, errs[2] = s.SolveInto(ctx, 3, reflect.New(reflect.TypeFor[pxEntry]()), nil)
		}}
	})
	pxPost(w.app, "/pkg.Svc/Do", pxGRPC, pxHeaders("x-user", "a", "x-tag", "t"))
	for i, err := range errs {
		if err == nil {
			t.Errorf("case %d: no error", i)
		}
	}
}

// A request without the connection information of the App (the dedicated port of grpcx: a
// *http.Request made from the metadata) gets it from the session.
func TestExtSessionWithoutConnectionInfo(t *testing.T) {
	t.Parallel()
	w := newPxWorld(pxOwned)
	type conn struct {
		C core.HTTPConnection
		U pxUser `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "conn", In: reflect.TypeFor[conn]()}}, nil
	}})
	core.AttachExtInputs(w.app, x)

	r := httptest.NewRequest("POST", "/pkg.Svc/Do", nil)
	r.Header.Set("x-user", "ann")
	if conninfo.Of(r) != nil {
		t.Fatal("the test request must not have connection information")
	}
	ctx := context.Background()
	s, err := core.NewExtSession(ctx, core.NewRequest(r), x, true)
	if err != nil {
		t.Fatal(err)
	}
	in, errs, err := s.Solve(ctx, 0, nil)
	if err != nil || len(errs) != 0 {
		t.Fatalf("Solve: %v %v", errs, err)
	}
	c := in.Interface().(conn)
	if c.C == nil || c.C.App() != w.app || c.U != "ann#1" {
		t.Errorf("conn %v, user %q", c.C, c.U)
	}
	if err := s.Finish(nil); err != nil {
		t.Fatal(err)
	}
	// The caller's request was not changed.
	if conninfo.Of(r) != nil {
		t.Error("NewExtSession must not change the caller's request")
	}
}

func TestNewExtSessionOfExtInputsThatAreNotAttached(t *testing.T) {
	t.Parallel()
	app := core.New()
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) { return nil, nil }})
	_, err := core.NewExtSession(context.Background(), core.NewRequest(httptest.NewRequest("GET", "/", nil)), x, true)
	if err == nil || !strings.Contains(err.Error(), "not attached") {
		t.Errorf("err = %v", err)
	}
	core.AttachExtInputs(app, x)
	core.AttachExtInputs(app, x) // the same App again is fine
	defer func() {
		if recover() == nil {
			t.Error("attaching to another App must panic")
		}
	}()
	core.AttachExtInputs(core.New(), x)
}

// A session without own needs a route to take its cleanups over.
func TestAppExtInputsSessionNeedsOwnOutsideRoutes(t *testing.T) {
	t.Parallel()
	w := newPxWorld(pxOwned)
	_, err := core.NewExtSession(context.Background(), core.NewRequest(httptest.NewRequest("GET", "/", nil)), w.x, false)
	if err == nil || !strings.Contains(err.Error(), "own") {
		t.Errorf("err = %v", err)
	}
}

// The entries of an ExtInputs that belong to the App are compiled with the App's providers
// at Build, and what is wrong is part of the same *BuildError: a missing provider, the
// extension's own Check, an input that is not a struct.
func TestAppExtInputsBuildErrors(t *testing.T) {
	t.Parallel()
	type missing struct {
		C *exConf `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{
		Prepare: func() ([]core.ExtEntry, error) {
			return []core.ExtEntry{
				{Label: "test method A/M", In: reflect.TypeFor[missing]()},
				{Label: "test method A/Checked", In: reflect.TypeFor[exEntryB]()},
			}, nil
		},
		Check: func(e core.ExtEntry, g *depgraph.Graph) []error {
			if e.Label == "test method A/Checked" {
				return []error{errors.New("gRPC forbids that")}
			}
			return nil
		},
	})
	app := core.New()
	core.Provide(app, func(context.Context, struct{}) (exUser, error) { return "u", nil })
	core.AttachExtInputs(app, x)
	err := app.Build()
	if err == nil {
		t.Fatal("Build must fail")
	}
	msg := err.Error()
	for _, want := range []string{
		"no provider for type *core_test.exConf",
		"test method A/M (the App)",
		"test method A/Checked (the App): gRPC forbids that",
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("the Build error lacks %q:\n%s", want, msg)
		}
	}
}

// App.Startup starts the lifespan dependencies that only an entry of the App's ExtInputs
// needs.
func TestAppExtInputsStartLifespanDependencies(t *testing.T) {
	t.Parallel()
	app := core.New()
	var started, stopped atomic.Int32
	core.ProvideWithCleanup(app, func(context.Context, struct{}) (*exConf, di.Cleanup, error) {
		started.Add(1)
		return &exConf{"cfg"}, func(context.Context, error) error { stopped.Add(1); return nil }, nil
	}, di.ProvideScope(di.ScopeLifespan))
	type conf struct {
		C *exConf `depends:""`
	}
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "conf", In: reflect.TypeFor[conf]()}}, nil
	}})
	core.AttachExtInputs(app, x)
	var seen []*exConf
	core.UseExtProtocol(app, func() *pxProto {
		return &pxProto{serve: func(rw http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			s, err := core.NewExtSession(ctx, core.NewRequest(r), x, true)
			if err != nil {
				t.Errorf("NewExtSession: %v", err)
				return
			}
			defer s.Finish(nil)
			c, _, err := s.Solve(ctx, 0, nil)
			if err != nil {
				t.Errorf("Solve: %v", err)
				return
			}
			seen = append(seen, c.Interface().(conf).C)
		}}
	})
	if err := app.Startup(context.Background()); err != nil {
		t.Fatal(err)
	}
	pxPost(app, "/m", pxGRPC, nil)
	pxPost(app, "/m", pxGRPC, nil)
	if started.Load() != 1 || len(seen) != 2 || seen[0] == nil || seen[0] != seen[1] {
		t.Errorf("started %d, seen %v", started.Load(), seen)
	}
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if stopped.Load() != 1 {
		t.Errorf("stopped %d", stopped.Load())
	}
}

// --- (D)(E) the two stages of the end and max_concurrency, outside any route -------------

type pxOne struct {
	DB *exDB `depends:""`
}

func pxLimitedApp(log *exLog, scope di.Scope) (*core.App, *core.ExtInputs) {
	a, _ := exDBApp(log, scope, 1, true, nil)
	x := core.NewExtInputs(core.ExtSpec{Prepare: func() ([]core.ExtEntry, error) {
		return []core.ExtEntry{{Label: "one", In: reflect.TypeFor[pxOne]()}}, nil
	}})
	core.AttachExtInputs(a, x)
	return a, x
}

// The unit of max_concurrency of a dependency with a function scoped cleanup comes back
// with EndFunction; one with a request scoped cleanup, with End. Meanwhile another session
// waits.
func TestAppExtSessionTwoStageEndReleasesUnits(t *testing.T) {
	t.Parallel()
	for _, scope := range []di.Scope{di.ScopeFunction, di.ScopeRequest} {
		t.Run(string(scope), func(t *testing.T) {
			t.Parallel()
			log := &exLog{}
			a, x := pxLimitedApp(log, scope)
			ctx := context.Background()
			newSession := func() *core.ExtSession {
				s, err := core.NewExtSession(ctx, core.NewRequest(httptest.NewRequest("POST", "/m", nil)), x, true)
				if err != nil {
					t.Fatal(err)
				}
				return s
			}
			tryFor := func(d time.Duration) error {
				s := newSession()
				short, cancel := context.WithTimeout(ctx, d)
				defer cancel()
				_, _, err := s.Solve(short, 0, nil)
				_ = s.Finish(err)
				return err
			}
			within(t, "two stages", func() {
				s1 := newSession()
				if _, _, err := s1.Solve(ctx, 0, nil); err != nil {
					t.Error(err)
					return
				}
				if err := tryFor(30 * time.Millisecond); err == nil {
					t.Error("the unit is held: a second session must wait")
				}
				if err := s1.EndFunction(nil); err != nil {
					t.Error(err)
				}
				if scope == di.ScopeFunction {
					if err := tryFor(time.Second); err != nil {
						t.Errorf("EndFunction must give the unit back: %v", err)
					}
				} else if err := tryFor(30 * time.Millisecond); err == nil {
					t.Error("a request scoped dependency keeps the unit past EndFunction")
				}
				s1.End(nil)
				if err := a.WaitBackground(ctx); err != nil {
					t.Error(err)
				}
				if err := tryFor(time.Second); err != nil {
					t.Errorf("End must give the unit back: %v", err)
				}
			})
			if l := log.all(); !strings.Contains(l, "close1(<nil>)") {
				t.Errorf("log = %s", l)
			}
		})
	}
}

// A protocol that panics or returns early between Solve and the ending calls, and that
// ends the session in a defer (its duty with own), gives the units back, with the error in
// flight to the cleanups.
func TestAppExtSessionEndedInADeferReleasesUnits(t *testing.T) {
	t.Parallel()
	log := &exLog{}
	a, x := pxLimitedApp(log, di.ScopeRequest)
	var served atomic.Int32
	core.UseExtProtocol(a, func() *pxProto {
		return &pxProto{serve: func(rw http.ResponseWriter, r *http.Request) {
			ctx := r.Context()
			n := served.Add(1)
			s, err := core.NewExtSession(ctx, core.NewRequest(r), x, true)
			if err != nil {
				t.Errorf("NewExtSession: %v", err)
				return
			}
			var inFlight error
			defer func() {
				if v := recover(); v != nil {
					inFlight = fmt.Errorf("panic: %v", v)
				}
				_ = s.Finish(inFlight)
			}()
			if _, _, err := s.Solve(ctx, 0, nil); err != nil {
				inFlight = err
				return
			}
			if n == 1 {
				panic("boom")
			}
			// n == 2: an early return with an error.
			inFlight = errors.New("early")
		}}
	})
	within(t, "defer", func() {
		for range 3 { // the unit is 1: a leak would block the second request
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			req := httptest.NewRequest("POST", "/m", nil).WithContext(ctx)
			req.Header.Set("Content-Type", pxGRPC)
			a.ServeHTTP(httptest.NewRecorder(), req)
			cancel()
		}
	})
	l := log.all()
	for _, want := range []string{"close1(panic: boom)", "close2(early)", "close3(early)"} {
		if !strings.Contains(l, want) {
			t.Errorf("log %q lacks %q", l, want)
		}
	}
}
