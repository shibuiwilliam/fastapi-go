package model

import (
	"fmt"
	"math"
	"math/big"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

var integerString = regexp.MustCompile(`^-?(?:0|[1-9]\d*)$`)

// literal turns the text of a default tag into a GraphQL value literal for the
// Go type t (REST reads the same text: a scalar's input representation, or JSON
// for a composite type). It follows graphql-js astFromValue as printSchema uses
// it: a string for an ID that looks like an integer becomes an Int literal, an
// enum is written by name, a float has no trailing ".0".
func (st *state) literal(t reflect.Type, text, loc string) (string, bool) {
	lit, err := st.litText(t, text)
	if err != nil {
		st.errorf("%s: invalid default %q: %v", loc, text, err)
		return "", false
	}
	return lit, true
}

func (st *state) litText(t reflect.Type, text string) (string, error) {
	nullable := false
	for {
		if t.Kind() == reflect.Pointer {
			t, nullable = t.Elem(), true
			continue
		}
		if isOpt(t) {
			t, nullable = t.Field(0).Type, true
			continue
		}
		break
	}
	if nullable && text == "null" {
		return "null", nil
	}
	if st.isUpload(t) {
		return "", fmt.Errorf("an upload cannot have a default")
	}
	if st.isLeaf(t) {
		v, err := st.scalarFromText(t, text)
		if err != nil {
			return "", err
		}
		return st.litScalar(t, v)
	}
	v, err := jsonx.ParseOrdered([]byte(text))
	if err != nil {
		return "", fmt.Errorf("expected JSON: %v", err)
	}
	return st.litJSON(t, v)
}

// isLeaf reports whether t is written as a scalar literal whose default tag is
// the scalar's text.
func (st *state) isLeaf(t reflect.Type) bool {
	if _, ok := st.scalarFor(t); ok {
		n, _ := st.scalarFor(t)
		return n != "JSON"
	}
	if isEnum(t) {
		return true
	}
	if t.Kind() != reflect.Interface && reflect.PointerTo(t).Implements(textUnmarshaler) {
		return true
	}
	return kindScalarName(t.Kind()) != ""
}

func (st *state) scalarFromText(t reflect.Type, text string) (any, error) {
	if isEnum(t) {
		d := st.enum(t)
		if d == nil {
			return nil, fmt.Errorf("the enum %v is not valid", goName(t))
		}
		switch d.EnumValues[0].Value.(type) {
		case int64:
			return strconv.ParseInt(text, 10, 64)
		case uint64:
			return strconv.ParseUint(text, 10, 64)
		case float64:
			return strconv.ParseFloat(text, 64)
		}
		return text, nil
	}
	if n, ok := st.scalarFor(t); ok && n != "String" && n != "ID" {
		return text, nil // date, time, UUID ... : the text is the value
	}
	switch t.Kind() {
	case reflect.Bool:
		switch strings.ToLower(text) {
		case "true", "1", "yes", "on", "t", "y":
			return true, nil
		case "false", "0", "no", "off", "f", "n":
			return false, nil
		}
		return nil, fmt.Errorf("not a boolean")
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return strconv.ParseInt(text, 10, 64)
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return strconv.ParseUint(text, 10, 64)
	case reflect.Float32, reflect.Float64:
		return strconv.ParseFloat(text, 64)
	}
	return text, nil
}

// litScalar writes a scalar value (a bool, an integer, a float or a string, as
// JSON or the default tag gives it) as a literal of the GraphQL type of t.
func (st *state) litScalar(t reflect.Type, v any) (string, error) {
	if isEnum(t) {
		d := st.enum(t)
		if d == nil {
			return "", fmt.Errorf("the enum %v is not valid", goName(t))
		}
		for _, ev := range d.EnumValues {
			if enumEqual(ev.Value, v) {
				return ev.Name, nil
			}
		}
		return "", fmt.Errorf("%v is not a value of %s", v, d.Name)
	}
	name, _ := st.scalarFor(t)
	if name == "" {
		name = kindScalarName(t.Kind())
	}
	switch name {
	case "Boolean":
		if b, ok := v.(bool); ok {
			return strconv.FormatBool(b), nil
		}
		return "", fmt.Errorf("not a boolean")
	case "Int":
		switch n := v.(type) {
		case int64:
			return strconv.FormatInt(n, 10), nil
		case uint64:
			return strconv.FormatUint(n, 10), nil
		case float64:
			if n == math.Trunc(n) && math.Abs(n) < 1<<53 {
				return strconv.FormatInt(int64(n), 10), nil
			}
		}
		return "", fmt.Errorf("not an integer")
	case "Float":
		switch n := v.(type) {
		case int64:
			return strconv.FormatInt(n, 10), nil
		case uint64:
			return strconv.FormatUint(n, 10), nil
		case float64:
			if math.IsNaN(n) || math.IsInf(n, 0) {
				return "", fmt.Errorf("not a finite number")
			}
			return formatFloat(n), nil
		}
		return "", fmt.Errorf("not a number")
	case "ID":
		switch n := v.(type) {
		case string:
			if integerString.MatchString(n) {
				return n, nil
			}
			return printString(n), nil
		case int64:
			return strconv.FormatInt(n, 10), nil
		}
		return "", fmt.Errorf("not an ID")
	}
	if s, ok := v.(string); ok {
		return printString(s), nil
	}
	return "", fmt.Errorf("expected a string")
}

func enumEqual(canon, v any) bool {
	switch c := canon.(type) {
	case string:
		s, ok := v.(string)
		return ok && s == c
	case int64:
		switch n := v.(type) {
		case int64:
			return n == c
		case float64:
			return n == float64(c)
		}
	case uint64:
		switch n := v.(type) {
		case uint64:
			return n == c
		case int64:
			return n >= 0 && uint64(n) == c
		case float64:
			return n == float64(c)
		}
	case float64:
		switch n := v.(type) {
		case float64:
			return n == c
		case int64:
			return float64(n) == c
		}
	}
	return false
}

// litJSON writes a parsed JSON default (ordered objects) as a literal of the type of t.
func (st *state) litJSON(t reflect.Type, v any) (string, error) {
	for {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
			continue
		}
		if isOpt(t) {
			t = t.Field(0).Type
			continue
		}
		break
	}
	if v == nil {
		return "null", nil
	}
	switch {
	case isSet(t):
		return st.litList(t.Key(), v)
	case t.Kind() == reflect.Slice || t.Kind() == reflect.Array:
		if n, ok := st.scalarFor(t); ok && n == "JSON" {
			return litAny(v)
		}
		return st.litList(t.Elem(), v)
	case t.Kind() == reflect.Map || (t.Kind() == reflect.Interface) || st.isJSON(t):
		return litAny(v)
	case t.Kind() == reflect.Struct && !st.isLeaf(t):
		return st.litObject(t, v)
	case st.isLeaf(t):
		return st.litScalar(t, v)
	}
	return "", fmt.Errorf("a default of type %v is not supported", goName(t))
}

func (st *state) isJSON(t reflect.Type) bool {
	n, ok := st.scalarFor(t)
	return ok && n == "JSON"
}

func (st *state) litList(elem reflect.Type, v any) (string, error) {
	arr, ok := v.([]any)
	if !ok { // a single value is read as a list of one (spec: input coercion)
		arr = []any{v}
	}
	parts := make([]string, len(arr))
	for i, e := range arr {
		s, err := st.litJSON(elem, e)
		if err != nil {
			return "", fmt.Errorf("[%d]: %w", i, err)
		}
		parts[i] = s
	}
	return "[" + strings.Join(parts, ", ") + "]", nil
}

func (st *state) litObject(t reflect.Type, v any) (string, error) {
	obj, ok := v.(*jsonx.Object)
	if !ok {
		return "", fmt.Errorf("expected a JSON object for %s", goName(t))
	}
	def := st.inputObject(t)
	if def == nil {
		return "", fmt.Errorf("the input type %v is not valid", goName(t))
	}
	used := 0
	var parts []string
	for _, f := range def.InputFields {
		fv, ok := obj.Get(f.Alias)
		if !ok {
			continue
		}
		used++
		s, err := st.litJSON(f.GoType, fv)
		if err != nil {
			return "", fmt.Errorf("%s: %w", f.Alias, err)
		}
		parts = append(parts, f.Name+": "+s)
	}
	if used != obj.Len() {
		for k := range obj.Keys() {
			known := false
			for _, f := range def.InputFields {
				known = known || f.Alias == k
			}
			if !known {
				return "", fmt.Errorf("%s has no field %q", def.Name, k)
			}
		}
	}
	return "{" + strings.Join(parts, ", ") + "}", nil
}

// litAny writes any JSON value as a literal (the JSON scalar's default).
func litAny(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "null", nil
	case bool:
		return strconv.FormatBool(x), nil
	case string:
		return printString(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case *big.Int:
		return x.String(), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", fmt.Errorf("not a finite number")
		}
		return formatFloat(x), nil
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			s, err := litAny(e)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case *jsonx.Object:
		var parts []string
		for k, e := range x.All() {
			s, err := litAny(e)
			if err != nil {
				return "", err
			}
			parts = append(parts, k+": "+s)
		}
		return "{" + strings.Join(parts, ", ") + "}", nil
	}
	return "", fmt.Errorf("unsupported JSON value %T", v)
}

// formatFloat prints a float the way JavaScript's String(number) does (and
// graphql-js astFromValue then uses): no trailing ".0", exponent form only
// outside 1e-6 <= |f| < 1e21.
func formatFloat(f float64) string {
	if f == 0 {
		return "0"
	}
	a := math.Abs(f)
	if a >= 1e-6 && a < 1e21 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	mant, exp, _ := strings.Cut(s, "e")
	sign := exp[0]
	exp = strings.TrimLeft(exp[1:], "0")
	return mant + "e" + string(sign) + exp
}
