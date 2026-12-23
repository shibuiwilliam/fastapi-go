package schema

import "reflect"

// This file is the connection of the union decoder to the values that come from
// strings (a query, header, cookie or path value, a form field): FastAPI hands them
// to the union's validator as a str, or as a list of str when a member is a
// sequence, and so do SetFromString and SetFromStrings (docs/design/union.md §5.7).

// decodeUnionInput validates in (a str or a []any of str) against the union node t
// and stores the result in dst. It returns every error of every member, each with
// the label of its member in the Loc. A definition error of the decoder is reported
// as one value_error.
func (t *Type) decodeUnionInput(dst reflect.Value, in any) []ErrorDetail {
	return unionInputDecoder(t, dst, in)
}

// unionInputDecoder is decodeUnionInput's implementation. It is a variable set by
// init because the decoders table (decode.go) reaches convertString, which reaches
// decodeUnionInput: a direct call would make an initialization cycle.
var unionInputDecoder func(t *Type, dst reflect.Value, in any) []ErrorDetail

func init() {
	unionInputDecoder = func(t *Type, dst reflect.Value, in any) []ErrorDetail {
		dec, err := t.Decoder()
		if err != nil {
			return []ErrorDetail{*errDetail("value_error", in, "error", err)}
		}
		return dec.Decode(dst, in, nil)
	}
}

// unionTakesList reports whether a member of the union is a sequence: a slice,
// array or set (behind a pointer or Opt as well). Such a union is the "scalar and
// sequence" shape of FastAPI (docs/design/union.md §8.1): its parameter takes every
// value of the source as a list.
func (t *Type) unionTakesList() bool {
	for _, m := range t.Members {
		for m.Kind == KindPtr || m.Kind == KindOpt {
			m = m.Elem
		}
		switch m.Kind {
		case KindSlice, KindArray, KindSet:
			return true
		}
	}
	return false
}
