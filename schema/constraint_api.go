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
// min_length, max_length, pattern) and then its Validate method (pydantic: the
// constrained validators followed by an after validator). It returns every error
// found, with Loc starting with loc, or nil.
//
// input is what the errors report as their input: the raw value v was converted
// from (the string of a query parameter, the text of an environment variable), as
// pydantic reports the input and not the converted value. The Go value itself is
// used when input is nil.
//
// It checks the node t alone, looking through *T and Opt[T] (a nil pointer and an
// Opt that is unset or null pass, as pydantic's nullable does). It does not
// descend into the elements of a slice or map or the fields of a struct: Decoder
// does that. For a text type (encoding.TextUnmarshaler) the constraints apply to
// the text, which is input when it is a string and otherwise the type's
// MarshalText.
//
// Definition mistakes in the tags (a pattern that does not compile, a float bound
// on an integer) are reported by (*Type).Decoder; ValidateValue skips the
// constraints of a node that has one.
//
// This API is unstable: it is shaped by what the settings package and the
// parameter extraction (P2-06) need.
func (t *Type) ValidateValue(v reflect.Value, input any, loc Loc) []ErrorDetail {
	node := t
	for node.Kind == KindPtr || node.Kind == KindOpt {
		if node.Kind == KindPtr {
			if v.IsNil() {
				return nil
			}
			v = v.Elem()
		} else {
			acc, ok := optAccess(addrOf(v))
			if !ok || acc.optStateOf() != optValue {
				return nil
			}
			v = reflect.ValueOf(acc.optValuePtr()).Elem()
		}
		node = node.Elem
	}
	if input == nil && v.CanInterface() {
		input = v.Interface()
	}
	var errs []ErrorDetail
	if p := node.consPlan(); p != nil {
		if e := p.checkValue(v, input); e != nil {
			e.Input = input
			errs = append(errs, withLoc(loc, *e))
		}
	}
	if len(errs) == 0 && node.Hooks.Validate {
		var st decState
		st.prefix = loc
		runValidateHook(&st, addrOf(v), input)
		errs = append(errs, st.errs...)
	}
	return errs
}

// ValidateHook calls the Validate method of the value, if the type has one, and
// returns its errors as a decoder does (docs: Validator), with Loc starting with
// loc and input as their input (the value itself when nil). Constraints are not
// checked; see ValidateValue. v may be a pointer or an Opt, as in ValidateValue.
// This API is unstable.
func (t *Type) ValidateHook(v reflect.Value, input any, loc Loc) []ErrorDetail {
	node := t
	for node.Kind == KindPtr || node.Kind == KindOpt {
		if node.Kind == KindPtr {
			if v.IsNil() {
				return nil
			}
			v = v.Elem()
		} else {
			acc, ok := optAccess(addrOf(v))
			if !ok || acc.optStateOf() != optValue {
				return nil
			}
			v = reflect.ValueOf(acc.optValuePtr()).Elem()
		}
		node = node.Elem
	}
	if !node.Hooks.Validate {
		return nil
	}
	if input == nil && v.CanInterface() {
		input = v.Interface()
	}
	st := decState{prefix: loc}
	runValidateHook(&st, addrOf(v), input)
	return st.errs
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
		if v.CanAddr() {
			if m, ok := v.Addr().Interface().(encoding.TextMarshaler); ok {
				if b, err := m.MarshalText(); err == nil {
					return p.checkString(string(b))
				}
			}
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
	}
	return nil
}
