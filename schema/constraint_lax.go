package schema

import (
	"reflect"
)

// setStringChecked is setString for a node that has constraint tags and no enum tag:
// it converts the string s and checks the constraints in pydantic's order, so that a
// failing check is the error pydantic reports (the input of the error is s). dst is
// left as it was on failure.
//
// Integers and floats are checked before the range of the Go type: the range is one
// of the bounds of the plan (see constraint.go), merged with the tags'. The input is
// only put into an error when there is one, so that a value that passes costs no
// allocation for it.
func (t *Type) setStringChecked(dst reflect.Value, s string) *ErrorDetail {
	p := t.consPlan()
	if p == nil { // a definition mistake in the tags: Decoder reports it
		return t.convertString(dst, s)
	}
	switch t.Kind {
	case KindInt, KindUint:
		v, st := laxParseInt(s)
		if st != intOK {
			return intError(s, st)
		}
		if e := p.checkInt(pyIntOfLax(v, s)); e != nil {
			e.setInput(s)
			return e
		}
		if t.Kind == KindInt {
			i, _ := v.int64() // the plan includes the range of the type, so it fits
			dst.SetInt(i)
		} else {
			dst.SetUint(v.mag)
		}
	case KindFloat:
		f, ok := laxParseFloat(s)
		if !ok {
			return errDetail("float_parsing", s)
		}
		if e := p.checkFloat(f); e != nil {
			e.setInput(s)
			return e
		}
		dst.SetFloat(f)
	case KindString:
		if e := p.checkString(s); e != nil {
			e.setInput(s)
			return e
		}
		dst.SetString(s)
	case KindText:
		// the constraints are on the text, which is checked before the type reads it
		if e := p.checkString(s); e != nil {
			e.setInput(s)
			return e
		}
		return t.convertString(dst, s)
	case KindBytes:
		b, e := t.bytesString(s)
		if e != nil {
			return e
		}
		if e := p.checkBytes(len(b)); e != nil {
			e.setInput(s)
			return e
		}
		dst.SetBytes(b)
	case KindTime:
		tm, e := laxDateTime(s)
		if e != nil {
			return e
		}
		if e := p.checkTime(tm); e != nil {
			e.setInput(s)
			return e
		}
		setValue(dst, tm)
	case KindDuration:
		d, e := laxTimedelta(s)
		if e != nil {
			return e
		}
		if e := p.checkDuration(d); e != nil {
			e.setInput(s)
			return e
		}
		dst.SetInt(int64(d))
	case KindURL:
		u, e := laxURL(s)
		if e != nil {
			return e
		}
		if e := p.checkURL(u); e != nil {
			e.setInput(s)
			return e
		}
		setValue(dst, *u)
	default:
		tmp := reflect.New(t.GoType).Elem()
		if e := t.convertString(tmp, s); e != nil {
			return e
		}
		if e := p.checkValue(tmp, s); e != nil {
			e.setInput(s)
			return e
		}
		dst.Set(tmp)
	}
	return nil
}
