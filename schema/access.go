package schema

import (
	"fmt"
	"reflect"
)

// This file is the reflection-free-for-the-caller access to the values that
// schema owns the representation of: Opt[T], the unions Union2 ... Union8, and
// the converted default of a struct member. The codecs of the extension packages
// (the protobuf codec of grpcx is the first) read and write these through
// reflect.Value, which cannot reach their unexported fields, and cannot call
// the sealed interfaces that the decoder uses. Everything here is a thin layer
// over those interfaces, so a value written through it is what the decoder would
// have produced.
//
// These APIs are unstable: they are shaped by what the codecs need and may change
// with them.

// OptState is the state of an Opt[T] (see Opt for the meaning of each).
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type OptState uint8

// The states of an Opt.
const (
	// OptStateUnset: the field was not present and has no default (the zero value).
	OptStateUnset OptState = iota
	// OptStateNull: the field was present and null.
	OptStateNull
	// OptStateValue: the field was present and holds a value.
	OptStateValue
	// OptStateDefault: the field was not present and holds its default value (IsSet
	// is false, Get returns the value).
	OptStateDefault
)

// String returns the lower-case name of the state.
func (s OptState) String() string {
	switch s {
	case OptStateUnset:
		return "unset"
	case OptStateNull:
		return "null"
	case OptStateValue:
		return "value"
	case OptStateDefault:
		return "default"
	}
	return fmt.Sprintf("OptState(%d)", uint8(s))
}

// optOf returns the accessor of v, an Opt[T] value; v need not be addressable (a
// copy is read then). ok is false when v is not an Opt.
func optOf(v reflect.Value) (optAccessor, bool) {
	if !v.IsValid() || !v.CanInterface() {
		return nil, false
	}
	a, ok := addrOf(v).Addr().Interface().(optAccessor)
	return a, ok
}

// optOfAddr is optOf for a value that is written: it must be addressable.
func optOfAddr(v reflect.Value) (optAccessor, bool) {
	if !v.IsValid() || !v.CanInterface() {
		return nil, false
	}
	return optAccess(v)
}

// OptStateOf returns the state of v, a value of type Opt[T]. ok is false when v is
// not an Opt. v need not be addressable.
//
// It has no FastAPI counterpart: it exists for codecs that must read an Opt
// through reflection.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func OptStateOf(v reflect.Value) (state OptState, ok bool) {
	a, ok := optOf(v)
	if !ok {
		return 0, false
	}
	return OptState(a.optStateOf()), true // the same values as optState
}

// OptInner returns the value an Opt[T] holds (set or defaulted) as a reflect.Value
// of type T. ok is false when v is not an Opt or holds no value (unset or null).
// The value can be addressed (and so changed in place) only when v is
// addressable.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func OptInner(v reflect.Value) (inner reflect.Value, ok bool) {
	a, ok := optOf(v)
	if !ok || !a.optHasValue() {
		return reflect.Value{}, false
	}
	return reflect.ValueOf(a.optValuePtr()).Elem(), true
}

// OptSetValue makes v, an addressable Opt[T], hold a value (the state OptStateValue,
// IsSet is true) and returns that value, zeroed, as a settable reflect.Value of type
// T for the caller to fill. ok is false when v is not an addressable Opt.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func OptSetValue(v reflect.Value) (inner reflect.Value, ok bool) {
	a, ok := optOfAddr(v)
	if !ok {
		return reflect.Value{}, false
	}
	a.optSetState(optUnset) // zeroes the stored value
	a.optSetState(optValue)
	return reflect.ValueOf(a.optValuePtr()).Elem(), true
}

// OptSetNull makes v, an addressable Opt[T], null (set, holding no value). It
// reports false when v is not an addressable Opt.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func OptSetNull(v reflect.Value) bool {
	a, ok := optOfAddr(v)
	if ok {
		a.optSetState(optNull)
	}
	return ok
}

// OptClear makes v, an addressable Opt[T], unset (the zero value). It reports
// false when v is not an addressable Opt.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func OptClear(v reflect.Value) bool {
	a, ok := optOfAddr(v)
	if ok {
		a.optSetState(optUnset)
	}
	return ok
}

// OptMarkDefault turns an Opt[T] that holds a value into the "defaulted" state (not
// set, Get returns the value), as the decoder does for a member that the input
// omitted; a null Opt becomes unset. It reports false when v is not an addressable
// Opt.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func OptMarkDefault(v reflect.Value) bool {
	a, ok := optOfAddr(v)
	if ok {
		a.optMarkDefault()
	}
	return ok
}

// UnionHeld returns the member a Union2 ... Union8 holds: its 0-based position in the
// type arguments (the index of Type.Members) and its value, a reflect.Value of the
// member's type that is not addressable. member is -1 for an empty union. ok is
// false when v is not a union. v need not be addressable.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func UnionHeld(v reflect.Value) (member int, val reflect.Value, ok bool) {
	if !v.IsValid() || !v.CanInterface() || !isUnionType(v.Type()) {
		return 0, reflect.Value{}, false
	}
	var u unionValue
	if v.CanAddr() {
		u = v.Addr().Interface().(unionValue)
	} else {
		u = v.Interface().(unionValue)
	}
	i, held := u.unionGet()
	if i == 0 {
		return -1, reflect.Value{}, true
	}
	return i - 1, reflect.ValueOf(held), true
}

// UnionSet makes v, an addressable Union2 ... Union8, hold val as its member (0-based;
// the position in the type arguments). val must have exactly the member's type (a
// member is never a pointer, an Opt, any or a union). On an error v is unchanged.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func UnionSet(v reflect.Value, member int, val reflect.Value) (err error) {
	switch {
	case !v.IsValid() || !v.CanInterface() || !isUnionType(v.Type()):
		return fmt.Errorf("schema: UnionSet: %v is not a union", typeOfValue(v))
	case !v.CanAddr():
		return fmt.Errorf("schema: UnionSet: the union %v is not addressable", v.Type())
	case !val.IsValid() || !val.CanInterface():
		return fmt.Errorf("schema: UnionSet: the member value of %v is not valid", v.Type())
	case member < 0:
		return fmt.Errorf("schema: UnionSet: member %d is out of range for %v", member, v.Type())
	}
	// unionSet asserts the member type and panics on a mismatch or on an index that is
	// out of range, before it stores anything.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("schema: UnionSet: %v cannot hold a %v as member %d: %v", v.Type(), val.Type(), member, r)
		}
	}()
	v.Addr().Interface().(unionSetter).unionSet(member+1, val.Interface())
	return nil
}

func typeOfValue(v reflect.Value) any {
	if !v.IsValid() {
		return "an invalid value"
	}
	return v.Type()
}

// FieldDefault returns the function that stores the converted default of the member f
// of the struct type this decoder validates, and ok true; ok is false when f has no
// default tag or is not a member of the type. The function takes the member's value
// (settable; see Field.Value) and stores what the decoder stores for a member that
// the input omits: the default converted once from its tag text (a scalar) or decoded
// afresh for every call (a slice, map, struct, pointer ...), so two values never share
// one. An Opt member is left defaulted (not set), as in pydantic, and default:"null"
// leaves an Opt or a pointer unset or nil. A default is not validated (pydantic:
// validate_default is false).
//
// The lookup is by the pointer of f, which is one of Type().Fields. Do it once, when
// the codec is built; the returned function is the per-message part.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (d *Decoder) FieldDefault(f *Field) (apply func(dst reflect.Value), ok bool) {
	for i := range d.d.fields {
		df := &d.d.fields[i]
		if df.f != f {
			continue
		}
		if df.def == noDefault {
			return nil, false
		}
		return func(dst reflect.Value) {
			var st decState
			df.applyDefault(&st, dst)
		}, true
	}
	return nil, false
}
