package schema

import (
	"encoding"
	"encoding/json"
	"net/url"
	"reflect"
	"strconv"
	"time"
)

// defaultKind says what exclude_defaults compares a field with.
type defaultKind uint8

const (
	defNone  defaultKind = iota // the field has no default (required) or it cannot be read
	defNull                     // the default is null: an optional field without a default tag
	defValue                    // the default tag, converted to a value
)

// fieldDefault classifies the default of a model member (pydantic:
// FieldInfo.default). A member with a `default` tag has that value; a pointer,
// Opt or any member that is not required defaults to null; everything else is
// required. A default tag that cannot be converted to the member's type is
// treated like no default: the member is never omitted by exclude_defaults.
func fieldDefault(f *Field) (defaultKind, reflect.Value) {
	if isNullDefault(f) {
		return defNull, reflect.Value{}
	}
	if f.Meta.Default != nil {
		if v, ok := parseDefault(f.Type, *f.Meta.Default); ok {
			return defValue, v
		}
		return defNone, reflect.Value{}
	}
	if f.Required {
		return defNone, reflect.Value{}
	}
	switch f.Type.Kind {
	case KindPtr, KindOpt, KindAny:
		return defNull, reflect.Value{}
	}
	return defNone, reflect.Value{}
}

// parseDefault converts the raw text of a default tag into an addressable value
// of the type: scalars from their input text, composite types from JSON.
func parseDefault(t *Type, text string) (v reflect.Value, ok bool) {
	defer func() {
		if recover() != nil { // e.g. a model with an Opt member, whose decoder is not available here
			v, ok = reflect.Value{}, false
		}
	}()
	p := reflect.New(t.GoType)
	if !setFromText(p.Elem(), t, text) {
		return reflect.Value{}, false
	}
	return p.Elem(), true
}

var (
	typeTextUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()
)

func setFromText(dst reflect.Value, t *Type, text string) bool {
	switch t.Kind {
	case KindPtr:
		p := reflect.New(t.Elem.GoType)
		if !setFromText(p.Elem(), t.Elem, text) {
			return false
		}
		dst.Set(p)
		return true
	case KindOpt:
		a, ok := optAccess(dst)
		if !ok {
			return false
		}
		inner := reflect.ValueOf(a.optValuePtr()).Elem()
		if !setFromText(inner, t.Elem, text) {
			return false
		}
		a.optSetState(optValue)
		return true
	case KindUnion, KindSet:
		// the default is JSON, decoded by the field's own union decoder (smart mode,
		// or the field's discriminator), or by the set decoder (Go's json package
		// cannot read a map from an array), as the decoder converts it
		tree, err := ParseJSON([]byte(text))
		if err != nil {
			return false
		}
		dec, err := t.Decoder()
		if err != nil {
			return false
		}
		return dec.Decode(dst, tree, nil) == nil
	case KindURL:
		u, err := url.Parse(text)
		if err != nil {
			return false
		}
		dst.Set(reflect.ValueOf(*u))
		return true
	case KindDuration:
		d, err := time.ParseDuration(text)
		if err != nil {
			return false
		}
		dst.SetInt(int64(d))
		return true
	case KindTime, KindUUID, KindIP, KindPrefix, KindText:
		if dst.CanAddr() && dst.Addr().Type().Implements(typeTextUnmarshaler) {
			return dst.Addr().Interface().(encoding.TextUnmarshaler).UnmarshalText([]byte(text)) == nil
		}
	}
	switch dst.Kind() {
	case reflect.String:
		dst.SetString(text)
	case reflect.Bool:
		b, err := strconv.ParseBool(text)
		if err != nil {
			return false
		}
		dst.SetBool(b)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil || dst.OverflowInt(n) {
			return false
		}
		dst.SetInt(n)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		n, err := strconv.ParseUint(text, 10, 64)
		if err != nil || dst.OverflowUint(n) {
			return false
		}
		dst.SetUint(n)
	case reflect.Float32, reflect.Float64:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || dst.OverflowFloat(f) {
			return false
		}
		dst.SetFloat(f)
	default:
		if t.Kind == KindBytes {
			dst.SetBytes([]byte(text))
			return true
		}
		return dst.CanAddr() && json.Unmarshal([]byte(text), dst.Addr().Interface()) == nil
	}
	return true
}
