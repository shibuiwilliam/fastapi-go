package exec

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Resolver is what a field registration leaves in model.Field.Impl: the typed
// call of a resolver and the binding of its arguments. The graphql package
// implements it (the analysis is done at registration, so that running a resolver
// needs no reflect.Call).
type Resolver interface {
	// Prepare compiles what is needed to bind the arguments (the decoders). New
	// calls it once for every resolver, so that a definition mistake is reported at
	// Build and not by a request.
	Prepare() error
	// NeedsSolve reports that the input holds anything but arguments (a dependency,
	// an injected value, a header or a cookie): the input is then built by [Inputs].
	NeedsSolve() bool
	// SrcType is the Go struct the resolver is a field of; nil for a root field.
	SrcType() reflect.Type
	// NewIn returns a pointer to a zero input struct.
	NewIn() reflect.Value
	// Bind decodes the coerced arguments into in, a struct value that can be set.
	// args holds the arguments that were given (a variable that was not given is
	// absent) by their GraphQL names, in the canonical value domain of
	// docs/design/graphql.md 8.4.4. The errors have a location that starts with
	// "args" and the argument name.
	Bind(in reflect.Value, args map[string]any) []schema.ErrorDetail
	// Call runs the resolver. src is the *Src (nil for a root field), in the *In.
	Call(ctx context.Context, src, in any) (any, error)
}

// Inputs builds the input struct of a resolver with dependency injection. The
// graphql package implements it with the core bridge (an ExtSession). bind is
// called when the dependencies are solved, to decode the arguments; its errors
// are returned as errs. err is a failure of a provider.
type Inputs interface {
	Solve(ctx context.Context, f *model.Field, bind func(in reflect.Value) []schema.ErrorDetail) (in reflect.Value, errs []schema.ErrorDetail, err error)
}

// tref is a resolved type reference.
type tref struct {
	nonNull bool
	elem    *tref // non-nil for a list
	ti      *typeInfo
}

func (t *tref) String() string {
	var s string
	if t.elem != nil {
		s = "[" + t.elem.String() + "]"
	} else {
		s = t.ti.name
	}
	if t.nonNull {
		s += "!"
	}
	return s
}

// named returns the innermost named type.
func (t *tref) named() *typeInfo {
	for t.elem != nil {
		t = t.elem
	}
	return t.ti
}

// typeInfo is a type of the schema, with what the executor needs resolved.
type typeInfo struct {
	name    string
	kind    model.DefKind
	builtin bool
	def     *model.Def

	// object and interface
	fields map[string]*fieldInfo
	// union and interface: the objects; abstract only
	possible    []*typeInfo
	possibleSet map[*typeInfo]bool
	byGo        map[reflect.Type]*typeInfo
	unionN      bool // the Go type of a union is a schema.UnionN: its members are possible in order

	// input object
	inFields  []*inFieldInfo
	inByName  map[string]*inFieldInfo
	inByAlias map[string]*inFieldInfo

	// enum
	enumByName map[string]*model.EnumValue
	enumNames  []string
	enumOf     map[any]string

	// scalar
	isJSON, isVoid, isUpload bool
}

func (t *typeInfo) abstract() bool { return t.kind == model.KindInterface || t.kind == model.KindUnion }
func (t *typeInfo) composite() bool {
	return t.kind == model.KindObject || t.abstract()
}

type fieldInfo struct {
	name      string
	parent    *typeInfo
	typ       *tref
	def       *model.Field
	args      []*argInfo
	argByName map[string]*argInfo
	res       Resolver
	index     []int
	coord     string // "Query.item"
	cost      int
	retType   string
	listSize  string
	// listSizeDefault is the integer default of the ListSizeArg argument, or 0.
	listSizeDefault int

	srcMu sync.Map // reflect.Type -> []int: the path from a parent struct to an embedded source

	// native computes the value of an introspection field (introspect.go); it runs in
	// the goroutine that completes the parent, so such a field is not asynchronous.
	native nativeFunc
}

type argInfo struct {
	name       string
	typ        *tref
	hasDefault bool
}

type inFieldInfo struct {
	name       string
	alias      string
	typ        *tref
	hasDefault bool
}

// Engine executes the operations of one schema. It is safe for concurrent use.
type Engine struct {
	cfg     Config
	schema  *model.Schema
	types   map[string]*typeInfo
	roots   [3]*typeInfo
	rules   rulesHolder
	docs    *docCache
	maxPar  int
	limits  Limits
	typeOfs sync.Map
	intro   introState

	// flights are the compilations in progress, by query text (document).
	flightMu sync.Mutex
	flights  map[string]*flight
	// compiles counts the compilations; compileHook, when set, runs at the start of
	// one. Both are for the tests of the single flight.
	compiles    atomic.Int64
	compileHook func()
}

var builtinScalarNames = []string{"Int", "Float", "String", "Boolean", "ID"}

// New builds the engine of a schema: it resolves every type reference once and
// prepares every resolver.
func New(s *model.Schema, cfg Config) (*Engine, error) {
	e := &Engine{cfg: cfg, schema: s, types: map[string]*typeInfo{}, limits: cfg.Limits, flights: map[string]*flight{}}
	e.maxPar = cfg.MaxParallelism
	if e.maxPar <= 0 {
		e.maxPar = DefaultMaxParallelism
	}
	for _, n := range builtinScalarNames {
		e.types[n] = &typeInfo{name: n, kind: model.KindScalar, builtin: true}
	}
	for _, d := range s.Defs {
		ti := &typeInfo{name: d.Name, kind: d.Kind, def: d}
		switch d.Kind {
		case model.KindScalar:
			ti.isJSON = d.Name == "JSON" && d.GoType == nil
			ti.isVoid = d.Name == "Void" && d.GoType == nil
			ti.isUpload = d.Name == "Upload" && d.GoType == nil
		case model.KindObject, model.KindInterface:
			ti.fields = map[string]*fieldInfo{}
		case model.KindEnum:
			ti.enumByName = map[string]*model.EnumValue{}
			ti.enumOf = map[any]string{}
			for _, v := range d.EnumValues {
				ti.enumByName[v.Name] = v
				ti.enumNames = append(ti.enumNames, v.Name)
				ti.enumOf[v.Value] = v.Name
			}
		case model.KindInputObject:
			ti.inByName = map[string]*inFieldInfo{}
			ti.inByAlias = map[string]*inFieldInfo{}
		}
		e.types[d.Name] = ti
	}
	for i := range e.roots {
		e.roots[i] = e.types[model.Op(i).RootName()]
	}
	var errs []error
	for _, d := range s.Defs {
		ti := e.types[d.Name]
		switch d.Kind {
		case model.KindObject, model.KindInterface:
			for _, f := range d.Fields {
				fi, err := e.newField(ti, f)
				if err != nil {
					errs = append(errs, err)
					continue
				}
				ti.fields[f.Name] = fi
			}
		case model.KindInputObject:
			for _, f := range d.InputFields {
				ref, err := e.resolve(f.Type)
				if err != nil {
					errs = append(errs, fmt.Errorf("graphql: input field %s.%s: %w", d.Name, f.Name, err))
					continue
				}
				inf := &inFieldInfo{name: f.Name, alias: f.Alias, typ: ref, hasDefault: f.HasDefault}
				ti.inFields = append(ti.inFields, inf)
				ti.inByName[f.Name] = inf
				ti.inByAlias[f.Alias] = inf
			}
		}
	}
	e.resolveAbstract()
	errs = append(errs, e.checkEmbedded()...)
	if !cfg.DisableIntrospection {
		errs = append(errs, e.addIntrospection()...)
	}
	if err := joinErrs(errs); err != nil {
		return nil, err
	}
	e.docs = newDocCache(cfg.DocumentCacheSize)
	e.rules = newRules(e)
	return e, nil
}

func joinErrs(errs []error) error {
	switch len(errs) {
	case 0:
		return nil
	case 1:
		return errs[0]
	}
	var b strings.Builder
	for i, err := range errs {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(err.Error())
	}
	return fmt.Errorf("%s", b.String())
}

func (e *Engine) resolve(r *model.TypeRef) (*tref, error) {
	if r.Elem != nil {
		el, err := e.resolve(r.Elem)
		if err != nil {
			return nil, err
		}
		return &tref{nonNull: r.NonNull, elem: el}, nil
	}
	ti := e.types[r.Name]
	if ti == nil {
		return nil, fmt.Errorf("unknown type %q", r.Name)
	}
	return &tref{nonNull: r.NonNull, ti: ti}, nil
}

func (e *Engine) newField(parent *typeInfo, f *model.Field) (*fieldInfo, error) {
	coord := parent.name + "." + f.Name
	typ, err := e.resolve(f.Type)
	if err != nil {
		return nil, fmt.Errorf("graphql: field %s: %w", coord, err)
	}
	fi := &fieldInfo{name: f.Name, parent: parent, typ: typ, def: f, index: f.Index, coord: coord, retType: typ.String(), cost: f.Cost, listSize: f.ListSizeArg, argByName: map[string]*argInfo{}}
	if fi.cost <= 0 {
		fi.cost = 1
	}
	for _, a := range f.Args {
		at, err := e.resolve(a.Type)
		if err != nil {
			return nil, fmt.Errorf("graphql: argument %s(%s): %w", coord, a.Name, err)
		}
		ai := &argInfo{name: a.Name, typ: at, hasDefault: a.HasDefault}
		if a.Name == f.ListSizeArg && a.HasDefault {
			if n, err := strconv.Atoi(a.Default); err == nil && n > 0 {
				fi.listSizeDefault = n
			}
		}
		fi.args = append(fi.args, ai)
		fi.argByName[a.Name] = ai
	}
	if f.Impl != nil {
		r, ok := f.Impl.(Resolver)
		if !ok {
			return nil, fmt.Errorf("graphql: field %s: the resolver of type %T does not implement exec.Resolver", coord, f.Impl)
		}
		if err := r.Prepare(); err != nil {
			return nil, fmt.Errorf("graphql: field %s: %w", coord, err)
		}
		fi.res = r
	}
	return fi, nil
}

// resolveAbstract fills the possible object types of unions and interfaces.
func (e *Engine) resolveAbstract() {
	for _, d := range e.schema.Defs {
		ti := e.types[d.Name]
		switch d.Kind {
		case model.KindUnion:
			for _, m := range d.Members {
				if mt := e.types[m]; mt != nil {
					ti.addPossible(mt)
				}
			}
			ti.unionN = d.GoType != nil && d.GoType.Kind() == reflect.Struct && reflectx.DefaultIsUnion(d.GoType)
		case model.KindInterface:
			for _, o := range e.schema.Defs {
				if o.Kind != model.KindObject {
					continue
				}
				for _, in := range o.Interfaces {
					if in == d.Name {
						ti.addPossible(e.types[o.Name])
					}
				}
			}
		}
	}
}

func (t *typeInfo) addPossible(o *typeInfo) {
	if t.possibleSet == nil {
		t.possibleSet = map[*typeInfo]bool{}
		t.byGo = map[reflect.Type]*typeInfo{}
	}
	if t.possibleSet[o] {
		return
	}
	t.possibleSet[o] = true
	t.possible = append(t.possible, o)
	if o.def != nil && o.def.GoType != nil {
		t.byGo[o.def.GoType] = o
	}
}

// checkEmbedded reports the resolvers that an object type inherits from an embedded
// struct that cannot be reached: reflect gives out no pointer to an embedded struct
// whose type name is not exported.
func (e *Engine) checkEmbedded() []error {
	var errs []error
	for _, d := range e.schema.Defs {
		if d.Kind != model.KindObject || d.GoType == nil {
			continue
		}
		ti := e.types[d.Name]
		for _, f := range d.Fields {
			fi := ti.fields[f.Name]
			if fi == nil || fi.res == nil {
				continue
			}
			st := fi.res.SrcType()
			if st == nil || st == d.GoType {
				continue
			}
			idx, exported := embeddedPath(d.GoType, st)
			switch {
			case idx == nil:
				errs = append(errs, fmt.Errorf("graphql: field %s: %v is not embedded in %v", fi.coord, st, d.GoType))
			case !exported:
				errs = append(errs, fmt.Errorf("graphql: field %s: the resolver belongs to %v, which %v embeds under an unexported name; export the embedded type to promote its resolvers", fi.coord, st, d.GoType))
			}
		}
	}
	return errs
}
