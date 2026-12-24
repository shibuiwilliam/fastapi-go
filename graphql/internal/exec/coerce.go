package exec

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/validator/core"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// Coercion of variables and arguments (docs/design/graphql.md 8.4.4, stage 1).
//
// Values come from two places: JSON (the variables) and the AST (the literals of
// a query), and both become the same canonical values: Int -> int64 (32-bit
// range), Float -> float64, String and ID -> string, Boolean -> bool, an enum ->
// the value of schema.Enum.EnumValues (string, int64, uint64 or float64), an input
// object -> *jsonx.Object keyed by the REST member names, a list -> []any (a
// single value becomes a list of one), JSON -> the value as parsed, Upload -> the
// value as the transport put it, any other scalar -> a string. A missing key means
// "not given"; null is nil. The wording of the errors is graphql-js's (variables.js,
// values.js, coerceInputValue.js, scalars.js).

const (
	minInt32 = -(1 << 31)
	maxInt32 = 1<<31 - 1
)

// inspect formats a value for an error message. graphql-js uses its own inspect;
// here the value is shown as compact JSON (docs/design/graphql.md 8.9).
func inspect(v any) string {
	b, err := jsonx.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// normalize converts the number types that a Go caller may put in a variables map
// to the ones the JSON parser makes.
func normalize(v any) any {
	switch x := v.(type) {
	case int:
		return int64(x)
	case int8:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case uint:
		return int64(x)
	case uint8:
		return int64(x)
	case uint16:
		return int64(x)
	case uint32:
		return int64(x)
	case uint64:
		if x > math.MaxInt64 {
			return new(big.Int).SetUint64(x)
		}
		return int64(x)
	case float32:
		return float64(x)
	case json.Number:
		if i, err := strconv.ParseInt(string(x), 10, 64); err == nil {
			return i
		}
		if f, err := strconv.ParseFloat(string(x), 64); err == nil {
			return f
		}
	case *big.Int:
		if x != nil && x.IsInt64() {
			return x.Int64()
		}
	}
	return v
}

// inputErr is one error of a variable; path is the position inside the value.
type inputErr func(path []any, value any, msg string)

func printPath(path []any) string {
	var b strings.Builder
	for _, p := range path {
		switch v := p.(type) {
		case int:
			b.WriteString("[" + strconv.Itoa(v) + "]")
		default:
			b.WriteString("." + fmt.Sprint(v))
		}
	}
	return b.String()
}

func didYouMean(sub string, suggestions []string) string {
	if len(suggestions) == 0 {
		return ""
	}
	if sub != "" {
		sub += " "
	}
	return " Did you mean " + sub + core.QuotedOrList(suggestions...) + "?"
}

// objectOf returns the entries of a JSON object in order.
func objectOf(v any) (keys []string, get func(string) (any, bool), ok bool) {
	switch o := v.(type) {
	case *jsonx.Object:
		if o == nil {
			return nil, nil, false
		}
		for k := range o.Keys() {
			keys = append(keys, k)
		}
		return keys, o.Get, true
	case map[string]any:
		for k := range o {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		return keys, func(k string) (any, bool) { v, ok := o[k]; return v, ok }, true
	}
	return nil, nil, false
}

// coerceInput converts the JSON value v to type t (graphql-js coerceInputValue).
// ok is false when an error was reported.
func (e *Engine) coerceInput(v any, t *tref, path []any, onErr inputErr) (any, bool) {
	v = normalize(v)
	if v == nil {
		if t.nonNull {
			onErr(path, v, fmt.Sprintf("Expected non-nullable type %q not to be null.", t.String()))
			return nil, false
		}
		return nil, true
	}
	if t.elem != nil {
		if list, ok := v.([]any); ok {
			out := make([]any, len(list))
			good := true
			for i, item := range list {
				cv, ok := e.coerceInput(item, t.elem, append(path[:len(path):len(path)], i), onErr)
				if !ok {
					good = false
				}
				out[i] = cv
			}
			return out, good
		}
		cv, ok := e.coerceInput(v, t.elem, path, onErr)
		if !ok {
			return nil, false
		}
		return []any{cv}, true
	}
	ti := t.ti
	switch ti.kind {
	case model.KindInputObject:
		keys, get, ok := objectOf(v)
		if !ok {
			onErr(path, v, fmt.Sprintf("Expected type %q to be an object.", ti.name))
			return nil, false
		}
		out := jsonx.NewObject()
		good := true
		for _, f := range ti.inFields {
			fv, present := get(f.name)
			if !present {
				if f.typ.nonNull && !f.hasDefault {
					onErr(path, v, fmt.Sprintf("Field %q of required type %q was not provided.", f.name, f.typ.String()))
					good = false
				}
				continue
			}
			cv, ok := e.coerceInput(fv, f.typ, append(path[:len(path):len(path)], f.name), onErr)
			if !ok {
				good = false
				continue
			}
			out.Set(f.alias, cv)
		}
		for _, k := range keys {
			if ti.inByName[k] == nil {
				names := make([]string, 0, len(ti.inFields))
				for _, f := range ti.inFields {
					names = append(names, f.name)
				}
				onErr(path, v, fmt.Sprintf("Field %q is not defined by type %q.", k, ti.name)+didYouMean("", core.SuggestionList(k, names)))
				good = false
			}
		}
		return out, good
	case model.KindEnum:
		s, ok := v.(string)
		if !ok {
			onErr(path, v, fmt.Sprintf("Enum %q cannot represent non-string value: %s.", ti.name, inspect(v)))
			return nil, false
		}
		ev := ti.enumByName[s]
		if ev == nil {
			onErr(path, v, fmt.Sprintf("Value %q does not exist in %q enum.", s, ti.name)+didYouMean("the enum value", core.SuggestionList(s, ti.enumNames)))
			return nil, false
		}
		return ev.Value, true
	case model.KindScalar:
		out, msg := scalarFromJSON(ti, v)
		if msg != "" {
			onErr(path, v, msg)
			return nil, false
		}
		return out, true
	}
	onErr(path, v, fmt.Sprintf("Type %q is not an input type.", ti.name))
	return nil, false
}

// scalarFromJSON is the parseValue of the scalars. msg is the error.
func scalarFromJSON(ti *typeInfo, v any) (out any, msg string) {
	if ti.builtin {
		switch ti.name {
		case "Int":
			switch x := v.(type) {
			case int64:
				if x < minInt32 || x > maxInt32 {
					return nil, "Int cannot represent non 32-bit signed integer value: " + inspect(v)
				}
				return x, ""
			case *big.Int:
				return nil, "Int cannot represent non 32-bit signed integer value: " + inspect(v)
			case float64:
				if x == math.Trunc(x) && !math.IsInf(x, 0) {
					if x < minInt32 || x > maxInt32 {
						return nil, "Int cannot represent non 32-bit signed integer value: " + inspect(v)
					}
					return int64(x), ""
				}
			}
			return nil, "Int cannot represent non-integer value: " + inspect(v)
		case "Float":
			switch x := v.(type) {
			case int64:
				return float64(x), ""
			case *big.Int:
				f, _ := new(big.Float).SetInt(x).Float64()
				if !math.IsInf(f, 0) {
					return f, ""
				}
			case float64:
				if !math.IsInf(x, 0) && !math.IsNaN(x) {
					return x, ""
				}
			}
			return nil, "Float cannot represent non numeric value: " + inspect(v)
		case "String":
			if s, ok := v.(string); ok {
				return s, ""
			}
			return nil, "String cannot represent a non string value: " + inspect(v)
		case "Boolean":
			if b, ok := v.(bool); ok {
				return b, ""
			}
			return nil, "Boolean cannot represent a non boolean value: " + inspect(v)
		case "ID":
			switch x := v.(type) {
			case string:
				return x, ""
			case int64:
				return strconv.FormatInt(x, 10), ""
			case *big.Int:
				return x.String(), ""
			case float64:
				if x == math.Trunc(x) && !math.IsInf(x, 0) && math.Abs(x) < 1e15 {
					return strconv.FormatInt(int64(x), 10), ""
				}
			}
			return nil, "ID cannot represent value: " + inspect(v)
		}
	}
	switch {
	case ti.isJSON, ti.isUpload:
		return v, ""
	}
	// A custom scalar (DateTime, UUID, ...): a JSON string. The format is checked by
	// the REST decoder in the second stage, so that the error is a pydantic one.
	if s, ok := v.(string); ok {
		return s, ""
	}
	return nil, ti.name + " cannot represent a non string value: " + inspect(v)
}

// variables ------------------------------------------------------------------

func varsGetter(raw any) func(string) (any, bool) {
	if raw == nil {
		return func(string) (any, bool) { return nil, false }
	}
	_, get, ok := objectOf(raw)
	if !ok {
		return func(string) (any, bool) { return nil, false }
	}
	return get
}

// coerceVariables is graphql-js getVariableValues. The result has the variables that
// have a value; a variable with no value and no default is absent.
func (e *Engine) coerceVariables(p *opPlan, raw any) (map[string]any, []*ResponseError) {
	get := varsGetter(raw)
	out := make(map[string]any, len(p.vars))
	var errs []*ResponseError
	add := func(def *ast.VariableDefinition, msg string) bool {
		if len(errs) >= maxVariableErrorCount {
			errs = append(errs, requestError(CodeBadUserInput, "Too many errors processing variables, error limit reached. Execution aborted."))
			return false
		}
		re := requestError(CodeBadUserInput, "%s", msg)
		if def.Position != nil {
			re.Locations = []Location{{Line: def.Position.Line, Column: def.Position.Column}}
		}
		errs = append(errs, re)
		return true
	}
	for i, def := range p.op.VariableDefinitions {
		t := p.vars[i]
		name := def.Variable
		v, present := get(name)
		if !present {
			switch {
			case def.DefaultValue != nil:
				cv, st := e.literal(def.DefaultValue, t, nil)
				if st != litOK {
					if !add(def, fmt.Sprintf("Variable \"$%s\" has an invalid default value %s.", name, def.DefaultValue.String())) {
						return nil, errs
					}
					continue
				}
				out[name] = cv
			case t.nonNull:
				if !add(def, fmt.Sprintf("Variable \"$%s\" of required type %q was not provided.", name, t.String())) {
					return nil, errs
				}
			}
			continue
		}
		if normalize(v) == nil && t.nonNull {
			if !add(def, fmt.Sprintf("Variable \"$%s\" of non-null type %q must not be null.", name, t.String())) {
				return nil, errs
			}
			continue
		}
		stop := false
		cv, ok := e.coerceInput(v, t, nil, func(path []any, value any, msg string) {
			if stop {
				return
			}
			prefix := fmt.Sprintf("Variable \"$%s\" got invalid value %s", name, inspect(value))
			if len(path) > 0 {
				prefix += fmt.Sprintf(" at %q", name+printPath(path))
			}
			if !add(def, prefix+"; "+msg) {
				stop = true
			}
		})
		if stop {
			return nil, errs
		}
		if ok {
			out[name] = cv
		}
	}
	if len(errs) > 0 {
		return nil, errs
	}
	return out, nil
}

// literals -------------------------------------------------------------------

type litStatus uint8

const (
	litOK      litStatus = iota
	litAbsent            // a variable without a value
	litInvalid           // the value does not match the type
)

// literal converts an AST value to type t (graphql-js valueFromAST). vars are the
// coerced variables of the operation.
func (e *Engine) literal(v *ast.Value, t *tref, vars map[string]any) (any, litStatus) {
	if v.Kind == ast.Variable {
		val, ok := vars[v.Raw]
		if !ok {
			if t.nonNull {
				return nil, litInvalid
			}
			return nil, litAbsent
		}
		if val == nil && t.nonNull {
			return nil, litInvalid
		}
		return val, litOK
	}
	if v.Kind == ast.NullValue {
		if t.nonNull {
			return nil, litInvalid
		}
		return nil, litOK
	}
	if t.elem != nil {
		if v.Kind == ast.ListValue {
			out := make([]any, 0, len(v.Children))
			for _, c := range v.Children {
				cv, st := e.literal(c.Value, t.elem, vars)
				switch st {
				case litAbsent:
					if t.elem.nonNull {
						return nil, litInvalid
					}
					cv = nil
				case litInvalid:
					return nil, litInvalid
				}
				out = append(out, cv)
			}
			return out, litOK
		}
		cv, st := e.literal(v, t.elem, vars)
		if st != litOK {
			return nil, litInvalid
		}
		return []any{cv}, litOK
	}
	ti := t.ti
	switch ti.kind {
	case model.KindInputObject:
		if v.Kind != ast.ObjectValue {
			return nil, litInvalid
		}
		out := jsonx.NewObject()
		for _, f := range ti.inFields {
			cv := v.Children.ForName(f.name)
			if cv == nil {
				if f.typ.nonNull && !f.hasDefault {
					return nil, litInvalid
				}
				continue
			}
			fv, st := e.literal(cv, f.typ, vars)
			switch st {
			case litInvalid:
				return nil, litInvalid
			case litAbsent:
				if f.typ.nonNull && !f.hasDefault {
					return nil, litInvalid
				}
				continue
			}
			out.Set(f.alias, fv)
		}
		for _, c := range v.Children {
			if ti.inByName[c.Name] == nil {
				return nil, litInvalid
			}
		}
		return out, litOK
	case model.KindEnum:
		if v.Kind != ast.EnumValue {
			return nil, litInvalid
		}
		ev := ti.enumByName[v.Raw]
		if ev == nil {
			return nil, litInvalid
		}
		return ev.Value, litOK
	case model.KindScalar:
		return e.scalarLiteral(ti, v, vars)
	}
	return nil, litInvalid
}

func (e *Engine) scalarLiteral(ti *typeInfo, v *ast.Value, vars map[string]any) (any, litStatus) {
	if ti.isJSON {
		cv, ok := e.jsonLiteral(v, vars)
		if !ok {
			return nil, litInvalid
		}
		return cv, litOK
	}
	if ti.isUpload {
		return nil, litInvalid
	}
	if ti.builtin {
		switch ti.name {
		case "Int":
			if v.Kind != ast.IntValue {
				return nil, litInvalid
			}
			n, err := strconv.ParseInt(v.Raw, 10, 64)
			if err != nil || n < minInt32 || n > maxInt32 {
				return nil, litInvalid
			}
			return n, litOK
		case "Float":
			if v.Kind != ast.IntValue && v.Kind != ast.FloatValue {
				return nil, litInvalid
			}
			f, err := strconv.ParseFloat(v.Raw, 64)
			if err != nil || math.IsInf(f, 0) {
				return nil, litInvalid
			}
			return f, litOK
		case "String":
			if v.Kind != ast.StringValue && v.Kind != ast.BlockValue {
				return nil, litInvalid
			}
			return v.Raw, litOK
		case "Boolean":
			if v.Kind != ast.BooleanValue {
				return nil, litInvalid
			}
			return v.Raw == "true", litOK
		case "ID":
			if v.Kind != ast.StringValue && v.Kind != ast.BlockValue && v.Kind != ast.IntValue {
				return nil, litInvalid
			}
			return v.Raw, litOK
		}
	}
	if v.Kind != ast.StringValue && v.Kind != ast.BlockValue {
		return nil, litInvalid
	}
	return v.Raw, litOK
}

// jsonLiteral converts a literal for the JSON scalar (graphql-js parseLiteral of an
// untyped scalar, graphql-scalars JSON).
func (e *Engine) jsonLiteral(v *ast.Value, vars map[string]any) (any, bool) {
	switch v.Kind {
	case ast.Variable:
		return vars[v.Raw], true
	case ast.NullValue:
		return nil, true
	case ast.IntValue:
		n, err := strconv.ParseInt(v.Raw, 10, 64)
		if err == nil {
			return n, true
		}
		b, ok := new(big.Int).SetString(v.Raw, 10)
		return b, ok
	case ast.FloatValue:
		f, err := strconv.ParseFloat(v.Raw, 64)
		return f, err == nil && !math.IsInf(f, 0)
	case ast.StringValue, ast.BlockValue, ast.EnumValue:
		return v.Raw, true
	case ast.BooleanValue:
		return v.Raw == "true", true
	case ast.ListValue:
		out := make([]any, 0, len(v.Children))
		for _, c := range v.Children {
			cv, ok := e.jsonLiteral(c.Value, vars)
			if !ok {
				return nil, false
			}
			out = append(out, cv)
		}
		return out, true
	case ast.ObjectValue:
		out := jsonx.NewObject()
		for _, c := range v.Children {
			cv, ok := e.jsonLiteral(c.Value, vars)
			if !ok {
				return nil, false
			}
			out.Set(c.Name, cv)
		}
		return out, true
	}
	return nil, false
}

// arguments ------------------------------------------------------------------

// coerceArgs is graphql-js getArgumentValues for a field. A value that was not
// given is absent from the result (the REST decoder applies the default of the
// tag); an error is the field's BAD_USER_INPUT.
func (e *Engine) coerceArgs(fi *fieldInfo, field *ast.Field, vars map[string]any) (map[string]any, error) {
	if len(fi.args) == 0 {
		return nil, nil
	}
	out := make(map[string]any, len(fi.args))
	for _, a := range fi.args {
		arg := field.Arguments.ForName(a.name)
		if arg == nil {
			if a.typ.nonNull && !a.hasDefault {
				return nil, argError("Argument %q of required type %q was not provided.", a.name, a.typ.String())
			}
			continue
		}
		v := arg.Value
		if v.Kind == ast.Variable {
			val, ok := vars[v.Raw]
			if !ok {
				if a.typ.nonNull && !a.hasDefault {
					return nil, argError("Argument %q of required type %q was not provided.", a.name, a.typ.String())
				}
				continue
			}
			if val == nil && a.typ.nonNull {
				return nil, argError("Argument %q of non-null type %q must not be null.", a.name, a.typ.String())
			}
			out[a.name] = val
			continue
		}
		if v.Kind == ast.NullValue {
			if a.typ.nonNull {
				return nil, argError("Argument %q of non-null type %q must not be null.", a.name, a.typ.String())
			}
			out[a.name] = nil
			continue
		}
		cv, st := e.literal(v, a.typ, vars)
		if st == litAbsent {
			continue
		}
		if st != litOK {
			return nil, argError("Argument %q has invalid value %s.", a.name, v.String())
		}
		out[a.name] = cv
	}
	return out, nil
}

func argError(format string, args ...any) error {
	return &Error{Message: fmt.Sprintf(format, args...), Extensions: map[string]any{"code": CodeBadUserInput}}
}

// translateLoc maps the member names that the REST decoder puts in the location of
// an argument error back to GraphQL names (the first two items are "args" and the
// argument name).
func (e *Engine) translateLoc(fi *fieldInfo, loc []any) {
	if len(loc) < 3 {
		return
	}
	name, _ := loc[1].(string)
	a := fi.argByName[name]
	if a == nil {
		return
	}
	t := a.typ
	for i := 2; i < len(loc); i++ {
		for t != nil && t.elem != nil {
			if _, isIdx := loc[i].(int); isIdx {
				t = t.elem
				break
			}
			return
		}
		if t == nil {
			return
		}
		if t.elem != nil {
			continue
		}
		if t.ti.kind != model.KindInputObject {
			return
		}
		key, ok := loc[i].(string)
		if !ok {
			return
		}
		f := t.ti.inByAlias[key]
		if f == nil {
			return
		}
		loc[i] = f.name
		t = f.typ
	}
}
