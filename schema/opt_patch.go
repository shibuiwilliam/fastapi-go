package schema

import (
	"fmt"
	"reflect"
	"strings"
)

// FieldsSet returns the external names (the json tag names) of the members of
// the struct v whose Opt value is set, in declaration order: pydantic's
// BaseModel.model_fields_set, as far as Go can track it. Only Opt[T] members are
// tracked: a member that is absent from the input and has a default, a nil pointer
// and a plain value cannot be told from one that was given. A member that holds
// only its default is not set. v is a struct or a non-nil pointer to one; nested
// models are not walked. It returns nil for anything else.
func FieldsSet(v any) []string {
	rv, t, ok := structOf(v)
	if !ok {
		return nil
	}
	var out []string
	for _, f := range t.Fields {
		if f.Type.Kind != KindOpt {
			continue
		}
		fv, ok := f.Value(rv, false)
		if !ok {
			continue
		}
		if a, ok := optAccess(addrOf(fv)); ok {
			if s := a.optStateOf(); s == optNull || s == optValue {
				out = append(out, f.Name)
			}
		}
	}
	return out
}

func structOf(v any) (reflect.Value, *Type, bool) {
	if v == nil {
		return reflect.Value{}, nil, false
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return reflect.Value{}, nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() != reflect.Struct {
		return reflect.Value{}, nil, false
	}
	t, err := Compile(rv.Type())
	if err != nil || t.Kind != KindStruct {
		return reflect.Value{}, nil, false
	}
	return rv, t, true
}

// Patch copies the Opt members of src that are set (a value or null) over the same
// members of dst and leaves everything else of dst alone: the Go form of
//
//	stored_item_model.model_copy(update=item.model_dump(exclude_unset=True))
//
// of the FastAPI "Body - Updates" tutorial. The copy is shallow, as model_copy
// is: a nested model or a slice is replaced as a whole, not merged. Members that
// are not Opt are never copied (Go cannot tell whether they were given); a member
// of src that is unset, or holds only its default, keeps the stored value.
//
// To patch a model of another type (plain or pointer members), see PatchFrom.
// Patch panics when T is not a struct that Compile accepts.
func Patch[T any](dst *T, src T) {
	if err := PatchFrom(dst, src); err != nil {
		panic("schema.Patch: " + err.Error())
	}
}

// PatchFrom copies the set Opt members of the struct src onto the members of the
// struct *dst with the same external name; the types of dst and src may differ.
// A member of src that is not an Opt, that is unset, or that dst does not have is
// skipped. A set member is stored as follows, by the type of the dst member:
//
//   - Opt[T] (the type of the src member): the Opt is copied, null included.
//   - *T: null becomes nil, a value is stored through a new pointer.
//   - T (not a pointer): null becomes the zero value, a value is stored.
//
// A dst member whose type cannot hold the value of the src member is an error
// (the value must be assignable to it); members copied before the error stay.
// dst is a non-nil pointer to a struct; src is a struct or a pointer to one.
func PatchFrom(dst, src any) error {
	dv := reflect.ValueOf(dst)
	if dv.Kind() != reflect.Pointer || dv.IsNil() || dv.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("the destination must be a non-nil pointer to a struct, not %T", dst)
	}
	dv = dv.Elem()
	dt, err := Compile(dv.Type())
	if err != nil {
		return err
	}
	sv, st, ok := structOf(src)
	if !ok {
		return fmt.Errorf("the source must be a struct or a non-nil pointer to one, not %T", src)
	}
	sv = addrOf(sv)
	for _, sf := range st.Fields {
		if sf.Type.Kind != KindOpt {
			continue
		}
		fv, ok := sf.Value(sv, false)
		if !ok {
			continue
		}
		acc, ok := optAccess(fv)
		if !ok {
			continue
		}
		state := acc.optStateOf()
		if state != optNull && state != optValue {
			continue
		}
		df := dt.FieldByName(sf.Name)
		if df == nil {
			continue
		}
		target, ok := df.Value(dv, true)
		if !ok {
			continue
		}
		if err := patchMember(target, fv, acc, state); err != nil {
			return fmt.Errorf("member %q: %w", sf.Name, err)
		}
	}
	return nil
}

func patchMember(target, srcOpt reflect.Value, acc optAccessor, state optState) error {
	if target.Type() == srcOpt.Type() {
		target.Set(srcOpt)
		return nil
	}
	val := reflect.ValueOf(acc.optValuePtr()).Elem()
	if tacc, ok := optAccess(target); ok {
		// another Opt: the value must fit its element
		if state == optNull {
			tacc.optSetState(optNull)
			return nil
		}
		inner := reflect.ValueOf(tacc.optValuePtr()).Elem()
		if !val.Type().AssignableTo(inner.Type()) {
			return fmt.Errorf("cannot store %v in %v", val.Type(), target.Type())
		}
		inner.Set(val)
		tacc.optSetState(optValue)
		return nil
	}
	if state == optNull {
		// the zero value is the closest thing to null (nil for a pointer, slice,
		// map or interface)
		target.SetZero()
		return nil
	}
	if target.Kind() == reflect.Pointer && val.Type().AssignableTo(target.Type().Elem()) {
		p := reflect.New(target.Type().Elem())
		p.Elem().Set(val)
		target.Set(p)
		return nil
	}
	if val.Type().AssignableTo(target.Type()) {
		target.Set(val)
		return nil
	}
	return fmt.Errorf("cannot store %v in %v", val.Type(), target.Type())
}

// Nullable reports whether the member accepts null. A pointer or an Opt does,
// except an Opt with a default tag that is not null: that member is the Go form of
// pydantic's `tax: float = 10.5`, which tracks whether it was set but rejects null
// and is documented as T (not T | None).
func (f *Field) Nullable() bool {
	if f.Type.Kind != KindOpt || f.Meta.Default == nil {
		return true
	}
	return strings.TrimSpace(*f.Meta.Default) == "null"
}
