package exec

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Completion of a value (docs/design/graphql.md 8.4.7): the value that a field
// produced is checked against the field's type and turned into a node. A null in
// a Non-Null position is an error at that position (the parent, not this
// function, then becomes null).

func appendQuoted(dst []byte, s string) []byte { return jsonx.AppendString(dst, s) }

// unwrap strips pointers, interfaces and Opt. null is true for a nil pointer, a nil
// interface, and an Opt that is unset or null. orig is the type of the first value
// that is not an interface, which is what a message shows.
func unwrap(rv reflect.Value) (v reflect.Value, orig reflect.Type, null bool) {
	for {
		if !rv.IsValid() {
			return rv, orig, true
		}
		switch rv.Kind() {
		case reflect.Pointer, reflect.Interface:
			if rv.IsNil() {
				return rv, orig, true
			}
			if orig == nil && rv.Kind() != reflect.Interface {
				orig = rv.Type()
			}
			rv = rv.Elem()
			continue
		case reflect.Struct:
			if reflectx.DefaultIsOpt(rv.Type()) {
				inner, ok := schema.OptInner(rv)
				if !ok {
					return rv, orig, true
				}
				rv = inner
				continue
			}
		}
		if orig == nil {
			orig = rv.Type()
		}
		return rv, orig, false
	}
}

func nonNullError(g *fieldGroup) error {
	return &Error{
		Message:    fmt.Sprintf("Cannot return null for non-nullable field %s.", g.fi.coord),
		Extensions: map[string]any{"code": CodeInternal},
	}
}

// complete completes rv as type t and fills out.
func (x *execution) complete(ctx context.Context, t *tref, g *fieldGroup, rv reflect.Value, p *path, out *node) {
	if t.elem == nil && t.ti.isVoid {
		out.kind = nullN
		return
	}
	rv, orig, null := unwrap(rv)
	if null {
		if t.nonNull {
			x.failField(ctx, out, g, p, nonNullError(g))
			return
		}
		out.kind = nullN
		return
	}
	if t.elem != nil {
		x.completeList(ctx, t, g, rv, p, out)
		return
	}
	ti := t.ti
	switch ti.kind {
	case model.KindScalar, model.KindEnum:
		leaf, err := x.leaf(ti, rv)
		if err != nil {
			x.failField(ctx, out, g, p, &Error{Message: err.Error(), Extensions: map[string]any{"code": CodeInternal}})
			return
		}
		out.kind = leafN
		out.leaf = leaf
	case model.KindObject:
		x.completeObject(ctx, ti, g, rv, p, out)
	case model.KindInterface, model.KindUnion:
		ot, sv, empty := x.runtimeType(ti, rv)
		if empty {
			if t.nonNull {
				x.failField(ctx, out, g, p, nonNullError(g))
				return
			}
			out.kind = nullN
			return
		}
		if ot == nil {
			x.failField(ctx, out, g, p, &Error{
				Message:    fmt.Sprintf("Abstract type %q must resolve to an Object type at runtime for field %q; the Go type %v is not a member.", ti.name, g.fi.coord, orig),
				Extensions: map[string]any{"code": CodeInternal},
			})
			return
		}
		x.completeObject(ctx, ot, g, sv, p, out)
	default:
		x.failField(ctx, out, g, p, &Error{Message: fmt.Sprintf("Cannot complete a value of type %q.", ti.name), Extensions: map[string]any{"code": CodeInternal}})
	}
}

// runtimeType finds the object type of the value of an abstract type, and the
// struct value of the member. empty is a schema.UnionN that holds nothing.
func (x *execution) runtimeType(ti *typeInfo, rv reflect.Value) (ot *typeInfo, sv reflect.Value, empty bool) {
	if ti.unionN {
		m, val, ok := schema.UnionHeld(rv)
		if !ok {
			return nil, rv, false
		}
		if m < 0 {
			return nil, rv, true
		}
		if m >= len(ti.possible) {
			return nil, rv, false
		}
		sv, _, null := unwrap(val)
		if null {
			return nil, rv, true
		}
		return ti.possible[m], sv, false
	}
	return ti.byGo[rv.Type()], rv, false
}

func (x *execution) completeObject(ctx context.Context, ot *typeInfo, g *fieldGroup, rv reflect.Value, p *path, out *node) {
	if rv.Kind() != reflect.Struct {
		x.failField(ctx, out, g, p, &Error{Message: fmt.Sprintf("Expected a struct for the object type %q, got %v.", ot.name, rv.Type()), Extensions: map[string]any{"code": CodeInternal}})
		return
	}
	c := x.collectFor(g, ot)
	ov := &objVal{v: rv, t: ot}
	if c.hasRes {
		if rv.CanAddr() {
			ov.ptr = rv.Addr()
		} else {
			cp := reflect.New(rv.Type())
			cp.Elem().Set(rv)
			ov.v, ov.ptr = cp.Elem(), cp
		}
	}
	x.execGroups(ctx, c, ov, p, out, false)
}

func (x *execution) completeList(ctx context.Context, t *tref, g *fieldGroup, rv reflect.Value, p *path, out *node) {
	var n int
	var at func(i int) reflect.Value
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		n = rv.Len()
		at = rv.Index
	case reflect.Map: // schema.Set[T]
		keys := rv.MapKeys()
		sortValues(keys)
		n = len(keys)
		at = func(i int) reflect.Value { return keys[i] }
	default:
		x.failField(ctx, out, g, p, &Error{Message: fmt.Sprintf("Expected Iterable, but did not find one for field %s.", g.fi.coord), Extensions: map[string]any{"code": CodeInternal}})
		return
	}
	out.kind = listN
	out.kids = make([]node, n)
	elem := t.elem
	if g.subAsync && n > 1 && elem.named().composite() {
		j := x.sched.newJoin()
		for i := 0; i < n-1; i++ {
			i := i
			j.fork()
			go func() {
				defer j.childDone()
				ep := p.index(i)
				defer x.recoverElem(ctx, g, ep, &out.kids[i])
				x.complete(ctx, elem, g, at(i), ep, &out.kids[i])
			}()
		}
		x.complete(ctx, elem, g, at(n-1), p.index(n-1), &out.kids[n-1])
		j.wait()
	} else {
		for i := 0; i < n; i++ {
			x.complete(ctx, elem, g, at(i), p.index(i), &out.kids[i])
		}
	}
	if elem.nonNull {
		for i := range out.kids {
			if out.kids[i].isNull() {
				out.nullify()
				return
			}
		}
	}
}

func (x *execution) recoverElem(ctx context.Context, g *fieldGroup, ep *path, out *node) {
	if r := recover(); r != nil {
		x.failField(ctx, out, g, ep, x.panicError(r))
	}
}

func sortValues(vs []reflect.Value) {
	if len(vs) < 2 {
		return
	}
	switch vs[0].Kind() {
	case reflect.String:
		sort.Slice(vs, func(i, j int) bool { return vs[i].String() < vs[j].String() })
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		sort.Slice(vs, func(i, j int) bool { return vs[i].Int() < vs[j].Int() })
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		sort.Slice(vs, func(i, j int) bool { return vs[i].Uint() < vs[j].Uint() })
	case reflect.Float32, reflect.Float64:
		sort.Slice(vs, func(i, j int) bool { return vs[i].Float() < vs[j].Float() })
	}
}

// leaf writes a scalar or an enum value as JSON.
func (x *execution) leaf(ti *typeInfo, rv reflect.Value) ([]byte, error) {
	if ti.kind == model.KindEnum {
		cv, ok := enumCanon(rv)
		if ok {
			if name, found := ti.enumOf[cv]; found {
				return appendQuoted(nil, name), nil
			}
		}
		return nil, fmt.Errorf("Enum %q cannot represent value: %s", ti.name, inspect(cv))
	}
	if ti.builtin {
		switch ti.name {
		case "Boolean":
			if rv.Kind() == reflect.Bool {
				return strconv.AppendBool(nil, rv.Bool()), nil
			}
		case "Int":
			switch rv.Kind() {
			case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
				n := rv.Int()
				if n < minInt32 || n > maxInt32 {
					return nil, fmt.Errorf("Int cannot represent non 32-bit signed integer value: %d", n)
				}
				return strconv.AppendInt(nil, n, 10), nil
			case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
				n := rv.Uint()
				if n > maxInt32 {
					return nil, fmt.Errorf("Int cannot represent non 32-bit signed integer value: %d", n)
				}
				return strconv.AppendUint(nil, n, 10), nil
			}
		case "Float":
			switch rv.Kind() {
			case reflect.Float32, reflect.Float64:
				f := rv.Float()
				if math.IsNaN(f) || math.IsInf(f, 0) {
					return nil, fmt.Errorf("Float cannot represent non numeric value: %s", formatNonFinite(f))
				}
				return schema.AppendJSON(nil, rv.Interface())
			}
		case "String", "ID":
			if rv.Kind() == reflect.String {
				return appendQuoted(nil, rv.String()), nil
			}
		}
		return nil, fmt.Errorf("%s cannot represent value: %s", ti.name, inspect(safeInterface(rv)))
	}
	if !rv.CanInterface() {
		return nil, fmt.Errorf("%s cannot represent an unexported value", ti.name)
	}
	if ti.isJSON {
		b, err := schema.AppendJSONable(nil, rv.Interface())
		if err != nil {
			return nil, fmt.Errorf("JSON cannot represent value: %v", err)
		}
		return b, nil
	}
	b, err := schema.AppendJSON(nil, rv.Interface())
	if err != nil {
		return nil, fmt.Errorf("%s cannot represent value: %v", ti.name, err)
	}
	return b, nil
}

func formatNonFinite(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case f > 0:
		return "Infinity"
	}
	return "-Infinity"
}

func safeInterface(rv reflect.Value) any {
	if rv.IsValid() && rv.CanInterface() {
		return rv.Interface()
	}
	return nil
}

// enumCanon is the canonical value of an enum Go value: string, int64, uint64 or
// float64 (model.EnumValue.Value).
func enumCanon(rv reflect.Value) (any, bool) {
	switch rv.Kind() {
	case reflect.String:
		return rv.String(), true
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint(), true
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	}
	return nil, false
}

var _ = slices.Contains[[]int]
