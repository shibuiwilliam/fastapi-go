package core

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// The provider registry (docs/design/api.md §5; FastAPI has no counterpart, it
// binds a dependency to the function itself).
//
// A provider is a compiled registration made by Provide, ProvideWithCleanup,
// ProvideValue, ProvideSecurity or Override. The key is the Go type T the
// provider supplies. Every router (and so every App, whose root router holds its
// providers) owns a providerSet, a copy-on-write table that the request path
// reads without a lock.
//
// What this file does not do: build the dependency graph and check scopes and
// cycles (graph.go), run providers and clean up (P3-03, P3-04).

// providerKind says how a provider produces its value.
type providerKind uint8

const (
	// provFunc calls a function (Provide, ProvideWithCleanup, Override).
	provFunc providerKind = iota + 1
	// provValue returns a fixed value (ProvideValue, OverrideValue).
	provValue
	// provSecurity authenticates with a security scheme (ProvideSecurity).
	provSecurity
)

func (k providerKind) String() string {
	switch k {
	case provFunc:
		return "func"
	case provValue:
		return "value"
	case provSecurity:
		return "security"
	}
	return fmt.Sprintf("providerKind(%d)", k)
}

// securityProvider is what a security provider keeps of its SecurityScheme.
type securityProvider struct {
	// scheme is the SecurityScheme[T] as registered.
	scheme any
	// name is SecuritySchemeName(), the key under components.securitySchemes.
	name string
	// object is OpenAPISecurityScheme(), taken when the scheme is registered.
	object SecuritySchemeObject
	// authenticate calls Authenticate with the value boxed.
	authenticate func(ctx context.Context, conn HTTPConnection) (any, error)
}

// provider is one registration. It is immutable once it is stored.
type provider struct {
	// key is T, the type the provider supplies.
	key  reflect.Type
	kind providerKind
	// name describes the registration in messages: the function name, "value" or
	// the security scheme name.
	name string
	cfg  di.ProvideConfig
	// override is set for a provider stored with Override*.
	override bool
	// owner is the router the provider is registered on; nil for an override.
	owner *APIRouter
	// where names owner in messages ("the App", `router "/users"`).
	where string

	// in is the In type of a function provider and dep its analysis. dep is nil
	// when the analysis failed (errs says why) or for the other kinds.
	in  reflect.Type
	dep *params.Dependant
	// cleanup: the function returns a Cleanup (ProvideWithCleanup), so the default
	// scope is request.
	cleanup bool
	// newIn returns a new *In. call runs the function; in must be a *In.
	newIn func() any
	call  func(ctx context.Context, in any) (any, di.Cleanup, error)

	// value is the value of a provValue provider.
	value any
	// sec is set for a provSecurity provider.
	sec *securityProvider

	// errs are the definition errors found at registration (reported by Build).
	errs []error
}

// defaultScope is the scope of the provider when the use site does not say
// (docs/design/api.md §5.2): the ProvideScope option, else request for a
// provider that returns a Cleanup, else "" (unscoped, FastAPI's computed scope).
func (p *provider) defaultScope() di.Scope {
	switch {
	case p.cfg.Scope != "":
		return p.cfg.Scope
	case p.cleanup:
		return di.ScopeRequest
	}
	return ""
}

// describe is the provider as messages show it: `provider for *sql.DB (openDB)`.
func (p *provider) describe() string {
	return fmt.Sprintf("provider for %s (%s)", reflectx.TypeString(p.key), p.name)
}

func (p *provider) failf(format string, args ...any) {
	p.errs = append(p.errs, fmt.Errorf("fastapi: %s: %s", p.describe(), fmt.Sprintf(format, args...)))
}

var (
	contextType = reflect.TypeFor[context.Context]()
	cleanupType = reflect.TypeFor[di.Cleanup]()
)

// forbiddenKey returns why T cannot be a dependency type, or "".
func forbiddenKey(t reflect.Type) string {
	switch {
	case t == errorType:
		return "an error is not a dependency (return it as the error result instead)"
	case t == contextType:
		return "the context is the first argument of every function, not a dependency"
	case t == cleanupType:
		return "a Cleanup is the teardown of a provider (use ProvideWithCleanup), not a dependency"
	case t.Kind() == reflect.Interface && t.NumMethod() == 0:
		return "an empty interface cannot identify a dependency: give the dependency a named type"
	}
	if k := reflectx.DefaultInject(t); k != reflectx.InjectNone {
		return fmt.Sprintf("%s is injected by the framework, by its type, into any input struct", k)
	}
	return ""
}

// checkKey records the error for a forbidden T.
func (p *provider) checkKey() {
	if why := forbiddenKey(p.key); why != "" {
		p.failf("cannot provide %s: %s", reflectx.TypeString(p.key), why)
	}
}

// applyOptions applies opts to p.cfg and records the invalid ones.
func (p *provider) applyOptions(opts []di.ProvideOption) {
	p.cfg = di.ProvideSettings(opts)
	switch p.cfg.Scope {
	case "", di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan:
	default:
		p.failf("invalid scope %q (want %q, %q or %q)", p.cfg.Scope, di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan)
	}
	if p.cfg.MaxConcurrencySet && p.cfg.MaxConcurrency < 1 {
		p.failf("MaxConcurrency must be at least 1, got %d", p.cfg.MaxConcurrency)
	}
}

// funcLabel names fn for messages.
func funcLabel(fn any) string {
	if info, err := reflectx.FuncOf(fn); err == nil && info.Name != "" && !info.Closure {
		return info.Name
	}
	return "a function literal"
}

// newFuncProvider compiles a function provider. fn is the function as the caller
// wrote it (for its name) and call the type-erasure-free form of it.
func newFuncProvider[In, T any](fn any, cleanup bool, call func(context.Context, In) (T, di.Cleanup, error), opts []di.ProvideOption) *provider {
	p := &provider{
		key:     reflect.TypeFor[T](),
		kind:    provFunc,
		name:    funcLabel(fn),
		in:      reflect.TypeFor[In](),
		cleanup: cleanup,
		newIn:   func() any { return new(In) },
		call: func(ctx context.Context, in any) (any, di.Cleanup, error) {
			v, cl, err := call(ctx, *in.(*In))
			return v, cl, err
		},
	}
	p.applyOptions(opts)
	p.checkKey()
	if p.in.Kind() != reflect.Struct {
		p.failf("the In type %s must be a struct (use struct{} for a provider without input)", reflectx.TypeString(p.in))
		return p
	}
	d, err := params.DependantOf(p.in)
	if err != nil {
		for _, e := range params.FlattenErrors(nil, err) {
			p.failf("In type %s: %v", params.TypeLabel(p.in), e)
		}
		return p
	}
	p.dep = d
	return p
}

// newValueProvider compiles a fixed-value provider.
func newValueProvider[T any](v T) *provider {
	p := &provider{key: reflect.TypeFor[T](), kind: provValue, name: "value", value: v}
	p.checkKey()
	return p
}

// newSecurityProvider compiles a security provider.
func newSecurityProvider[T any](s SecurityScheme[T], opts []di.ProvideOption) *provider {
	p := &provider{key: reflect.TypeFor[T](), kind: provSecurity, name: "a security scheme"}
	if isNilValue(s) {
		// A nil *MyScheme in the interface: calling its methods would panic.
		p.failf("the security scheme is a nil %s", reflectx.TypeString(reflect.TypeOf(s)))
		return p
	}
	p.name = s.SecuritySchemeName()
	p.sec = &securityProvider{
		scheme: s,
		name:   p.name,
		object: s.OpenAPISecurityScheme(),
		authenticate: func(ctx context.Context, conn HTTPConnection) (any, error) {
			v, err := s.Authenticate(ctx, conn)
			return v, err
		},
	}
	p.applyOptions(opts)
	p.checkKey()
	if p.name == "" {
		p.name = "a security scheme"
		p.failf("SecuritySchemeName must not be empty: it is the key under components.securitySchemes")
	}
	if p.sec.object == nil {
		p.failf("OpenAPISecurityScheme must not return nil")
	}
	return p
}

// isNilValue reports whether v is nil or holds a nil pointer, map, slice,
// function or channel.
func isNilValue(v any) bool {
	if v == nil {
		return true
	}
	switch rv := reflect.ValueOf(v); rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan, reflect.Interface:
		return rv.IsNil()
	}
	return false
}

// ---- the table of one router -------------------------------------------------

// providerSet is the providers registered on one router (or on the root router
// of an App). It is a copy-on-write table: add replaces it, load never blocks.
type providerSet struct {
	mu  sync.Mutex // serialises add
	tab atomic.Pointer[providerTable]
}

// providerTable is an immutable snapshot of a providerSet.
type providerTable struct {
	byType map[reflect.Type]*provider
	// order lists the providers in registration order, for deterministic errors.
	order []*provider
	// errs are the definition errors of the registrations, duplicates included.
	errs []error
}

var emptyProviderTable = &providerTable{}

// load returns the current table; it is never nil.
func (s *providerSet) load() *providerTable {
	if t := s.tab.Load(); t != nil {
		return t
	}
	return emptyProviderTable
}

// add registers p. A second registration of the same type is an error and the
// first one is kept, so the outcome does not depend on a map order.
func (s *providerSet) add(p *provider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.load()
	next := &providerTable{
		byType: make(map[reflect.Type]*provider, len(old.byType)+1),
		order:  slices.Grow(slices.Clone(old.order), 1),
		errs:   slices.Clone(old.errs),
	}
	maps.Copy(next.byType, old.byType)
	next.errs = append(next.errs, p.errs...)
	if prev := old.byType[p.key]; prev != nil {
		next.errs = append(next.errs, fmt.Errorf(
			"fastapi: type %s is provided more than once on %s: %s, then %s (the first registration is kept; give the dependencies distinct named types, or register the second one on an inner router)",
			reflectx.TypeString(p.key), p.where, prev.name, p.name))
	} else {
		next.byType[p.key] = p
		next.order = append(next.order, p)
	}
	s.tab.Store(next)
}

// providerChain is the registries a route sees, innermost first: the router that
// owns the route, its enclosing routers and, last, the App's own (docs/design/api.md
// §5.2). The chain of a route is fixed once the App is built.
//
// The chain of a route that is reached through include_router is assembled with
// the include path (from the include chain of P2-11, rr.routers); App.chainOfRoute
// is the one place that knows how.
type providerChain []*providerSet

// lookup returns the provider of t in the innermost registry that has one, or
// nil. It does not look at overrides or struct dependencies (see resolveType).
func (c providerChain) lookup(t reflect.Type) *provider {
	for _, s := range c {
		if p := s.load().byType[t]; p != nil {
			return p
		}
	}
	return nil
}

// addProvider stores p on the router of r and makes the App(s) that serve the
// router compile again.
func addProvider(r Registrar, p *provider) {
	rt, app := routerOf(r)
	p.owner = rt
	p.where = describeRouter(rt, app != nil)
	rt.providers.add(p)
	rt.notifySubscribers()
}

func describeRouter(rt *APIRouter, isApp bool) string {
	switch {
	case isApp:
		return "the App"
	case rt.cfg.group.prefix != "":
		return fmt.Sprintf("the router %q", rt.cfg.group.prefix)
	}
	return "a router without a prefix"
}

// setOverride stores p as the override of its type (Override, OverrideWithCleanup,
// OverrideValue). It panics when p has definition errors.
func (a *App) setOverride(p *provider) {
	if a == nil {
		panic("fastapi: Override: nil App")
	}
	if len(p.errs) > 0 {
		panic(fmt.Sprintf("fastapi: invalid override: %v", errors.Join(p.errs...)))
	}
	p.override = true
	p.where = "the overrides"
	a.overrides.set(p.key, p)
}

// ---- resolution --------------------------------------------------------------

// resKind says what a dependency type resolves to.
type resKind uint8

const (
	// resNone: nothing provides the type (a Build error when something needs it).
	resNone resKind = iota
	// resOverride: an Override of the type.
	resOverride
	// resProvider: a provider registered on a router or the App.
	resProvider
	// resStruct: the type is a struct dependency.
	resStruct
)

func (k resKind) String() string {
	switch k {
	case resNone:
		return "none"
	case resOverride:
		return "override"
	case resProvider:
		return "provider"
	case resStruct:
		return "struct"
	}
	return fmt.Sprintf("resKind(%d)", k)
}

// resolution is the outcome of resolveType.
type resolution struct {
	kind resKind
	// prov is the override or provider.
	prov *provider
	// dep is the analysis of a struct dependency; nil with err set when the
	// analysis failed.
	dep *params.Dependant
	err error
}

// resolveType finds what supplies a dependency of type t, in the order of
// docs/design/api.md §5.2:
//
//  1. the override of t;
//  2. the provider of t in chain, innermost first;
//  3. t itself, when it is a struct dependency (a struct or a pointer to one that
//     has tagged or injected fields, or implements ResolveHook or CleanupHook);
//  4. nothing: resNone.
//
// The types are compared exactly: *T and T are two keys, as are type A struct{ T }
// and T.
func resolveType(ov *overrideStore, chain providerChain, t reflect.Type) resolution {
	if ov != nil {
		if v, ok := ov.get(t); ok {
			return resolution{kind: resOverride, prov: v.(*provider)}
		}
	}
	if p := chain.lookup(t); p != nil {
		return resolution{kind: resProvider, prov: p}
	}
	return structDependency(t)
}

// structDependency reports whether t is a struct dependency.
func structDependency(t reflect.Type) resolution {
	s := t
	if s.Kind() == reflect.Pointer {
		s = s.Elem()
	}
	if s.Kind() != reflect.Struct {
		return resolution{}
	}
	d, err := params.DependantOf(s)
	if err != nil {
		// A struct with a malformed tag is a struct dependency whose definition is
		// wrong, not a type that nothing provides.
		return resolution{kind: resStruct, err: err}
	}
	if !isStructDependency(d) {
		return resolution{}
	}
	return resolution{kind: resStruct, dep: d}
}

// isStructDependency reports whether the analysed struct has anything to
// resolve: a tagged field, an injected field or a hook.
func isStructDependency(d *params.Dependant) bool {
	return len(d.Path)+len(d.Query)+len(d.Header)+len(d.Cookie)+len(d.Body)+len(d.Injects)+len(d.Deps) > 0 ||
		d.HasResolve || d.HasCleanup
}
