package depgraph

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
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// The provider registry (docs/design/api.md §5; FastAPI has no counterpart, it
// binds a dependency to the function itself).
//
// A provider is a compiled registration made by Provide, ProvideWithCleanup,
// ProvideValue, ProvideSecurity or Override. The key is the Go type T the
// provider supplies. Every router (and so every App, whose root router holds its
// providers) owns a ProviderSet, a copy-on-write table that the request path
// reads without a lock.
//
// What this file does not do: build the dependency graph and check scopes and
// cycles (graph.go), run providers and clean up (P3-03, P3-04).

// ProviderKind says how a provider produces its value.
type ProviderKind uint8

const (
	// ProvFunc calls a function (Provide, ProvideWithCleanup, Override).
	ProvFunc ProviderKind = iota + 1
	// ProvValue returns a fixed value (ProvideValue, OverrideValue).
	ProvValue
	// ProvSecurity authenticates with a security scheme (ProvideSecurity).
	ProvSecurity
)

func (k ProviderKind) String() string {
	switch k {
	case ProvFunc:
		return "func"
	case ProvValue:
		return "value"
	case ProvSecurity:
		return "security"
	}
	return fmt.Sprintf("providerKind(%d)", k)
}

// SecurityProvider is what a security provider keeps of its security scheme.
type SecurityProvider struct {
	// Scheme is the SecurityScheme[T] as registered.
	Scheme any
	// Name is SecuritySchemeName(), the key under components.securitySchemes.
	Name string
	// Object is OpenAPISecurityScheme(), taken when the scheme is registered.
	Object openapi.SecurityScheme
	// Authenticate calls Authenticate with the value boxed; conn is the
	// HTTPConnection of the request (package core does not export the type to
	// this package, so it is an any here).
	Authenticate func(ctx context.Context, conn any) (any, error)
}

// Provider is one registration. It is immutable once it is stored.
type Provider struct {
	// Key is T, the type the provider supplies.
	Key  reflect.Type
	Kind ProviderKind
	// Name describes the registration in messages: the function name, "value" or
	// the security scheme name.
	Name string
	Cfg  di.ProvideConfig
	// Override is set for a provider stored with Override*.
	Override bool
	// Owner is the router the provider is registered on (package core stores its
	// *APIRouter); nil for an override.
	Owner any
	// Where names Owner in messages ("the App", `router "/users"`).
	Where string

	// In is the In type of a function provider and Dep its analysis. Dep is nil
	// when the analysis failed (Errs says why) or for the other kinds.
	In  reflect.Type
	Dep *params.Dependant
	// Cleanup: the function returns a Cleanup (ProvideWithCleanup), so the default
	// scope is request.
	Cleanup bool
	// NewIn returns a new *In. Call runs the function; in must be a *In.
	NewIn func() any
	Call  func(ctx context.Context, in any) (any, di.Cleanup, error)

	// Value is the value of a ProvValue provider.
	Value any
	// Sec is set for a ProvSecurity provider.
	Sec *SecurityProvider

	// Errs are the definition errors found at registration (reported by Build).
	Errs []error
}

// DefaultScope is the scope of the provider when the use site does not say
// (docs/design/api.md §5.2): the ProvideScope option, else request for a
// provider that returns a Cleanup, else "" (unscoped, FastAPI's computed scope).
func (p *Provider) DefaultScope() di.Scope {
	switch {
	case p.Cfg.Scope != "":
		return p.Cfg.Scope
	case p.Cleanup:
		return di.ScopeRequest
	}
	return ""
}

// Describe is the provider as messages show it: `provider for *sql.DB (openDB)`.
func (p *Provider) Describe() string {
	return fmt.Sprintf("provider for %s (%s)", reflectx.TypeString(p.Key), p.Name)
}

func (p *Provider) failf(format string, args ...any) {
	p.Errs = append(p.Errs, fmt.Errorf("fastapi: %s: %s", p.Describe(), fmt.Sprintf(format, args...)))
}

var (
	errorType   = reflect.TypeFor[error]()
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
func (p *Provider) checkKey() {
	if why := forbiddenKey(p.Key); why != "" {
		p.failf("cannot provide %s: %s", reflectx.TypeString(p.Key), why)
	}
}

// applyOptions applies opts to p.Cfg and records the invalid ones.
func (p *Provider) applyOptions(opts []di.ProvideOption) {
	p.Cfg = di.ProvideSettings(opts)
	switch p.Cfg.Scope {
	case "", di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan:
	default:
		p.failf("invalid scope %q (want %q, %q or %q)", p.Cfg.Scope, di.ScopeFunction, di.ScopeRequest, di.ScopeLifespan)
	}
	if p.Cfg.MaxConcurrencySet && p.Cfg.MaxConcurrency < 1 {
		p.failf("ProvideMaxConcurrency must be at least 1, got %d", p.Cfg.MaxConcurrency)
	}
}

// funcLabel names fn for messages.
func funcLabel(fn any) string {
	if info, err := reflectx.FuncOf(fn); err == nil && info.Name != "" && !info.Closure {
		return info.Name
	}
	return "a function literal"
}

// NewFuncProvider compiles a function provider. fn is the function as the caller
// wrote it (for its name) and call the type-erasure-free form of it.
func NewFuncProvider[In, T any](fn any, cleanup bool, call func(context.Context, In) (T, di.Cleanup, error), opts []di.ProvideOption) *Provider {
	p := &Provider{
		Key:     reflect.TypeFor[T](),
		Kind:    ProvFunc,
		Name:    funcLabel(fn),
		In:      reflect.TypeFor[In](),
		Cleanup: cleanup,
		NewIn:   func() any { return new(In) },
		Call: func(ctx context.Context, in any) (any, di.Cleanup, error) {
			v, cl, err := call(ctx, *in.(*In))
			return v, cl, err
		},
	}
	p.applyOptions(opts)
	p.checkKey()
	if p.In.Kind() != reflect.Struct {
		p.failf("the In type %s must be a struct (use struct{} for a provider without input)", reflectx.TypeString(p.In))
		return p
	}
	d, err := params.DependantOf(p.In)
	if err != nil {
		for _, e := range params.FlattenErrors(nil, err) {
			p.failf("In type %s: %v", params.TypeLabel(p.In), e)
		}
		return p
	}
	if err := d.ArgFieldsError(); err != nil {
		for _, e := range params.FlattenErrors(nil, err) {
			p.failf("In type %s: %v", params.TypeLabel(p.In), e)
		}
		return p
	}
	p.Dep = d
	return p
}

// NewValueProvider compiles a fixed-value provider.
func NewValueProvider[T any](v T) *Provider {
	p := &Provider{Key: reflect.TypeFor[T](), Kind: ProvValue, Name: "value", Value: v}
	p.checkKey()
	return p
}

// SecurityScheme is what package core hands over for ProvideSecurity (docs/design/layout.md
// §3.5 T3): the scheme as registered and closures over its methods, which keep
// this package free of the SecurityScheme[T] and HTTPConnection types of core.
type SecurityScheme struct {
	// Value is the SecurityScheme[T] as registered.
	Value any
	// Describe returns SecuritySchemeName() and OpenAPISecurityScheme(). It is
	// not called when Value is nil or holds a nil pointer.
	Describe func() (name string, object openapi.SecurityScheme)
	// Authenticate calls Authenticate with the HTTPConnection conn and boxes the
	// result.
	Authenticate func(ctx context.Context, conn any) (any, error)
}

// NewSecurityProvider compiles a security provider that supplies the type key.
func NewSecurityProvider(key reflect.Type, s SecurityScheme, opts []di.ProvideOption) *Provider {
	p := &Provider{Key: key, Kind: ProvSecurity, Name: "a security scheme"}
	if isNilValue(s.Value) {
		// A nil *MyScheme in the interface: calling its methods would panic.
		p.failf("the security scheme is a nil %s", reflectx.TypeString(reflect.TypeOf(s.Value)))
		return p
	}
	name, object := s.Describe()
	p.Name = name
	p.Sec = &SecurityProvider{
		Scheme:       s.Value,
		Name:         p.Name,
		Object:       object,
		Authenticate: s.Authenticate,
	}
	p.applyOptions(opts)
	p.checkKey()
	if p.Name == "" {
		p.Name = "a security scheme"
		p.failf("SecuritySchemeName must not be empty: it is the key under components.securitySchemes")
	}
	if isNilValue(p.Sec.Object) {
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

// ProviderSet is the providers registered on one router (or on the root router
// of an App). It is a copy-on-write table: Add replaces it, Load never blocks.
// The zero value is an empty table.
type ProviderSet struct {
	mu  sync.Mutex // serialises add
	tab atomic.Pointer[ProviderTable]
}

// ProviderTable is an immutable snapshot of a [ProviderSet].
type ProviderTable struct {
	// ByType maps a type to its provider.
	ByType map[reflect.Type]*Provider
	// Order lists the providers in registration order, for deterministic errors.
	Order []*Provider
	// Errs are the definition errors of the registrations, duplicates included.
	Errs []error
}

var emptyProviderTable = &ProviderTable{}

// Load returns the current table; it is never nil.
func (s *ProviderSet) Load() *ProviderTable {
	if t := s.tab.Load(); t != nil {
		return t
	}
	return emptyProviderTable
}

// Add registers p. A second registration of the same type is an error and the
// first one is kept, so the outcome does not depend on a map order.
func (s *ProviderSet) Add(p *Provider) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.Load()
	next := &ProviderTable{
		ByType: make(map[reflect.Type]*Provider, len(old.ByType)+1),
		Order:  slices.Grow(slices.Clone(old.Order), 1),
		Errs:   slices.Clone(old.Errs),
	}
	maps.Copy(next.ByType, old.ByType)
	next.Errs = append(next.Errs, p.Errs...)
	if prev := old.ByType[p.Key]; prev != nil {
		next.Errs = append(next.Errs, fmt.Errorf(
			"fastapi: type %s is provided more than once on %s: %s, then %s (the first registration is kept; give the dependencies distinct named types, or register the second one on an inner router)",
			reflectx.TypeString(p.Key), p.Where, prev.Name, p.Name))
	} else {
		next.ByType[p.Key] = p
		next.Order = append(next.Order, p)
	}
	s.tab.Store(next)
}

// ProviderChain is the registries a route sees, innermost first: the router that
// owns the route, its enclosing routers and, last, the App's own (docs/design/api.md
// §5.2). The chain of a route is fixed once the App is built.
//
// The chain of a route that is reached through include_router is assembled with
// the include path (from the include chain of P2-11, rr.routers); core's App.chainOfRoute
// is the one place that knows how.
type ProviderChain []*ProviderSet

// Lookup returns the provider of t in the innermost registry that has one, or
// nil. It does not look at overrides or struct dependencies (see ResolveType).
func (c ProviderChain) Lookup(t reflect.Type) *Provider {
	for _, s := range c {
		if p := s.Load().ByType[t]; p != nil {
			return p
		}
	}
	return nil
}

// AsOverride marks p as the override of its type (Override, OverrideWithCleanup,
// OverrideValue). It returns the joined definition errors of p, in which case p is
// not to be stored.
func (p *Provider) AsOverride() error {
	if len(p.Errs) > 0 {
		return errors.Join(p.Errs...)
	}
	p.Override = true
	p.Where = "the overrides"
	return nil
}

// ---- resolution --------------------------------------------------------------

// ResKind says what a dependency type resolves to.
type ResKind uint8

const (
	// ResNone: nothing provides the type (a Build error when something needs it).
	ResNone ResKind = iota
	// ResOverride: an Override of the type.
	ResOverride
	// ResProvider: a provider registered on a router or the App.
	ResProvider
	// ResStruct: the type is a struct dependency.
	ResStruct
)

func (k ResKind) String() string {
	switch k {
	case ResNone:
		return "none"
	case ResOverride:
		return "override"
	case ResProvider:
		return "provider"
	case ResStruct:
		return "struct"
	}
	return fmt.Sprintf("resKind(%d)", k)
}

// Resolution is the outcome of [ResolveType].
type Resolution struct {
	Kind ResKind
	// Prov is the override or provider.
	Prov *Provider
	// Dep is the analysis of a struct dependency; nil with Err set when the
	// analysis failed.
	Dep *params.Dependant
	Err error
}

// ResolveType finds what supplies a dependency of type t, in the order of
// docs/design/api.md §5.2:
//
//  1. the override of t;
//  2. the provider of t in chain, innermost first;
//  3. t itself, when it is a struct dependency (a struct or a pointer to one that
//     has tagged or injected fields, or implements ResolveHook or CleanupHook);
//  4. nothing: ResNone.
//
// The types are compared exactly: *T and T are two keys, as are type A struct{ T }
// and T.
func ResolveType(ov *OverrideStore, chain ProviderChain, t reflect.Type) Resolution {
	if ov != nil {
		if v, ok := ov.Get(t); ok {
			return Resolution{Kind: ResOverride, Prov: v.(*Provider)}
		}
	}
	if p := chain.Lookup(t); p != nil {
		return Resolution{Kind: ResProvider, Prov: p}
	}
	return structDependency(t)
}

// structDependency reports whether t is a struct dependency.
func structDependency(t reflect.Type) Resolution {
	s := t
	if s.Kind() == reflect.Pointer {
		s = s.Elem()
	}
	if s.Kind() != reflect.Struct {
		return Resolution{}
	}
	d, err := params.DependantOf(s)
	if err != nil {
		// A struct with a malformed tag is a struct dependency whose definition is
		// wrong, not a type that nothing provides.
		return Resolution{Kind: ResStruct, Err: err}
	}
	if err := d.ArgFieldsError(); err != nil {
		// A struct whose only fields are arguments is still meant as a dependency.
		return Resolution{Kind: ResStruct, Err: err}
	}
	if !isStructDependency(d) {
		return Resolution{}
	}
	return Resolution{Kind: ResStruct, Dep: d}
}

// isStructDependency reports whether the analysed struct has anything to
// resolve: a tagged field, an injected field or a hook.
func isStructDependency(d *params.Dependant) bool {
	return len(d.Path)+len(d.Query)+len(d.Header)+len(d.Cookie)+len(d.Body)+len(d.Injects)+len(d.Deps) > 0 ||
		d.HasResolve || d.HasCleanup
}
