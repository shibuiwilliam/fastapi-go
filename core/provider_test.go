package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// Expectations come from docs/design/api.md §5 (D-030) and from the reference
// implementation:
//
//   - .ref/fastapi/fastapi/dependencies/utils.py: get_dependant,
//     get_sub_dependant, solve_dependencies (the dependency_overrides lookup
//     precedes the original function: "use_sub_dependant = ...overrides_provider
//     .dependency_overrides.get(original_call, original_call)")
//   - .ref/fastapi/tests/test_dependency_overrides.py
//
// FastAPI binds a dependency to a function, so a missing dependency cannot
// happen; the Go version binds to a type, and a type nothing provides is a
// definition error that Build reports together with every other one.

type (
	pvDB   struct{ name string }
	pvTx   struct{ db *pvDB }
	pvConf struct{ v string }
	// PvUser is exported so that PvAdmin can embed it.
	PvUser  struct{ Name string }
	PvAdmin struct{ PvUser }
	pvOut   struct {
		OK bool `json:"ok"`
	}
)

// Struct dependencies.
type (
	pvPage struct {
		Skip int `query:"skip" default:"0"`
	}
	pvAuth struct {
		DB *pvDB `depends:""`
	}
	pvPtrHook struct {
		Q string `query:"q" default:"x"`
	}
	pvValHook struct{}
	// pvPlain has no tags and no hooks: not a struct dependency.
	pvPlain  struct{ A int }
	pvBadTag struct {
		A int `query:"a" gt:"x"`
	}
	pvOnlyInj struct{ R *Request }
)

func (h *pvPtrHook) Resolve(context.Context) error           { return nil }
func (h *pvPtrHook) Cleanup(context.Context, error) error    { return nil }
func (pvValHook) Resolve(context.Context) error              { return nil }
func (u *PvUser) Resolve(context.Context) error              { return nil }
func (u *PvUser) Cleanup(_ context.Context, err error) error { return err }
func pvMakeDB(context.Context, struct{}) (*pvDB, error)      { return &pvDB{name: "made"}, nil }
func pvMakeDB2(context.Context, struct{}) (*pvDB, error)     { return &pvDB{name: "made2"}, nil }
func pvMakeUser(context.Context, struct{}) (PvUser, error)   { return PvUser{Name: "u"}, nil }
func pvMakeConf(context.Context, struct{}) (pvConf, error)   { return pvConf{"c"}, nil }
func pvMakeTxFor(context.Context, struct{}) (*pvTx, error)   { return &pvTx{}, nil }
func pvMakeTxCleanup(context.Context, struct{}) (*pvTx, di.Cleanup, error) {
	return &pvTx{}, func(context.Context, error) error { return nil }, nil
}

// Handlers (named functions: the route name is derived from the name).
type (
	pvListIn struct {
		DB *pvDB `depends:""`
		Tx *pvTx `depends:""`
	}
	pvOrderIn struct {
		Tx *pvTx `depends:""`
	}
	pvMeIn struct {
		Auth pvAuth `depends:""`
	}
	pvPageIn struct {
		Page pvPage `depends:""`
	}
	pvDBIn struct {
		DB *pvDB `depends:""`
	}
	pvTokenIn struct {
		Tok pvToken `security:"me"`
	}
	pvToken string
)

func pvList(context.Context, pvListIn) (pvOut, error)   { return pvOut{}, nil }
func pvOrder(context.Context, pvOrderIn) (pvOut, error) { return pvOut{}, nil }
func pvMe(context.Context, pvMeIn) (pvOut, error)       { return pvOut{}, nil }
func pvPaged(context.Context, pvPageIn) (pvOut, error)  { return pvOut{}, nil }
func pvDBHandler(context.Context, pvDBIn) (pvOut, error) {
	return pvOut{}, nil
}

type pvBadPathIn struct {
	X int `path:"nope"`
}

func pvBadPath(context.Context, pvBadPathIn) (pvOut, error)    { return pvOut{}, nil }
func pvTokenHandler(context.Context, pvTokenIn) (pvOut, error) { return pvOut{}, nil }

func pvTypeOf[T any]() reflect.Type { return reflect.TypeFor[T]() }

// pvBuildErrors returns the individual errors of a failed Build, or nil.
func pvBuildErrors(t *testing.T, a *App) []string {
	t.Helper()
	err := a.Build()
	if err == nil {
		return nil
	}
	var be *exceptions.BuildError
	if !errors.As(err, &be) {
		t.Fatalf("Build error is %T, want *BuildError", err)
	}
	out := make([]string, len(be.Errs))
	for i, e := range be.Errs {
		out[i] = e.Error()
	}
	return out
}

func pvCount(errs []string, sub string) (n int) {
	for _, e := range errs {
		if strings.Contains(e, sub) {
			n++
		}
	}
	return n
}

// ---- resolution order ------------------------------------------------------

func TestResolutionOrder(t *testing.T) {
	t.Parallel()
	dbT := pvTypeOf[*pvDB]()

	t.Run("nothing registered", func(t *testing.T) {
		t.Parallel()
		a := New()
		r := depgraph.ResolveType(&a.overrides, depgraph.ProviderChain{&a.router.providers}, dbT)
		if r.Kind != depgraph.ResNone {
			t.Fatalf("kind = %v, want none", r.Kind)
		}
	})

	t.Run("app provider", func(t *testing.T) {
		t.Parallel()
		a := New()
		Provide(a, pvMakeDB)
		r := depgraph.ResolveType(&a.overrides, depgraph.ProviderChain{&a.router.providers}, dbT)
		if r.Kind != depgraph.ResProvider || r.Prov == nil || r.Prov.Key != dbT {
			t.Fatalf("got %+v, want the app provider", r)
		}
	})

	t.Run("inner router before outer router before app", func(t *testing.T) {
		t.Parallel()
		a := New()
		outer, inner := NewRouter(), NewRouter()
		Provide(a, pvMakeDB)
		chain := depgraph.ProviderChain{&inner.providers, &outer.providers, &a.router.providers}

		if got := depgraph.ResolveType(&a.overrides, chain, dbT).Prov; got == nil || got.Owner != a.router {
			t.Fatalf("with the app only: owner = %v", got)
		}
		Provide(outer, pvMakeDB2)
		if got := depgraph.ResolveType(&a.overrides, chain, dbT).Prov; got == nil || got.Owner != outer {
			t.Fatalf("with the outer router: owner = %v", got)
		}
		Provide(inner, pvMakeDB)
		if got := depgraph.ResolveType(&a.overrides, chain, dbT).Prov; got == nil || got.Owner != inner {
			t.Fatalf("with the inner router: owner = %v", got)
		}
	})

	t.Run("a router chain does not see a sibling", func(t *testing.T) {
		t.Parallel()
		a := New()
		x, y := NewRouter(), NewRouter()
		Provide(x, pvMakeDB)
		chain := depgraph.ProviderChain{&y.providers, &a.router.providers}
		if r := depgraph.ResolveType(&a.overrides, chain, dbT); r.Kind != depgraph.ResNone {
			t.Fatalf("kind = %v, want none", r.Kind)
		}
	})

	t.Run("override before every provider", func(t *testing.T) {
		t.Parallel()
		a := New()
		inner := NewRouter()
		Provide(a, pvMakeDB)
		Provide(inner, pvMakeDB2)
		chain := depgraph.ProviderChain{&inner.providers, &a.router.providers}
		Override(a, pvMakeDB2)
		r := depgraph.ResolveType(&a.overrides, chain, dbT)
		if r.Kind != depgraph.ResOverride || r.Prov == nil || !r.Prov.Override {
			t.Fatalf("got %+v, want the override", r)
		}
		ClearOverride[*pvDB](a)
		if r := depgraph.ResolveType(&a.overrides, chain, dbT); r.Kind != depgraph.ResProvider || r.Prov.Owner != inner {
			t.Fatalf("after ClearOverride: %+v, want the inner router's provider", r)
		}
	})

	t.Run("ClearOverrides", func(t *testing.T) {
		t.Parallel()
		a := New()
		OverrideValue(a, &pvDB{name: "fake"})
		a.ClearOverrides()
		if r := depgraph.ResolveType(&a.overrides, depgraph.ProviderChain{&a.router.providers}, dbT); r.Kind != depgraph.ResNone {
			t.Fatalf("kind = %v, want none", r.Kind)
		}
	})

	t.Run("provider before struct dependency", func(t *testing.T) {
		t.Parallel()
		a := New()
		pageT := pvTypeOf[pvPage]()
		chain := depgraph.ProviderChain{&a.router.providers}
		if r := depgraph.ResolveType(&a.overrides, chain, pageT); r.Kind != depgraph.ResStruct || r.Dep == nil {
			t.Fatalf("got %+v, want a struct dependency", r)
		}
		ProvideValue(a, pvPage{Skip: 7})
		if r := depgraph.ResolveType(&a.overrides, chain, pageT); r.Kind != depgraph.ResProvider || r.Prov.Kind != depgraph.ProvValue {
			t.Fatalf("got %+v, want the registered value", r)
		}
		OverrideValue(a, pvPage{Skip: 9})
		if r := depgraph.ResolveType(&a.overrides, chain, pageT); r.Kind != depgraph.ResOverride {
			t.Fatalf("got %+v, want the override", r)
		}
	})
}

// ---- struct dependencies ---------------------------------------------------

func TestStructDependencyDetection(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		typ         reflect.Type
		kind        depgraph.ResKind
		wantResolve bool
		wantCleanup bool
	}{
		{"tagged value struct", pvTypeOf[pvPage](), depgraph.ResStruct, false, false},
		{"tagged pointer to struct", pvTypeOf[*pvPage](), depgraph.ResStruct, false, false},
		{"struct with a depends field", pvTypeOf[pvAuth](), depgraph.ResStruct, false, false},
		{"pointer-receiver Resolve and Cleanup", pvTypeOf[pvPtrHook](), depgraph.ResStruct, true, true},
		{"pointer to it", pvTypeOf[*pvPtrHook](), depgraph.ResStruct, true, true},
		{"value-receiver Resolve", pvTypeOf[pvValHook](), depgraph.ResStruct, true, false},
		{"hooks promoted from an embedded struct", pvTypeOf[PvAdmin](), depgraph.ResStruct, true, true},
		{"only an injected field", pvTypeOf[pvOnlyInj](), depgraph.ResStruct, false, false},
		{"plain struct", pvTypeOf[pvPlain](), depgraph.ResNone, false, false},
		{"scalar", pvTypeOf[string](), depgraph.ResNone, false, false},
		{"slice", pvTypeOf[[]pvPage](), depgraph.ResNone, false, false},
		{"interface", pvTypeOf[fmt.Stringer](), depgraph.ResNone, false, false},
		{"stdlib struct", pvTypeOf[http.Client](), depgraph.ResNone, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			r := depgraph.ResolveType(&a.overrides, depgraph.ProviderChain{&a.router.providers}, tc.typ)
			if r.Kind != tc.kind {
				t.Fatalf("kind = %v, want %v (err %v)", r.Kind, tc.kind, r.Err)
			}
			if r.Kind != depgraph.ResStruct {
				return
			}
			if r.Dep.HasResolve != tc.wantResolve || r.Dep.HasCleanup != tc.wantCleanup {
				t.Errorf("hasResolve=%v hasCleanup=%v, want %v %v", r.Dep.HasResolve, r.Dep.HasCleanup, tc.wantResolve, tc.wantCleanup)
			}
		})
	}
}

func TestNamedTypesAreDistinctKeys(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, pvMakeUser)
	chain := depgraph.ProviderChain{&a.router.providers}
	if r := depgraph.ResolveType(&a.overrides, chain, pvTypeOf[PvUser]()); r.Kind != depgraph.ResProvider {
		t.Fatalf("PvUser: kind %v", r.Kind)
	}
	// PvAdmin embeds PvUser but is another key: it is a struct dependency (it has
	// the embedded hooks), not the PvUser provider.
	if r := depgraph.ResolveType(&a.overrides, chain, pvTypeOf[PvAdmin]()); r.Kind != depgraph.ResStruct {
		t.Fatalf("PvAdmin: kind %v, want struct dependency", r.Kind)
	}
	// A pointer is another type too.
	if r := depgraph.ResolveType(&a.overrides, chain, pvTypeOf[*PvUser]()); r.Kind == depgraph.ResProvider {
		t.Fatal("*PvUser must not match the provider of PvUser")
	}
}

func TestStructDependencyWithBadTagIsReported(t *testing.T) {
	t.Parallel()
	a := New()
	r := depgraph.ResolveType(&a.overrides, depgraph.ProviderChain{&a.router.providers}, pvTypeOf[pvBadTag]())
	if r.Kind != depgraph.ResStruct || r.Err == nil || r.Dep != nil {
		t.Fatalf("got %+v, want a struct dependency with an analysis error", r)
	}
}

// ---- registration ----------------------------------------------------------

func TestProvideRecordsTheProvider(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, pvMakeDB)
	ProvideWithCleanup(a, pvMakeTxCleanup)
	ProvideValue(a, pvConf{"v"})

	tab := a.router.providers.Load()
	if len(tab.Errs) != 0 {
		t.Fatalf("errors: %v", tab.Errs)
	}
	db := tab.ByType[pvTypeOf[*pvDB]()]
	if db == nil || db.Kind != depgraph.ProvFunc || db.Cleanup || db.In != reflect.TypeFor[struct{}]() || db.Dep == nil || db.Owner != a.router {
		t.Fatalf("db provider: %+v", db)
	}
	if db.Name != "pvMakeDB" {
		t.Errorf("name = %q", db.Name)
	}
	tx := tab.ByType[pvTypeOf[*pvTx]()]
	if tx == nil || !tx.Cleanup {
		t.Fatalf("tx provider: %+v", tx)
	}
	cf := tab.ByType[pvTypeOf[pvConf]()]
	if cf == nil || cf.Kind != depgraph.ProvValue || cf.Value != (pvConf{"v"}) {
		t.Fatalf("conf provider: %+v", cf)
	}
	if got := len(tab.Order); got != 3 {
		t.Errorf("registration order has %d entries, want 3", got)
	}
}

func TestProviderCallAndCleanup(t *testing.T) {
	t.Parallel()
	type in struct{ X int }
	var gotIn in
	var cleaned error
	a := New()
	ProvideWithCleanup(a, func(_ context.Context, i in) (*pvTx, di.Cleanup, error) {
		gotIn = i
		return &pvTx{}, func(_ context.Context, err error) error { cleaned = err; return nil }, nil
	})
	p := a.router.providers.Load().ByType[pvTypeOf[*pvTx]()]
	if p == nil {
		t.Fatal("not registered")
	}
	arg := p.NewIn()
	arg.(*in).X = 42
	v, cl, err := p.Call(context.Background(), arg)
	if err != nil || cl == nil {
		t.Fatalf("call: %v %v", cl, err)
	}
	if _, ok := v.(*pvTx); !ok || gotIn.X != 42 {
		t.Fatalf("call returned %T, saw In %+v", v, gotIn)
	}
	boom := errors.New("boom")
	_ = cl(context.Background(), boom)
	if cleaned != boom {
		t.Errorf("cleanup got %v", cleaned)
	}

	// A provider without Cleanup returns a nil Cleanup; an error propagates.
	e := errors.New("no")
	Provide(a, func(context.Context, struct{}) (pvConf, error) { return pvConf{}, e })
	p = a.router.providers.Load().ByType[pvTypeOf[pvConf]()]
	if _, cl, err := p.Call(context.Background(), p.NewIn()); cl != nil || !errors.Is(err, e) {
		t.Fatalf("call = %v, %v", cl, err)
	}
}

func TestProvideOptionsAreKept(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, pvMakeDB, di.ProvideScope(di.ScopeLifespan), di.Concurrent(true), di.ProvideMaxConcurrency(3))
	Provide(a, pvMakeConf)
	ProvideWithCleanup(a, pvMakeTxCleanup)
	ProvideWithCleanup(a, func(context.Context, struct{}) (PvUser, di.Cleanup, error) { return PvUser{}, nil, nil }, di.ProvideScope(di.ScopeFunction))
	tab := a.router.providers.Load()
	if len(tab.Errs) != 0 {
		t.Fatal(tab.Errs)
	}
	db := tab.ByType[pvTypeOf[*pvDB]()]
	if db.Cfg.Scope != di.ScopeLifespan || !db.Cfg.Concurrent || db.Cfg.MaxConcurrency != 3 {
		t.Errorf("db cfg = %+v", db.Cfg)
	}
	tests := []struct {
		typ  reflect.Type
		want di.Scope
	}{
		{pvTypeOf[*pvDB](), di.ScopeLifespan},
		{pvTypeOf[pvConf](), ""},               // no cleanup: unscoped
		{pvTypeOf[*pvTx](), di.ScopeRequest},   // cleanup: request
		{pvTypeOf[PvUser](), di.ScopeFunction}, // explicit
	}
	for _, tc := range tests {
		if got := tab.ByType[tc.typ].DefaultScope(); got != tc.want {
			t.Errorf("%v: default scope %q, want %q", tc.typ, got, tc.want)
		}
	}
}

func TestProvideValueSharesTheValue(t *testing.T) {
	t.Parallel()
	a := New()
	db := &pvDB{name: "shared"}
	ProvideValue(a, db)
	p := a.router.providers.Load().ByType[pvTypeOf[*pvDB]()]
	if p.Kind != depgraph.ProvValue || p.Value != any(db) {
		t.Fatalf("provider: %+v", p)
	}
	if p.DefaultScope() != "" {
		t.Errorf("a value is unscoped, got %q", p.DefaultScope())
	}
}

type pvScheme struct{ name string }

func (s pvScheme) Authenticate(context.Context, HTTPConnection) (pvToken, error) { return "t", nil }
func (s pvScheme) SecuritySchemeName() string                                    { return s.name }
func (s pvScheme) OpenAPISecurityScheme() SecuritySchemeObject {
	return &openapi.HTTPBase{Scheme: "bearer"}
}

func TestProvideSecurityKeepsTheMetadata(t *testing.T) {
	t.Parallel()
	a := New()
	ProvideSecurity(a, pvScheme{name: "Bearer"})
	tab := a.router.providers.Load()
	if len(tab.Errs) != 0 {
		t.Fatal(tab.Errs)
	}
	p := tab.ByType[pvTypeOf[pvToken]()]
	if p == nil || p.Kind != depgraph.ProvSecurity || p.Sec == nil {
		t.Fatalf("provider: %+v", p)
	}
	if h, _ := p.Sec.Object.(*openapi.HTTPBase); p.Sec.Name != "Bearer" || h == nil || h.Scheme != "bearer" {
		t.Errorf("metadata: %+v", p.Sec)
	}
	v, err := p.Sec.Authenticate(context.Background(), nil)
	if err != nil || v != any(pvToken("t")) {
		t.Errorf("authenticate = %v, %v", v, err)
	}
	// A route that depends on the token needs nothing else.
	Get(a, "/me", pvTokenHandler)
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("Build: %v", errs)
	}
}

func TestDuplicateRegistrationAtOneLevelIsABuildError(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, pvMakeDB)
	Provide(a, pvMakeDB2)
	ProvideValue(a, &pvDB{})
	errs := pvBuildErrors(t, a)
	if pvCount(errs, "more than once") != 2 {
		t.Fatalf("errors = %q, want two duplicate reports", errs)
	}
	for _, e := range errs {
		if !strings.Contains(e, "*fastapi.pvDB") {
			t.Errorf("%q does not name the type", e)
		}
	}
	// The first registration is kept.
	if p := a.router.providers.Load().ByType[pvTypeOf[*pvDB]()]; p == nil || p.Name != "pvMakeDB" {
		t.Errorf("kept provider: %+v", p)
	}

	// The same type on two levels is fine.
	b := New()
	r := NewRouter()
	Provide(b, pvMakeDB)
	Provide(r, pvMakeDB2)
	if errs := pvBuildErrors(t, b); errs != nil {
		t.Fatalf("Build: %q", errs)
	}
	if errs := r.providers.Load().Errs; len(errs) != 0 {
		t.Fatalf("router errors: %v", errs)
	}
}

func TestInvalidProviderDefinitions(t *testing.T) {
	t.Parallel()
	type notStructIn = int
	tests := []struct {
		name string
		reg  func(a *App)
		want string
	}{
		{"error type", func(a *App) {
			Provide(a, func(context.Context, struct{}) (error, error) { return nil, nil })
		}, "cannot provide error"},
		{"context type", func(a *App) {
			Provide(a, func(context.Context, struct{}) (context.Context, error) { return nil, nil })
		}, "cannot provide context.Context"},
		{"Cleanup type", func(a *App) {
			Provide(a, func(context.Context, struct{}) (di.Cleanup, error) { return nil, nil })
		}, "cannot provide fastapi.Cleanup"},
		{"injected type", func(a *App) {
			Provide(a, func(context.Context, struct{}) (*Request, error) { return nil, nil })
		}, "injected"},
		{"empty interface", func(a *App) {
			Provide(a, func(context.Context, struct{}) (any, error) { return nil, nil })
		}, "empty interface"},
		{"In is not a struct", func(a *App) {
			Provide(a, func(context.Context, notStructIn) (pvConf, error) { return pvConf{}, nil })
		}, "In type int must be a struct"},
		{"In is a pointer", func(a *App) {
			Provide(a, func(context.Context, *struct{}) (pvConf, error) { return pvConf{}, nil })
		}, "must be a struct"},
		{"bad tag in In", func(a *App) {
			Provide(a, func(context.Context, pvBadTag) (pvConf, error) { return pvConf{}, nil })
		}, "pvBadTag"},
		{"scope", func(a *App) { Provide(a, pvMakeConf, di.ProvideScope("forever")) }, `invalid scope "forever"`},
		{"max concurrency zero", func(a *App) { Provide(a, pvMakeConf, di.ProvideMaxConcurrency(0)) }, "ProvideMaxConcurrency must be at least 1"},
		{"max concurrency negative", func(a *App) { Provide(a, pvMakeConf, di.ProvideMaxConcurrency(-2)) }, "ProvideMaxConcurrency must be at least 1"},
		{"value of a forbidden type", func(a *App) { ProvideValue[error](a, errors.New("x")) }, "cannot provide"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.reg(a)
			errs := pvBuildErrors(t, a)
			if pvCount(errs, tc.want) == 0 {
				t.Fatalf("errors = %q, want one containing %q", errs, tc.want)
			}
		})
	}
}

func TestProvideMisuse(t *testing.T) {
	t.Parallel()
	mustPanic := func(name string, fn func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s did not panic", name)
			}
		}()
		fn()
	}
	mustPanic("nil Registrar", func() { Provide(nil, pvMakeDB) })
	mustPanic("nil function", func() { Provide[*pvDB, struct{}](New(), nil) })
	mustPanic("nil cleanup function", func() { ProvideWithCleanup[*pvDB, struct{}](New(), nil) })
	mustPanic("nil scheme", func() { ProvideSecurity[pvToken](New(), nil) })
	mustPanic("nil app override", func() { OverrideValue[*pvDB](nil, nil) })
	mustPanic("nil override function", func() { Override[*pvDB, struct{}](New(), nil) })
	mustPanic("override of a forbidden type", func() {
		Override(New(), func(context.Context, struct{}) (error, error) { return nil, nil })
	})
	mustPanic("override with a bad In", func() {
		Override(New(), func(context.Context, int) (pvConf, error) { return pvConf{}, nil })
	})
}

// ---- Build: missing providers ----------------------------------------------

func TestMissingProvidersAreReportedTogether(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/items", pvList)
	Post(a, "/orders", pvOrder)
	errs := pvBuildErrors(t, a)
	if errs == nil {
		t.Fatal("Build succeeded")
	}
	// One error per missing type, naming every requirer.
	if got := pvCount(errs, "no provider for type"); got != 2 {
		t.Fatalf("%d missing-provider errors, want 2: %q", got, errs)
	}
	var db, tx string
	for _, e := range errs {
		switch {
		case strings.Contains(e, "no provider for type *fastapi.pvDB"):
			db = e
		case strings.Contains(e, "no provider for type *fastapi.pvTx"):
			tx = e
		}
	}
	if db == "" || tx == "" {
		t.Fatalf("errors = %q", errs)
	}
	for _, want := range []string{"GET /items", "pvListIn.DB"} {
		if !strings.Contains(db, want) {
			t.Errorf("db error %q lacks %q", db, want)
		}
	}
	for _, want := range []string{"GET /items", "pvListIn.Tx", "POST /orders", "pvOrderIn.Tx"} {
		if !strings.Contains(tx, want) {
			t.Errorf("tx error %q lacks %q", tx, want)
		}
	}
	if !strings.Contains(db, "fastapi.Provide") {
		t.Errorf("the error does not say how to fix it: %q", db)
	}
}

func TestMissingProviderIsReportedWithOtherDefinitionErrors(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/items", pvBadPath) // a path tag without a placeholder
	Get(a, "/db", pvDBHandler)  // a missing provider
	errs := pvBuildErrors(t, a)
	if pvCount(errs, "no provider for type *fastapi.pvDB") != 1 || pvCount(errs, "placeholder") != 1 {
		t.Fatalf("errors = %q", errs)
	}
}

func TestProvidedTypesBuild(t *testing.T) {
	t.Parallel()
	a := New()
	Provide(a, pvMakeDB)
	ProvideWithCleanup(a, pvMakeTxCleanup)
	Get(a, "/items", pvList)
	Post(a, "/orders", pvOrder)
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("Build: %q", errs)
	}
}

func TestMissingProviderBehindStructDependency(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/me", pvMe)
	errs := pvBuildErrors(t, a)
	if len(errs) != 1 || !strings.Contains(errs[0], "no provider for type *fastapi.pvDB") ||
		!strings.Contains(errs[0], "GET /me") || !strings.Contains(errs[0], "pvAuth.DB") {
		t.Fatalf("errors = %q", errs)
	}
	Provide(a, pvMakeDB)
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("after Provide: %q", errs)
	}
}

func TestMissingProviderBehindProvider(t *testing.T) {
	t.Parallel()
	a := New()
	type txIn struct {
		DB *pvDB `depends:""`
	}
	Provide(a, func(context.Context, txIn) (*pvTx, error) { return &pvTx{}, nil })
	Get(a, "/orders", pvOrder)
	errs := pvBuildErrors(t, a)
	if len(errs) != 1 || !strings.Contains(errs[0], "no provider for type *fastapi.pvDB") ||
		!strings.Contains(errs[0], "GET /orders") ||
		!strings.Contains(errs[0], "txIn.DB") {
		t.Fatalf("errors = %q", errs)
	}
}

func TestStructDependencyWithoutProvidersNeedsNone(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/page", pvPaged)
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("Build: %q", errs)
	}
}

func TestSideEffectDependenciesAreChecked(t *testing.T) {
	t.Parallel()
	a := New(Dependencies(di.Dep[*pvDB]()))
	Get(a, "/page", pvPaged)
	errs := pvBuildErrors(t, a)
	if len(errs) != 1 || !strings.Contains(errs[0], "no provider for type *fastapi.pvDB") ||
		!strings.Contains(errs[0], "Dependencies") {
		t.Fatalf("errors = %q", errs)
	}
	ProvideValue(a, &pvDB{})
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("after ProvideValue: %q", errs)
	}
}

func TestOverrideSatisfiesAtBuildTime(t *testing.T) {
	t.Parallel()
	a := New()
	OverrideValue(a, &pvDB{})
	Get(a, "/db", pvDBHandler)
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("Build: %q", errs)
	}
}

func TestMissingProviderOnWebhookRoute(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a.Webhooks(), "new-thing", pvDBHandler)
	errs := pvBuildErrors(t, a)
	if pvCount(errs, "no provider for type *fastapi.pvDB") != 1 {
		t.Fatalf("errors = %q", errs)
	}
	// A webhook route sees the App's providers.
	Provide(a, pvMakeDB)
	if errs := pvBuildErrors(t, a); errs != nil {
		t.Fatalf("after Provide: %q", errs)
	}
}

func TestProviderAddedAfterBuildInvalidates(t *testing.T) {
	t.Parallel()
	a := New()
	Get(a, "/db", pvDBHandler)
	if a.Build() == nil {
		t.Fatal("expected a missing provider error")
	}
	Provide(a, pvMakeDB)
	if err := a.Build(); err != nil {
		t.Fatalf("Build after Provide: %v", err)
	}
	// And the other way round: a duplicate registered later is reported.
	Provide(a, pvMakeDB2)
	if err := a.Build(); err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("Build after the duplicate: %v", err)
	}
}

func TestProvideOnRouterInvalidatesTheApps(t *testing.T) {
	t.Parallel()
	a := New()
	r := a.router // the root router is the router of the App
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	before := a.built.Load()
	Provide(r, pvMakeDB)
	if a.built.Load() != nil || before == nil {
		t.Fatal("Provide on the App's router must invalidate the build")
	}
}

func TestChainOfARoute(t *testing.T) {
	t.Parallel()
	a := New()
	own := NewRouter()
	Get(a, "/x", pvDBHandler)
	e := a.router.snapshot()[0]
	if c := a.providerChainOf(e); len(c) != 1 || c[0] != &a.router.providers {
		t.Fatalf("route on the app: %v", c)
	}
	Get(own, "/y", pvDBHandler)
	e = own.snapshot()[0]
	c := a.providerChainOf(e)
	if len(c) != 2 || c[0] != &own.providers || c[1] != &a.router.providers {
		t.Fatalf("route on a router: %v", c)
	}
}

func TestChainOfAnIncludePath(t *testing.T) {
	t.Parallel()
	a := New()
	outer, inner := NewRouter(), NewRouter()
	// The walk's stack starts at the root router and ends at the router of the route.
	c := a.providerChainOfStack([]*APIRouter{a.router, outer, inner})
	want := depgraph.ProviderChain{&inner.providers, &outer.providers, &a.router.providers}
	if !slices.Equal(c, want) {
		t.Fatalf("chain = %v, want %v", c, want)
	}
	// Without the root in the stack, the App's registry is still last.
	c = a.providerChainOfStack([]*APIRouter{outer, inner})
	if !slices.Equal(c, want) {
		t.Fatalf("chain = %v, want %v", c, want)
	}
}

// ---- overrides --------------------------------------------------------------

func TestOverrideStoreGeneration(t *testing.T) {
	t.Parallel()
	a := New()
	g0 := a.overrides.Generation()
	Override(a, pvMakeDB)
	g1 := a.overrides.Generation()
	OverrideWithCleanup(a, pvMakeTxCleanup)
	g2 := a.overrides.Generation()
	OverrideValue(a, pvConf{})
	g3 := a.overrides.Generation()
	ClearOverride[pvConf](a)
	g4 := a.overrides.Generation()
	a.ClearOverrides()
	g5 := a.overrides.Generation()
	gens := []uint64{g0, g1, g2, g3, g4, g5}
	for i := 1; i < len(gens); i++ {
		if gens[i] <= gens[i-1] {
			t.Fatalf("generations %v must strictly increase", gens)
		}
	}
	if a.overrides.Len() != 0 {
		t.Errorf("%d overrides left", a.overrides.Len())
	}
}

func TestOverrideKinds(t *testing.T) {
	t.Parallel()
	a := New()
	Override(a, pvMakeDB)
	OverrideWithCleanup(a, pvMakeTxCleanup)
	OverrideValue(a, pvConf{"fake"})
	chain := depgraph.ProviderChain{&a.router.providers}
	for _, tc := range []struct {
		typ     reflect.Type
		kind    depgraph.ProviderKind
		cleanup bool
	}{
		{pvTypeOf[*pvDB](), depgraph.ProvFunc, false},
		{pvTypeOf[*pvTx](), depgraph.ProvFunc, true},
		{pvTypeOf[pvConf](), depgraph.ProvValue, false},
	} {
		r := depgraph.ResolveType(&a.overrides, chain, tc.typ)
		if r.Kind != depgraph.ResOverride || r.Prov.Kind != tc.kind || r.Prov.Cleanup != tc.cleanup || !r.Prov.Override {
			t.Errorf("%v: %+v", tc.typ, r)
		}
	}
	// Overrides are not Build errors, and they do not invalidate the build.
	if err := a.Build(); err != nil {
		t.Fatal(err)
	}
	b := a.built.Load()
	OverrideValue(a, pvConf{"other"})
	if a.built.Load() != b {
		t.Error("an override must not invalidate the build (it takes effect for the next request)")
	}
}

func TestConcurrentRegistrationAndLookup(t *testing.T) {
	t.Parallel()
	a := New()
	r := NewRouter()
	chain := depgraph.ProviderChain{&r.providers, &a.router.providers}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range 50 {
				switch (i + j) % 4 {
				case 0:
					OverrideValue(a, &pvDB{})
				case 1:
					ClearOverride[*pvDB](a)
				case 2:
					_ = depgraph.ResolveType(&a.overrides, chain, pvTypeOf[*pvDB]())
				default:
					_ = a.Build()
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		Provide(r, pvMakeDB)
		ProvideValue(a, pvConf{})
		Provide(a, pvMakeTxFor)
	}()
	wg.Wait()
	if r.providers.Load().ByType[pvTypeOf[*pvDB]()] == nil {
		t.Error("router provider lost")
	}
	if a.router.providers.Load().ByType[pvTypeOf[*pvTx]()] == nil || a.router.providers.Load().ByType[pvTypeOf[pvConf]()] == nil {
		t.Error("app provider lost")
	}
}

// ---- the error report ---------------------------------------------------------

// maxRequirersShown is the cap of the routes named in one dependency error
// (internal/depgraph).
const maxRequirersShown = 5

func TestMissingProviderRequirersAreCapped(t *testing.T) {
	t.Parallel()
	a := New()
	for i := range 7 {
		Get(a, fmt.Sprintf("/r%d", i), pvDBHandler)
	}
	errs := pvBuildErrors(t, a)
	if len(errs) != 1 {
		t.Fatalf("errors = %q, want one", errs)
	}
	e := errs[0]
	if got := strings.Count(e, "GET /r"); got != maxRequirersShown {
		t.Errorf("%d requirers shown, want %d: %s", got, maxRequirersShown, e)
	}
	if !strings.Contains(e, "... and 2 more") {
		t.Errorf("no \"... and 2 more\" line: %s", e)
	}
	// Under the cap there is no such line.
	b := New()
	for i := range maxRequirersShown {
		Get(b, fmt.Sprintf("/r%d", i), pvDBHandler)
	}
	if e := pvBuildErrors(t, b); len(e) != 1 || strings.Contains(e[0], "more") {
		t.Errorf("errors = %q", e)
	}
}

type (
	pvStore interface{ Get() string }
	pvPG    struct{}
	pvTok2  string

	pvDBValIn struct {
		D pvDB `depends:""`
	}
	pvDBPtrIn struct {
		D *pvDB `depends:""`
	}
	pvStoreIn struct {
		S pvStore `depends:""`
	}
	pvPGIn struct {
		S *pvPG `depends:""`
	}
	pvTok2In struct {
		T pvTok2 `depends:""`
	}
	pvConfValIn struct {
		C pvConf `depends:""`
	}
)

func (*pvPG) Get() string { return "pg" }

func pvDBValH(context.Context, pvDBValIn) (pvOut, error)     { return pvOut{}, nil }
func pvDBPtrH(context.Context, pvDBPtrIn) (pvOut, error)     { return pvOut{}, nil }
func pvStoreH(context.Context, pvStoreIn) (pvOut, error)     { return pvOut{}, nil }
func pvPGH(context.Context, pvPGIn) (pvOut, error)           { return pvOut{}, nil }
func pvTok2H(context.Context, pvTok2In) (pvOut, error)       { return pvOut{}, nil }
func pvConfValH(context.Context, pvConfValIn) (pvOut, error) { return pvOut{}, nil }

func TestMissingProviderHintsAtNearTypes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		register func(a *App)
		route    func(a *App)
		want     string // "" means no hint
	}{
		{"value needed, pointer registered",
			func(a *App) { Provide(a, pvMakeDB) },
			func(a *App) { Get(a, "/x", pvDBValH) },
			"did you mean *fastapi.pvDB? (registered: *fastapi.pvDB"},
		{"pointer needed, value registered",
			func(a *App) { ProvideValue(a, pvDB{}) },
			func(a *App) { Get(a, "/x", pvDBPtrH) },
			"did you mean fastapi.pvDB? (registered: fastapi.pvDB"},
		{"interface needed, implementation registered",
			func(a *App) { ProvideValue(a, &pvPG{}) },
			func(a *App) { Get(a, "/x", pvStoreH) },
			"did you mean *fastapi.pvPG? (registered: *fastapi.pvPG"},
		{"implementation needed, interface registered",
			func(a *App) { ProvideValue[pvStore](a, &pvPG{}) },
			func(a *App) { Get(a, "/x", pvPGH) },
			"did you mean fastapi.pvStore? (registered: fastapi.pvStore"},
		{"named type with the same underlying type",
			func(a *App) { ProvideValue(a, pvToken("t")) },
			func(a *App) { Get(a, "/x", pvTok2H) },
			"did you mean fastapi.pvToken? (registered: fastapi.pvToken"},
		{"unrelated types",
			func(a *App) { ProvideValue(a, &pvDB{}) },
			func(a *App) { Get(a, "/x", pvConfValH) },
			""},
		{"nothing registered",
			func(a *App) {},
			func(a *App) { Get(a, "/x", pvDBPtrH) },
			""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := New()
			tc.register(a)
			tc.route(a)
			errs := pvBuildErrors(t, a)
			if len(errs) != 1 || !strings.Contains(errs[0], "no provider for type") {
				t.Fatalf("errors = %q", errs)
			}
			if tc.want == "" {
				if strings.Contains(errs[0], "did you mean") {
					t.Errorf("unexpected hint: %s", errs[0])
				}
				return
			}
			if !strings.Contains(errs[0], tc.want) {
				t.Errorf("error lacks %q: %s", tc.want, errs[0])
			}
		})
	}
}

type pvPtrScheme struct{}

func (*pvPtrScheme) Authenticate(context.Context, HTTPConnection) (pvToken, error) { return "", nil }
func (*pvPtrScheme) SecuritySchemeName() string                                    { return "x" }
func (*pvPtrScheme) OpenAPISecurityScheme() SecuritySchemeObject {
	return &openapi.HTTPBase{Scheme: "http"}
}

func TestProvideSecurityTypedNilIsABuildError(t *testing.T) {
	t.Parallel()
	a := New()
	var s *pvPtrScheme
	ProvideSecurity[pvToken](a, s) // must not call a method on the nil scheme
	errs := pvBuildErrors(t, a)
	if pvCount(errs, "nil *fastapi.pvPtrScheme") != 1 {
		t.Fatalf("errors = %q", errs)
	}
	// A non-nil pointer is fine.
	b := New()
	ProvideSecurity[pvToken](b, &pvPtrScheme{})
	if errs := pvBuildErrors(t, b); errs != nil {
		t.Fatalf("Build: %q", errs)
	}
}

func TestDuplicateMessageNamesTheLevel(t *testing.T) {
	t.Parallel()
	r := NewRouter()
	Provide(r, pvMakeDB)
	Provide(r, pvMakeDB2)
	msg := r.providers.Load().Errs[0].Error()
	if strings.Contains(msg, "same router") || !strings.Contains(msg, "a router without a prefix") {
		t.Errorf("message = %q", msg)
	}
	p := NewRouter(Prefix("/users"))
	Provide(p, pvMakeDB)
	Provide(p, pvMakeDB2)
	if msg := p.providers.Load().Errs[0].Error(); !strings.Contains(msg, `the router "/users"`) {
		t.Errorf("message = %q", msg)
	}
}
