package schema

import (
	"encoding"
	"net/url"
	"reflect"
	"time"
)

// ValidateValue checks a value that is already a Go value of the type t describes
// (a field, a converted parameter, a setting) against what the type declares
// about values: the constraint tags of the node (gt, ge, lt, le, multiple_of,
// min_length, max_length, pattern) and then the Validate methods (pydantic: the
// constrained validators followed by after validators). It returns every error
// found, with Loc starting with loc, or nil.
//
// input is what the errors report as their input: the raw value v was converted
// from (the string of a query parameter, the text of an environment variable), as
// pydantic reports the input and not the converted value. The Go value itself is
// used when input is nil. A failing duration constraint reports the duration in
// seconds (a float64) as pydantic's timedelta input becomes in FastAPI's JSON.
//
// It checks the node t, looking through *T and Opt[T] (a nil pointer and an Opt
// that is unset or null pass, as pydantic's nullable does). The constraint tags
// are those of the node only; the Validate methods are also called for the
// elements of a slice or array, at Loc{..., i} (see ValidateHook), but not for the
// members of a struct or the values of a map: Decoder does that. For a text type
// (encoding.TextUnmarshaler) the constraints apply to the text, which is input when
// it is a string, else the value's MarshalText, else the string itself.
//
// The constraint tags of the elements (items_gt and the like) are those of
// the element nodes, which Decoder and SetFromStrings check; ValidateValue does not
// look into a slice or a map for them.
//
// Constraint tags that do not suit the type are rejected when the type is
// compiled (Compile, CompileField), so a node that has constraints has valid ones.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) ValidateValue(v reflect.Value, input any, loc Loc) []ErrorDetail {
	node, nv, ok := unwrapValue(t, v)
	if !ok {
		return nil
	}
	if p := node.cons; p != nil {
		if e := p.checkValue(nv, input); e != nil {
			e.setInput(inputOrValue(input, nv))
			return []ErrorDetail{withLoc(loc, *e)}
		}
	}
	return t.ValidateHook(v, input, loc)
}

// ValidateHook calls the Validate methods of the value and returns their errors as a
// decoder does (see Validator), with Loc starting with loc. Constraints are not
// checked; see ValidateValue. v may be a pointer or an Opt, as in ValidateValue.
// For a slice or array the elements are validated first, each at Loc{..., i} with
// the element as input (input[i] when input is a []string or []any of the same
// length), and the Validate method of the slice type itself runs only if none of
// them failed. This is what a repeated query parameter needs after SetFromStrings,
// which checks the constraints of the elements but does not call Validate.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) ValidateHook(v reflect.Value, input any, loc Loc) []ErrorDetail {
	st := decState{prefix: loc}
	t.walkHooks(&st, v, orValueInput(input))
	return st.errs
}

// valueInput stands for "the input is the Go value itself": it is replaced by the
// value only when an error is built, so a value that passes costs no boxing.
var valueInput any = new(struct{ _ byte })

func orValueInput(input any) any {
	if input == nil {
		return valueInput
	}
	return input
}

func inputOrValue(input any, v reflect.Value) any {
	if input == nil || input == valueInput {
		if v.IsValid() && v.CanInterface() {
			return v.Interface()
		}
		return nil
	}
	return input
}

// unwrapValue looks through *T and Opt[T]; ok is false for a nil pointer and an Opt
// that is unset or null.
func unwrapValue(t *Type, v reflect.Value) (node *Type, inner reflect.Value, ok bool) {
	node = t
	for node.Kind == KindPtr || node.Kind == KindOpt {
		if node.Kind == KindPtr {
			if v.IsNil() {
				return nil, v, false
			}
			v = v.Elem()
		} else {
			acc, isOpt := optAccess(addrOf(v))
			if !isOpt || !acc.optHasValue() {
				return nil, v, false
			}
			v = reflect.ValueOf(acc.optValuePtr()).Elem()
		}
		node = node.Elem
	}
	return node, v, true
}

// walkHooks calls the Validate methods of the elements of v and then of v itself.
func (t *Type) walkHooks(st *decState, v reflect.Value, input any) {
	node, v, ok := unwrapValue(t, v)
	if !ok {
		return
	}
	if node.Kind == KindSlice || node.Kind == KindArray {
		before := len(st.errs)
		for i := 0; i < v.Len(); i++ {
			st.pushIdx(i)
			node.Elem.walkHooks(st, v.Index(i), elemInput(input, i))
			st.pop()
		}
		if len(st.errs) != before {
			return
		}
	}
	if node.Hooks.Validate {
		runValidateHook(st, addrOf(v), input)
	}
}

func elemInput(input any, i int) any {
	switch x := input.(type) {
	case []string:
		if i < len(x) {
			return x[i]
		}
	case []any:
		if i < len(x) {
			return x[i]
		}
	}
	return valueInput
}

func withLoc(loc Loc, e ErrorDetail) ErrorDetail {
	l := make(Loc, 0, len(loc)+len(e.Loc))
	l = append(l, loc...)
	e.Loc = append(l, e.Loc...)
	return e
}

// addrOf returns v itself when it is addressable and an addressable copy otherwise.
func addrOf(v reflect.Value) reflect.Value {
	if v.CanAddr() {
		return v
	}
	c := reflect.New(v.Type()).Elem()
	c.Set(v)
	return c
}

var (
	timeType = reflect.TypeFor[time.Time]()
	urlType  = reflect.TypeFor[url.URL]()
)

// checkValue checks a stored Go value of the plan's kind. textInput is what the text
// of a KindText value is read from, when it is a string. The error has no Input.
func (p *constraintPlan) checkValue(v reflect.Value, textInput any) *ErrorDetail {
	switch p.kind {
	case KindInt:
		return p.checkInt(pyIntOfInt64(v.Int()))
	case KindUint:
		return p.checkInt(pyIntOfUint64(v.Uint()))
	case KindFloat:
		return p.checkFloat(v.Float())
	case KindString:
		return p.checkString(v.String())
	case KindText:
		if s, ok := textInput.(string); ok {
			return p.checkString(s)
		}
		if s, ok := textOf(v); ok {
			return p.checkString(s)
		}
	case KindBytes:
		return p.checkBytes(v.Len())
	case KindTime:
		return p.checkTime(v.Convert(timeType).Interface().(time.Time))
	case KindDuration:
		return p.checkDuration(time.Duration(v.Int()))
	case KindURL:
		u := v.Convert(urlType).Interface().(url.URL)
		return p.checkURL(&u)
	case KindSlice:
		n := v.Len()
		if p.maxLen >= 0 && n > p.maxLen {
			return p.tooLong("List", n)
		}
		if p.minLen >= 0 && n < p.minLen {
			return p.tooShort("List", n)
		}
	case KindMap:
		n := v.Len()
		if p.maxLen >= 0 && n > p.maxLen {
			return p.tooLong("Dictionary", -1)
		}
		if p.minLen >= 0 && n < p.minLen {
			return p.tooShort("Dictionary", n)
		}
	case KindSet:
		n := v.Len()
		if p.maxLen >= 0 && n > p.maxLen {
			return p.tooLong("Set", -1)
		}
		if p.minLen >= 0 && n < p.minLen {
			return p.tooShort("Set", n)
		}
	}
	return nil
}

// textOf is the text of a value of a text type: its MarshalText (a value or pointer
// receiver), or the string itself when the type's kind is string.
func textOf(v reflect.Value) (string, bool) {
	if !v.CanInterface() {
		return "", false
	}
	if m, ok := addrOf(v).Addr().Interface().(encoding.TextMarshaler); ok {
		if b, err := m.MarshalText(); err == nil {
			return string(b), true
		}
	}
	if v.Kind() == reflect.String {
		return v.String(), true
	}
	return "", false
}
