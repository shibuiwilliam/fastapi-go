package settings

import (
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Load builds a T from the environment and .env files (pydantic-settings:
// instantiating a BaseSettings subclass; Starlette: Config). T must be a
// struct. Fields are declared like the members of a model (docs/design/api.md
// section 4): constraint tags (ge, le, min_length, max_length, pattern, enum,
// multiple_of, ...) and default:"..." work as they do for parameters, and a
// field without a default (and not a pointer or schema.Opt) is required.
//
// Variable names: the field AdminEmail reads ADMIN_EMAIL (upper snake case,
// after Prefix, case insensitive unless CaseSensitive); a tag env:"NAME" or
// env:"NAME1,NAME2" gives the exact names (the first one that is set wins;
// env:"-" reads no variable). The sources, in decreasing priority, are Init
// values, the environment (Environ), then the EnvFile files (later files first),
// then the default tag.
//
// Values are converted with schema's lax string rules, so that "true", "1",
// "yes" and "on" are true, "PT1M30S" is a time.Duration, and so on. In
// addition:
//
//   - a slice or array takes a JSON array ("[1, 2]") or comma-separated items
//     (Starlette's CommaSeparatedStrings: "a, b, 'c d'"; an item may be quoted);
//   - a struct or map field takes a JSON object in its variable, and with
//     NestedDelimiter also one variable per member;
//   - Secret holds a value that is never printed.
//
// The settings are validated as a whole: Load returns every problem at once as
// a *schema.ValidationError, in the order of the fields, in pydantic's format
// (type, msg, input, ctx). The loc of an error starts with the name of the
// variable (ADMIN_EMAIL), followed by the names inside a nested value or the
// index in a list. A missing required field is type "missing" with the message
// "Field required"; its input is an empty map rather than the sources, so that
// no value of the environment is shown. A malformed default tag or an
// unsupported field type is a definition error, returned as a plain error.
// After the fields, T.Validate (schema.Validator) is called when it exists and
// no field failed. Load returns the zero T with an error. A field tagged
// json:"-" is not read, as it is not a member of the model in package schema.
//
// A mistake in the declaration (a default that does not convert, an env tag
// without a name, an Opt or an array of a composite type) is found before the
// environment is read and makes every Load of the type fail with a plain error.
//
// A validation error shows the offending input, as pydantic does. For a value
// whose type holds a Secret (a Secret, or a struct, slice, array, map or pointer
// with one inside, such as type APIKey struct{ settings.Secret }) the input and
// the text derived from it (a JSON syntax error, the error of a Validate
// method) are replaced by "**********", whatever the error, and RedactInputs
// does so for all fields. A Validate method of a type that holds a Secret should
// still keep the secret out of its messages.
//
// Load reads the environment on every call. Like FastAPI's get_settings with
// lru_cache, load once and share the result:
//
//	var getSettings = sync.OnceValues(func() (Settings, error) {
//		return settings.Load[Settings](settings.EnvFile(".env"))
//	})
func Load[T any](opts ...Option) (T, error) {
	var zero T
	v, err := loadType(reflect.TypeFor[T](), opts)
	if err != nil {
		return zero, err
	}
	return v.Interface().(T), nil
}

// loadType is Load for a reflect.Type of a struct; it returns the value.
func loadType(rt reflect.Type, opts []Option) (reflect.Value, error) {
	if rt.Kind() != reflect.Struct {
		return reflect.Value{}, fmt.Errorf("settings: Load[%v]: the type must be a struct", rt)
	}
	typ, err := schema.Compile(rt)
	if err != nil {
		return reflect.Value{}, fmt.Errorf("settings: %w", err)
	}
	// The definition is checked once per type, before the environment is read,
	// so that a mistake in a tag fails the same way on every machine.
	plan, err := planFor(rt, typ)
	if err != nil {
		return reflect.Value{}, err
	}
	cfg := newConfig(opts)
	fl := &filler{cfg: cfg, plan: plan}
	env := cfg.environ
	if !cfg.environSet {
		env = processEnviron()
	}
	fl.srcs = append(fl.srcs, newSource(env, cfg.caseSensitive))
	if len(cfg.files) > 0 {
		file, err := readDotenvFiles(cfg.files)
		if err != nil {
			return reflect.Value{}, err
		}
		if len(file) > 0 {
			fl.srcs = append(fl.srcs, newSource(file, cfg.caseSensitive))
		}
	}
	out := reflect.New(rt).Elem()
	errs := fl.fillFields(typ, out, fl.topGetter(), nil)
	if len(errs) == 0 {
		errs = fl.hook(typ, out, map[string]any{}, nil)
	}
	if len(errs) > 0 {
		return reflect.Value{}, schema.NewValidationError(errs...)
	}
	return out, nil
}

// Must is Load that panics when it fails, for the initialisation of a package
// variable or a main function (the panic value is the error):
//
//	var cfg = settings.Must[Settings](settings.EnvFile(".env"))
func Must[T any](opts ...Option) T {
	v, err := Load[T](opts...)
	if err != nil {
		panic(err)
	}
	return v
}

// namePlan is what Load derives from the field declarations once per type:
// the variable names and the keys of Init values.
type namePlan struct {
	names      []string // variable names in priority order (the derived name has no prefix yet)
	derived    bool     // names[0] is the derived name (the prefix applies)
	upper      string   // UPPER_SNAKE name of the field
	initKeys   []string // lower-case keys an Init value may use
	nestedKeys []string // keys of the field inside a nested value, as written (snake_case, then the env names)
	badTag     bool     // an env tag without a name
}

// typePlan is the result of analysing a settings type.
type typePlan struct {
	fields []namePlan
	err    error // a definition error found by the check
}

var planCache sync.Map // reflect.Type -> *typePlan

func planFor(rt reflect.Type, typ *schema.Type) ([]namePlan, error) {
	if v, ok := planCache.Load(rt); ok {
		p := v.(*typePlan)
		return p.fields, p.err
	}
	p := &typePlan{fields: make([]namePlan, len(typ.Fields))}
	for i, f := range typ.Fields {
		p.fields[i] = fieldPlan(rt.FieldByIndex(f.Index))
	}
	p.err = checkDefinition(typ)
	v, _ := planCache.LoadOrStore(rt, p)
	p = v.(*typePlan)
	return p.fields, p.err
}

func fieldPlan(sf reflect.StructField) namePlan {
	snake := reflectx.SnakeCase(sf.Name)
	p := namePlan{upper: strings.ToUpper(snake)}
	p.initKeys = []string{strings.ToLower(snake)}
	p.nestedKeys = []string{snake}
	if tag := sf.Tag.Get("env"); tag != "" {
		if tag != "-" {
			for _, n := range strings.Split(tag, ",") {
				if n = strings.TrimSpace(n); n != "" {
					p.names = append(p.names, n)
					p.initKeys = append(p.initKeys, strings.ToLower(n))
					p.nestedKeys = append(p.nestedKeys, n)
				}
			}
			p.badTag = len(p.names) == 0
		}
		return p
	}
	p.derived = true
	p.names = []string{p.upper}
	return p
}

// checkDefinition looks for mistakes that do not depend on the environment:
// default tags that do not convert, an env tag without a name, and types
// Load cannot fill (an Opt or an array of a composite type). They are errors of
// the program, so they fail the first Load on every machine.
func checkDefinition(typ *schema.Type) error {
	fl := &filler{cfg: &config{}, unchecked: true}
	var errs []error
	seen := map[reflect.Type]bool{}
	var walk func(t *schema.Type, path string)
	walk = func(t *schema.Type, path string) {
		switch t.Kind {
		case schema.KindStruct:
			if seen[t.GoType] {
				return
			}
			seen[t.GoType] = true
			for _, f := range t.Fields {
				sf := t.GoType.FieldByIndex(f.Index)
				fpath := path + "." + f.GoName
				if fieldPlan(sf).badTag {
					errs = append(errs, fmt.Errorf("settings: %s: the env tag %q has no variable name", fpath, sf.Tag.Get("env")))
				}
				if d := f.Meta.Default; d != nil {
					fv := reflect.New(f.Type.GoType).Elem()
					for _, e := range fl.fill(f.Type, fv, *d, nil) {
						errs = append(errs, fmt.Errorf("settings: %s: invalid default %q: %s (%s)", fpath, *d, e.Msg, e.Type))
					}
				}
				walk(f.Type, fpath)
			}
		case schema.KindOpt:
			if !isLeaf(t.Elem) {
				errs = append(errs, fmt.Errorf("settings: %s: %v: an Opt of a composite type is not supported", path, t.GoType))
				return
			}
			walk(t.Elem, path)
		case schema.KindArray:
			if !isLeaf(t.Elem) {
				errs = append(errs, fmt.Errorf("settings: %s: %v: an array of a composite type is not supported", path, t.GoType))
				return
			}
			walk(t.Elem, path)
		case schema.KindPtr, schema.KindSlice, schema.KindMap:
			walk(t.Elem, path)
		}
	}
	walk(typ, typ.GoType.String())
	return errors.Join(errs...)
}

// filler converts the sources into the destination struct and collects errors.
type filler struct {
	cfg  *config
	plan []namePlan
	srcs []*source // highest priority first
	// unchecked converts without constraints and Validate hooks: a default is
	// used as it is (pydantic: validate_default=False), and checking the
	// definition runs no user code.
	unchecked bool
}

// getter finds the node (a string, or a JSON-like tree) of a field, the name to
// use in loc, and whether it was found.
type getter func(i int, f *schema.Field, sf reflect.StructField) (node any, name string, found bool)

func (fl *filler) fillFields(t *schema.Type, dst reflect.Value, get getter, loc schema.Loc) []schema.ErrorDetail {
	var errs []schema.ErrorDetail
	for i, f := range t.Fields {
		fv, ok := f.Value(dst, true)
		if !ok {
			continue
		}
		sf := t.GoType.FieldByIndex(f.Index)
		node, name, found := get(i, f, sf)
		floc := appendLoc(loc, name)
		switch {
		case found:
			errs = append(errs, fl.fill(f.Type, fv, node, floc)...)
		case f.Meta.Default != nil:
			fl.fillDefault(f, fv, floc)
		case f.Required:
			d := schema.NewErrorDetail("missing", map[string]any{}, nil)
			d.Loc = floc
			errs = append(errs, d)
		}
	}
	return errs
}

// fillDefault converts a default tag. Defaults are not validated against the
// constraints (pydantic does not either). A default that does not convert was
// reported by checkDefinition, so errors cannot happen here.
func (fl *filler) fillDefault(f *schema.Field, fv reflect.Value, loc schema.Loc) {
	saved := fl.unchecked
	fl.unchecked = true
	fl.fill(f.Type, fv, *f.Meta.Default, loc)
	fl.unchecked = saved
}

func appendLoc(loc schema.Loc, elems ...any) schema.Loc {
	out := make(schema.Loc, 0, len(loc)+len(elems))
	out = append(out, loc...)
	return append(out, elems...)
}

func withLoc(e *schema.ErrorDetail, loc schema.Loc) schema.ErrorDetail {
	d := *e
	d.Loc = appendLoc(loc, e.Loc...)
	return d
}

func relocate(errs []schema.ErrorDetail, loc schema.Loc) []schema.ErrorDetail {
	for i := range errs {
		errs[i].Loc = appendLoc(loc, errs[i].Loc...)
	}
	return errs
}

func oneErr(typ string, input any, ctx map[string]any, loc schema.Loc) []schema.ErrorDetail {
	d := schema.NewErrorDetail(typ, input, ctx)
	d.Loc = appendLoc(loc)
	return []schema.ErrorDetail{d}
}

var secretType = reflect.TypeFor[Secret]()

var secretCache sync.Map // reflect.Type -> bool

// containsSecret reports whether a value of type t can hold a Secret: t is a
// Secret (or a struct embedding or having one, such as type APIKey struct{
// settings.Secret }), or a pointer, slice, array, map or struct of such types.
// Everything that is part of such a value is sensitive, so the errors of that
// value must not show what it came from.
func containsSecret(t reflect.Type) bool {
	if v, ok := secretCache.Load(t); ok {
		return v.(bool)
	}
	r := hasSecret(t, map[reflect.Type]bool{})
	secretCache.Store(t, r)
	return r
}

func hasSecret(t reflect.Type, seen map[reflect.Type]bool) bool {
	if t == secretType {
		return true
	}
	if seen[t] {
		return false
	}
	seen[t] = true
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Array:
		return hasSecret(t.Elem(), seen)
	case reflect.Map:
		return hasSecret(t.Key(), seen) || hasSecret(t.Elem(), seen)
	case reflect.Struct:
		for i := range t.NumField() {
			if hasSecret(t.Field(i).Type, seen) {
				return true
			}
		}
	}
	return false
}

// redact hides what an error of a value of type t could reveal when t holds a
// Secret (or with RedactInputs, for every type): the input, and the "error"
// of the ctx, which for a JSON syntax error or a Validate error can quote or
// derive from the input. The message is rendered again from the hidden ctx.
// The errors passed in are not modified in place beyond Input, Msg and Ctx
// of the copies the caller owns.
func (fl *filler) redact(t *schema.Type, errs []schema.ErrorDetail) []schema.ErrorDetail {
	if len(errs) == 0 || (!fl.cfg.redactAll && !containsSecret(t.GoType)) {
		return errs
	}
	for i := range errs {
		e := &errs[i]
		e.Input = secretMask
		if len(e.Ctx) == 0 {
			continue
		}
		ctx := make(map[string]any, len(e.Ctx))
		for k, v := range e.Ctx {
			ctx[k] = v
		}
		if _, known := schema.ErrorMessage(e.Type, ctx); !known {
			// an application-defined error type: its ctx and message are free text
			for k := range ctx {
				ctx[k] = secretMask
			}
			e.Ctx, e.Msg = ctx, secretMask
			continue
		}
		if _, ok := ctx["error"]; ok {
			ctx["error"] = secretMask
			e.Msg, _ = schema.ErrorMessage(e.Type, ctx)
		}
		e.Ctx = ctx
	}
	return errs
}

func (fl *filler) one(t *schema.Type, typ string, input any, ctx map[string]any, loc schema.Loc) []schema.ErrorDetail {
	return fl.redact(t, oneErr(typ, input, ctx, loc))
}

// setString converts text to the type of t. Constraint tags are checked by
// schema's conversion; a default is converted without them.
func (fl *filler) setString(t *schema.Type, dst reflect.Value, text string) *schema.ErrorDetail {
	if fl.unchecked {
		return t.SetFromStringUnchecked(dst, text)
	}
	return t.SetFromString(dst, text)
}

// hook calls the Validate method of the value in dst, when its type has one
// (pydantic: model_validator after), with the errors schema maps it to:
// value_error, a CustomError, a nested ValidationError, errors.Join. Where the
// value holds a Secret the message and ctx are hidden: the text of an error
// returned by Validate is the program's, and a validator that checks a secret
// can easily put it in the message. The hook runs only when the value and what it
// contains passed, and not for a default.
func (fl *filler) hook(t *schema.Type, dst reflect.Value, input any, loc schema.Loc) []schema.ErrorDetail {
	if fl.unchecked {
		return nil
	}
	return fl.redact(t, t.ValidateHook(dst, input, loc))
}

// checked runs the constraint tags and the hook of a composite value that was
// built element by element (schema checks a scalar when it converts it).
func (fl *filler) checked(t *schema.Type, dst reflect.Value, input any, loc schema.Loc) []schema.ErrorDetail {
	if fl.unchecked {
		return nil
	}
	return fl.redact(t, t.ValidateValue(dst, input, loc))
}

// fill converts node into dst. Errors carry loc.
func (fl *filler) fill(t *schema.Type, dst reflect.Value, node any, loc schema.Loc) []schema.ErrorDetail {
	return fl.fillNode(t, dst, node, loc)
}

func (fl *filler) fillNode(t *schema.Type, dst reflect.Value, node any, loc schema.Loc) []schema.ErrorDetail {
	if node == nil { // JSON null
		if t.Nullable() {
			return nil
		}
		return fl.one(t, typeErrorFor(t), nil, nil, loc)
	}
	switch t.Kind {
	case schema.KindPtr:
		tmp := reflect.New(t.Elem.GoType).Elem()
		if errs := fl.fill(t.Elem, tmp, node, loc); errs != nil {
			return errs
		}
		p := reflect.New(t.Elem.GoType)
		p.Elem().Set(tmp)
		dst.Set(p)
		return nil
	case schema.KindOpt:
		text, errType := scalarText(t, node)
		if errType != "" {
			return fl.one(t, errType, node, nil, loc)
		}
		if e := fl.setString(t, dst, text); e != nil {
			return fl.redact(t, []schema.ErrorDetail{withLoc(e, loc)})
		}
		return fl.hook(t, dst, text, loc)
	case schema.KindStruct:
		m, errs := fl.asObject(node, loc, t)
		if errs != nil {
			return errs
		}
		if errs := fl.fillFields(t, dst, nestedGetter(m, fl.cfg.caseSensitive), loc); errs != nil {
			return errs
		}
		return fl.hook(t, dst, m, loc)
	case schema.KindMap:
		return fl.fillMap(t, dst, node, loc)
	case schema.KindSlice, schema.KindArray:
		return fl.fillList(t, dst, node, loc)
	}
	// A scalar.
	if t.Kind == schema.KindAny && dst.Kind() == reflect.Interface {
		if _, isText := node.(string); !isText {
			dst.Set(reflect.ValueOf(node))
			return nil
		}
	}
	text, errType := scalarText(t, node)
	if errType != "" {
		return fl.one(t, errType, node, nil, loc)
	}
	if e := fl.setString(t, dst, text); e != nil {
		return fl.redact(t, []schema.ErrorDetail{withLoc(e, loc)})
	}
	return fl.hook(t, dst, text, loc)
}

// typeErrorFor is the error for a node whose shape does not fit a scalar type.
func typeErrorFor(t *schema.Type) string {
	for t.Kind == schema.KindPtr || t.Kind == schema.KindOpt {
		t = t.Elem
	}
	switch t.Kind {
	case schema.KindBool:
		return "bool_type"
	case schema.KindInt, schema.KindUint:
		return "int_type"
	case schema.KindFloat:
		return "float_type"
	}
	return "string_type"
}

// scalarText returns the text to convert for a scalar node, applying pydantic's
// rules for a Python value that came from JSON (pydantic-settings validates the
// decoded JSON in Python mode, so only a str is accepted where a str is wanted:
// a number is not turned into text). A string node is always taken as is (lax
// string conversion). When the node does not fit the type it returns the error
// type instead.
//
//   - str, bytes, UUID, IP, URL, text types: only a string;
//   - int: an integer; a float with a zero fraction; a bool (true is 1); a
//     float with a fraction is int_from_float;
//   - float: an integer, a float or a bool;
//   - bool: 0 or 1 (an integer or a float); another number is bool_parsing, and
//     a float with a fraction is bool_type;
//   - anything else (time, duration, enum, ...): a number or a bool as its text.
func scalarText(t *schema.Type, node any) (text string, errType string) {
	for t.Kind == schema.KindPtr || t.Kind == schema.KindOpt {
		t = t.Elem
	}
	if s, ok := node.(string); ok {
		return s, ""
	}
	var num string // the number or bool as text, "" for a composite
	isFloat, isBool := false, false
	switch v := node.(type) {
	case int64:
		num = strconv.FormatInt(v, 10)
	case *big.Int:
		num = v.String()
	case float64:
		if v > -1e21 && v < 1e21 {
			num = strconv.FormatFloat(v, 'f', -1, 64)
		} else {
			num = strconv.FormatFloat(v, 'g', -1, 64)
		}
		isFloat = true
	case bool:
		num, isBool = strconv.FormatBool(v), true
	default:
		return "", typeErrorFor(t)
	}
	frac := isFloat && strings.Contains(num, ".")
	switch t.Kind {
	case schema.KindString, schema.KindText, schema.KindBytes, schema.KindUUID, schema.KindIP, schema.KindPrefix, schema.KindURL, schema.KindDate, schema.KindTimeOfDay, schema.KindEmail, schema.KindWebURL:
		return "", "string_type"
	case schema.KindInt, schema.KindUint:
		switch {
		case isBool:
			return boolDigit(num), ""
		case frac:
			return "", "int_from_float"
		}
	case schema.KindFloat:
		if isBool {
			return boolDigit(num), ""
		}
	case schema.KindBool:
		switch {
		case isBool:
		case frac:
			return "", "bool_type"
		case num == "0" || num == "1":
			return num, ""
		default:
			return "", "bool_parsing"
		}
	}
	return num, ""
}

func boolDigit(b string) string {
	if b == "true" {
		return "1"
	}
	return "0"
}

// asObject returns the members of an object node: a JSON text from a variable,
// or a decoded object.
func (fl *filler) asObject(node any, loc schema.Loc, t *schema.Type) (map[string]any, []schema.ErrorDetail) {
	switch v := node.(type) {
	case map[string]any:
		return v, nil
	case string:
		doc, err := jsonx.Parse([]byte(v))
		if err != nil {
			return nil, fl.one(t, "json_invalid", v, map[string]any{"error": err.Error()}, loc)
		}
		if m, ok := doc.(map[string]any); ok {
			return m, nil
		}
		node = doc
	}
	if t.Kind == schema.KindStruct {
		name := t.Name.String()
		if name == "" {
			name = t.GoType.String()
		}
		return nil, fl.one(t, "model_type", node, map[string]any{"class_name": name}, loc)
	}
	return nil, fl.one(t, "dict_type", node, nil, loc)
}

func (fl *filler) fillMap(t *schema.Type, dst reflect.Value, node any, loc schema.Loc) []schema.ErrorDetail {
	m, errs := fl.asObject(node, loc, t)
	if errs != nil {
		return errs
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := reflect.MakeMapWithSize(t.GoType, len(m))
	for _, k := range keys {
		kv := reflect.New(t.Key.GoType).Elem()
		kloc := appendLoc(loc, k)
		if e := fl.setString(t.Key, kv, k); e != nil {
			errs = append(errs, fl.redact(t.Key, []schema.ErrorDetail{withLoc(e, kloc)})...)
			continue
		}
		vv := reflect.New(t.Elem.GoType).Elem()
		if es := fl.fill(t.Elem, vv, m[k], kloc); es != nil {
			errs = append(errs, es...)
			continue
		}
		out.SetMapIndex(kv, vv)
		// pydantic counts the entries it stores: at the first one beyond max_length
		// it stops and reports only too_long (the keys are taken in byte order,
		// where Python keeps the order of the document).
		if cs := t.Constraints; !fl.unchecked && cs != nil && cs.MaxLength != nil && out.Len() > *cs.MaxLength {
			return fl.one(t, "too_long", m, map[string]any{"field_type": "Dictionary", "max_length": *cs.MaxLength, "actual_length": nil}, loc)
		}
	}
	if errs != nil {
		return errs
	}
	dst.Set(out)
	return fl.checked(t, dst, m, loc)
}

// tooLong is the max_length check pydantic does before the items of a list
// are validated: a list that is too long reports only that error. The checks
// after the items are schema's (SetFromStrings, ValidateValue).
func (fl *filler) tooLong(t *schema.Type, n int, input any, loc schema.Loc) []schema.ErrorDetail {
	if fl.unchecked || t.Constraints == nil || t.Constraints.MaxLength == nil || n <= *t.Constraints.MaxLength {
		return nil
	}
	return fl.one(t, "too_long", input, map[string]any{"field_type": "List", "max_length": *t.Constraints.MaxLength, "actual_length": n}, loc)
}

// isLeaf reports whether values of t come from one text: not a struct, map,
// slice or array (looking through pointers and Opt).
func isLeaf(t *schema.Type) bool {
	for t.Kind == schema.KindPtr || t.Kind == schema.KindOpt {
		t = t.Elem
	}
	switch t.Kind {
	case schema.KindStruct, schema.KindMap, schema.KindSlice, schema.KindArray:
		return false
	}
	return true
}

func (fl *filler) fillList(t *schema.Type, dst reflect.Value, node any, loc schema.Loc) []schema.ErrorDetail {
	var items []any
	switch v := node.(type) {
	case []any:
		items = v
	case string:
		var errs []schema.ErrorDetail
		if items, errs = fl.splitList(t, v, loc); errs != nil {
			return errs
		}
	default:
		return fl.one(t, "list_type", node, nil, loc)
	}
	if t.Kind == schema.KindSlice {
		if e := fl.tooLong(t, len(items), items, loc); e != nil {
			return e
		}
	}
	if isLeaf(t.Elem) && (t.Kind == schema.KindArray || !slices.Contains(items, nil)) {
		ss := make([]string, len(items))
		var errs []schema.ErrorDetail
		for i, it := range items {
			s, errType := scalarText(t.Elem, it)
			if errType != "" {
				errs = append(errs, fl.one(t, errType, it, nil, appendLoc(loc, i))...)
			}
			ss[i] = s
		}
		if errs != nil {
			return errs
		}
		if fl.unchecked && t.Kind == schema.KindSlice {
			return fl.uncheckedSlice(t, dst, ss, loc)
		}
		if es := t.SetFromStrings(dst, ss); es != nil {
			return fl.redact(t, relocate(es, loc))
		}
		return fl.hook(t, dst, items, loc)
	}
	out := reflect.MakeSlice(t.GoType, len(items), len(items))
	var errs []schema.ErrorDetail
	for i, it := range items {
		errs = append(errs, fl.fill(t.Elem, out.Index(i), it, appendLoc(loc, i))...)
	}
	if errs != nil {
		return errs
	}
	dst.Set(out)
	return fl.checked(t, dst, items, loc)
}

// uncheckedSlice converts the elements of a default list without the constraints
// of the list itself, which SetFromStrings would check.
func (fl *filler) uncheckedSlice(t *schema.Type, dst reflect.Value, ss []string, loc schema.Loc) []schema.ErrorDetail {
	out := reflect.MakeSlice(t.GoType, len(ss), len(ss))
	var errs []schema.ErrorDetail
	for i, s := range ss {
		if e := t.Elem.SetFromStringUnchecked(out.Index(i), s); e != nil {
			errs = append(errs, fl.redact(t, []schema.ErrorDetail{withLoc(e, appendLoc(loc, i))})...)
		}
	}
	if errs != nil {
		return errs
	}
	dst.Set(out)
	return nil
}

// splitList splits the text of a list variable: a JSON array when it starts
// with "[", else comma-separated items.
func (fl *filler) splitList(t *schema.Type, s string, loc schema.Loc) ([]any, []schema.ErrorDetail) {
	if trimmed := strings.TrimSpace(s); strings.HasPrefix(trimmed, "[") {
		doc, err := jsonx.Parse([]byte(trimmed))
		if err != nil {
			return nil, fl.one(t, "json_invalid", s, map[string]any{"error": err.Error()}, loc)
		}
		arr, ok := doc.([]any)
		if !ok {
			return nil, fl.one(t, "list_type", doc, nil, loc)
		}
		return arr, nil
	}
	parts := splitCommaSeparated(s)
	items := make([]any, len(parts))
	for i, p := range parts {
		items[i] = p
	}
	return items, nil
}

// splitCommaSeparated splits s at commas like Starlette's CommaSeparatedStrings
// (shlex with "," as the only separator, in POSIX mode): single or double quotes
// group text and are removed, items are stripped, and an empty item that was not
// quoted is dropped. Backslash is an ordinary character. An unterminated quote
// is taken literally.
func splitCommaSeparated(s string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	flush := func() {
		if v := strings.TrimSpace(cur.String()); v != "" || quoted {
			out = append(out, v)
		}
		cur.Reset()
		quoted = false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch c {
		case ',':
			flush()
		case '"', '\'':
			if j := strings.IndexByte(s[i+1:], c); j >= 0 {
				cur.WriteString(s[i+1 : i+1+j])
				quoted = true
				i += j + 1
			} else {
				cur.WriteByte(c)
			}
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}
