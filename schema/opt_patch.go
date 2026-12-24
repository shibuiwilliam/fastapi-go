package schema

import (
	"fmt"
	"reflect"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// FieldsSet returns the external names (the json tag names) of the members of
// the struct v whose Opt value is set, in declaration order: pydantic's
// BaseModel.model_fields_set, as far as Go can track it. Only Opt[T] members are
// tracked: a member that is absent from the input and has a default, a nil pointer
// and a plain value cannot be told from one that was given. A member that holds
// only its default is not set. v is a struct or a non-nil pointer to one; nested
// models are not walked. It returns nil for anything else.
func FieldsSet(v any) []string {
	rv, m, ok := structOf(v)
	if !ok {
		return nil
	}
	var out []string
	for _, f := range m.opts {
		fv, ok := f.Value(rv, false)
		if !ok {
			continue
		}
		if a, ok := optAccess(addrOf(fv)); ok {
			if s := a.optStateOf(); s == optNull || s == optValue {
				out = append(out, f.Alias)
			}
		}
	}
	return out
}

// optMembers is the members of a struct that FieldsSet and ApplyPatchFrom work
// on. It is made from the tags alone (reflectx.ModelOf), without compiling the
// types of the members, so a struct with a member that schema cannot describe (a mutex, a
// channel) is still patched.
type optMembers struct {
	opts   []reflectx.Field           // the Opt members, in declaration order
	byName map[string]*reflectx.Field // every member by external name
}

var optMemberCache sync.Map // reflect.Type -> *optMembers or error

func optMembersOf(t reflect.Type) (*optMembers, error) {
	if c, ok := optMemberCache.Load(t); ok {
		if err, isErr := c.(error); isErr {
			return nil, err
		}
		return c.(*optMembers), nil
	}
	plan, err := reflectx.ModelOf(t, reflectx.SourceNone, reflectx.Options{})
	if err != nil {
		optMemberCache.Store(t, err)
		return nil, err
	}
	m := &optMembers{byName: make(map[string]*reflectx.Field, len(plan.Fields))}
	for i := range plan.Fields {
		f := &plan.Fields[i]
		m.byName[f.Alias] = f
		if f.IsOpt {
			m.opts = append(m.opts, *f)
		}
	}
	optMemberCache.Store(t, m)
	return m, nil
}

func structOf(v any) (reflect.Value, *optMembers, bool) {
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
	m, err := optMembersOf(rv.Type())
	if err != nil {
		return reflect.Value{}, nil, false
	}
	return rv, m, true
}

// ApplyPatch copies the Opt members of src that are set (a value or null) over
// the same members of dst and leaves everything else of dst alone: the Go form of
//
//	stored_item_model.model_copy(update=item.model_dump(exclude_unset=True))
//
// of the FastAPI "Body - Updates" tutorial. The copy is shallow, as model_copy
// is: a nested model or a slice is replaced as a whole, not merged. Members that
// are not Opt are never copied (Go cannot tell whether they were given); a member
// of src that is unset, or holds only its default, keeps the stored value.
//
// dst shares the slices, maps and pointers of src, and ApplyPatch does no
// locking: see fastapi.ApplyPatch. To patch a model of another type (plain or pointer members),
// see ApplyPatchFrom.
//
// ApplyPatch panics when T is not a struct that Compile accepts.
func ApplyPatch[T any](dst *T, src T) {
	if err := ApplyPatchFrom(dst, src); err != nil {
		panic("schema.ApplyPatch: " + err.Error())
	}
}

// ApplyPatchFrom copies the set Opt members of the struct src onto the members of the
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
func ApplyPatchFrom(dst, src any) error {
	dv := reflect.ValueOf(dst)
	if dv.Kind() != reflect.Pointer || dv.IsNil() || dv.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("the destination must be a non-nil pointer to a struct, not %T", dst)
	}
	dv = dv.Elem()
	dm, err := optMembersOf(dv.Type())
	if err != nil {
		return err
	}
	sv, sm, ok := structOf(src)
	if !ok {
		return fmt.Errorf("the source must be a struct or a non-nil pointer to one, not %T", src)
	}
	sv = addrOf(sv)
	for _, sf := range sm.opts {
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
		df := dm.byName[sf.Alias]
		if df == nil {
			continue
		}
		target, ok := df.Value(dv, true)
		if !ok {
			continue
		}
		if err := patchMember(target, fv, acc, state); err != nil {
			return fmt.Errorf("member %q: %w", sf.Alias, err)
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

// optRejectsNull reports whether the member is an Opt with a default tag that is
// not null. That member is the Go form of pydantic's `tax: float = 10.5`: it
// tracks whether it was set but rejects null, and is documented as T (not
// T | None). Any other member, an Opt without a default or with default:"null"
// included, accepts null as far as its type does.
func (f *Field) optRejectsNull() bool {
	return f.Type.Kind == KindOpt && f.Meta.Default != nil && !isNullDefault(f)
}

// isNullDefault reports whether the member is a pointer or an Opt whose default tag
// is the text null: pydantic's `x: T | None = None`.
func isNullDefault(f *Field) bool {
	return f.Meta.Default != nil && (f.Type.Kind == KindPtr || f.Type.Kind == KindOpt) &&
		strings.TrimSpace(*f.Meta.Default) == "null"
}
