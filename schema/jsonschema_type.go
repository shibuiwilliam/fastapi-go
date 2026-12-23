package schema

import (
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// This file turns a *Type into a JSON Schema, following pydantic's
// GenerateJsonSchema method by method (the names of the originals are in the
// comments). The objects it builds are fresh: nothing is shared between two
// schemas, because Definitions rewrites the "$ref" values in place.

func newObj() *Object { return &Object{} }

func objOf(kv ...any) *Object {
	o := newObj()
	for i := 0; i+1 < len(kv); i += 2 {
		o.Set(kv[i].(string), kv[i+1])
	}
	return o
}

var nullSchemaKey = canonKey(objOf("type", "null"))

func isNullSchema(o *Object) bool {
	if o.Len() != 1 {
		return false
	}
	v, ok := o.Get("type")
	s, _ := v.(string)
	return ok && s == "null"
}

func getString(o *Object, key string) (string, bool) {
	v, ok := o.Get(key)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// typeSchema is generate_inner for a type: the schema of a value of t, not
// including what a field adds (default, title ...).
func (g *SchemaGenerator) typeSchema(t *Type, mode Mode) (*Object, error) {
	if t == nil {
		return nil, errors.New("the type is nil")
	}
	switch t.Kind {
	case KindPtr, KindOpt:
		// nullable_schema
		key := coreKey{t, mode}
		if g.busy[key] {
			return nil, recursionError(t)
		}
		g.busy[key] = true
		defer delete(g.busy, key)
		inner, err := g.typeSchema(t.Elem, mode)
		if err != nil {
			return nil, err
		}
		return g.nullable(inner), nil
	case KindStruct:
		if t.Name.Name != "" {
			return g.defRef(t, mode, g.structBody)
		}
	case KindEnum:
		return g.defRef(t, mode, g.enumBody)
	case KindSlice, KindArray, KindMap:
		// A named slice or map that contains itself (type Tree map[string]Tree) can only
		// be described by a reference to a definition, like a recursive model.
		if g.recursiveNamed(t) {
			return g.defRef(t, mode, g.body)
		}
	}
	key := coreKey{t, mode}
	if g.busy[key] {
		return nil, recursionError(t)
	}
	g.busy[key] = true
	defer delete(g.busy, key)
	return g.body(t, mode)
}

// recursiveNamed reports whether t is a named slice, array or map that reaches itself
// through pointers, slices, arrays and maps only (a struct or an Enum on the way
// is a definition of its own and ends the search).
func (g *SchemaGenerator) recursiveNamed(t *Type) bool {
	if t.Name.Name == "" {
		return false
	}
	if v, ok := g.recur[t]; ok {
		return v
	}
	target := t
	if t.Base != nil {
		target = t.Base
	}
	seen := map[*Type]bool{}
	var walk func(n *Type) bool
	walk = func(n *Type) bool {
		if n == nil || seen[n] {
			return false
		}
		seen[n] = true
		if n == target || n.Base == target {
			return true
		}
		switch n.Kind {
		case KindPtr, KindOpt, KindSlice, KindArray, KindMap:
			return walk(n.Elem) || walk(n.Key)
		}
		return false
	}
	r := walk(t.Elem) || walk(t.Key)
	g.recur[t] = r
	return r
}

func recursionError(t *Type) error {
	return fmt.Errorf("the type %v contains itself without passing through a named struct, "+
		"so its schema would be infinite", t.GoType)
}

// nullable is nullable_schema: the inner schema, or anyOf [inner, null].
func (g *SchemaGenerator) nullable(inner *Object) *Object {
	if isNullSchema(inner) {
		return inner
	}
	members := []*Object{inner, objOf("type", "null")}
	if g.cfg.mut.reverseAnyOf {
		members[0], members[1] = members[1], members[0]
	}
	return flattenedAnyOf(members)
}

// flattenedAnyOf is get_flattened_anyof: the members of a member that is only an
// anyOf are spliced in, equal members are dropped (the first stays), and a single
// member is the schema itself.
func flattenedAnyOf(schemas []*Object) *Object {
	var members []*Object
	for _, s := range schemas {
		if a, ok := s.Get("anyOf"); ok && s.Len() == 1 {
			if l, ok := a.([]any); ok {
				for _, m := range l {
					if mo, ok := m.(*Object); ok {
						members = append(members, mo)
					}
				}
				continue
			}
		}
		members = append(members, s)
	}
	seen := map[string]bool{}
	var uniq []any
	var last *Object
	for _, m := range members {
		k := canonKey(m)
		if seen[k] {
			continue
		}
		seen[k] = true
		uniq = append(uniq, m)
		last = m
	}
	if len(uniq) == 1 {
		return last
	}
	return objOf("anyOf", uniq)
}

// body is the schema of a type that is not a definition, with the JSON Schema hooks
// of the type applied.
func (g *SchemaGenerator) body(t *Type, mode Mode) (*Object, error) {
	return g.withHooks(t, mode, g.builtin)
}

// withHooks applies JSONSchemaer and JSONSchemaExtender to the schema build produces
// for t.
func (g *SchemaGenerator) withHooks(t *Type, mode Mode, build func(*Type, Mode) (*Object, error)) (*Object, error) {
	replace, extend := jsonSchemaHooks(t)
	var o *Object
	if replace != nil {
		m, err := callSchemaHook(func() map[string]any { return replace.JSONSchema(mode) })
		if err == nil {
			o, err = ingestSchema(m)
		}
		if err != nil {
			return nil, fmt.Errorf("JSONSchema of %v: %w", t.GoType, err)
		}
	} else {
		var err error
		if o, err = build(t, mode); err != nil {
			return nil, err
		}
	}
	if extend != nil {
		m, err := callSchemaHook(func() map[string]any { return extend.JSONSchemaExtra(mode) })
		var x *Object
		if err == nil {
			x, err = ingestSchema(m)
		}
		if err != nil {
			return nil, fmt.Errorf("JSONSchemaExtra of %v: %w", t.GoType, err)
		}
		for k, v := range x.All() {
			o.Set(k, v)
		}
	}
	return o, nil
}

// callSchemaHook runs a hook and reports a panic in it as an error: the schema is
// generated at Build time, where a mistake in a hook is a definition error.
func callSchemaHook(f func() map[string]any) (m map[string]any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panicked: %v", r)
		}
	}()
	return f(), nil
}

// ingestSchema copies the value a hook returned into fresh Objects: a map becomes an
// Object with its keys in sorted order, an *Object is copied, and anything else
// that is not a JSON scalar or list goes through encoding/json.
func ingestSchema(m map[string]any) (*Object, error) {
	if m == nil {
		return newObj(), nil
	}
	v, err := ingestValue(m, 0)
	if err != nil {
		return nil, err
	}
	return v.(*Object), nil
}

// maxIngestDepth bounds the nesting of a value a hook returns (a map that contains
// itself would otherwise never end).
const maxIngestDepth = 128

func ingestValue(v any, depth int) (any, error) {
	if depth > maxIngestDepth {
		return nil, fmt.Errorf("the value is nested deeper than %d levels (does it contain itself?)", maxIngestDepth)
	}
	switch x := v.(type) {
	case nil, bool, string, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64,
		float32, float64, *big.Int:
		return x, nil
	case *Object:
		if x == nil {
			return nil, nil
		}
		o := newObj()
		for k, e := range x.All() {
			c, err := ingestValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(k, c)
		}
		return o, nil
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		o := newObj()
		for _, k := range keys {
			c, err := ingestValue(x[k], depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(k, c)
		}
		return o, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			c, err := ingestValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	}
	b, err := jsonx.Marshal(v)
	if err != nil {
		return nil, err
	}
	return jsonx.ParseOrdered(b)
}

// builtin is the schema the structure of a type gives it.
func (g *SchemaGenerator) builtin(t *Type, mode Mode) (*Object, error) {
	if t.Literal != nil {
		return literalSchema(t.Literal), nil
	}
	cs := t.Constraints
	if cs == nil {
		cs = &reflectx.Constraints{}
	}
	switch t.Kind {
	case KindAny:
		return newObj(), nil
	case KindBool:
		return objOf("type", "boolean"), nil
	case KindInt, KindUint:
		o := objOf("type", "integer")
		g.numeric(o, t, cs)
		return o, nil
	case KindFloat:
		o := objOf("type", "number")
		g.numeric(o, t, cs)
		return o, nil
	case KindString, KindText:
		o := objOf("type", "string")
		lengths(o, cs, "minLength", "maxLength")
		if cs.Pattern != nil {
			o.Set("pattern", *cs.Pattern)
		}
		return o, nil
	case KindBytes:
		o := objOf("type", "string")
		switch {
		case g.cfg.fastapiBytes:
			// fastapi/_compat/v2.py: the mode of the direction decides contentEncoding
			o.Set("contentMediaType", "application/octet-stream")
			bm := t.ValBytes
			if mode == ModeSerialization {
				bm = t.SerBytes
			}
			if bm == BytesBase64 {
				o.Set("contentEncoding", "base64")
			}
		case t.SerBytes == BytesBase64:
			o.Set("format", "base64url") // pydantic: ser_json_bytes decides, in both modes
		default:
			o.Set("format", "binary")
		}
		lengths(o, cs, "minLength", "maxLength")
		return o, nil
	case KindTime:
		return objOf("type", "string", "format", "date-time"), nil
	case KindEmail:
		return objOf("type", "string", "format", "email"), nil
	case KindWebURL:
		o := objOf("type", "string", "format", "uri", "minLength", 1)
		if t.GoType == typeHTTPURL {
			o.Set("maxLength", httpURLMaxLength)
		}
		return o, nil
	case KindDate:
		return objOf("type", "string", "format", "date"), nil
	case KindTimeOfDay:
		return objOf("type", "string", "format", "time"), nil
	case KindDuration:
		return objOf("type", "string", "format", "duration"), nil
	case KindUUID:
		return objOf("type", "string", "format", "uuid"), nil
	case KindIP:
		return objOf("type", "string", "format", "ipvanyaddress"), nil
	case KindPrefix:
		return objOf("type", "string", "format", "ipvanynetwork"), nil
	case KindURL:
		o := objOf("type", "string", "format", "uri", "minLength", 1)
		lengths(o, cs, "minLength", "maxLength")
		return o, nil
	case KindSlice:
		return g.listSchema(t, mode, cs)
	case KindSet:
		o, err := g.listSchema(t, mode, cs)
		if err != nil {
			return nil, err
		}
		o.Set("uniqueItems", true)
		return o, nil
	case KindArray:
		return g.arraySchema(t, mode)
	case KindMap:
		return g.mapSchema(t, mode, cs)
	case KindStruct: // an unnamed struct: described in place
		return g.structSchema(t, mode)
	case KindUnion:
		return g.unionSchema(t, mode)
	}
	return nil, fmt.Errorf("no JSON Schema for the kind %v", t.Kind)
}

// lengths is update_with_validations for min_length / max_length.
func lengths(o *Object, cs *reflectx.Constraints, minKey, maxKey string) {
	if cs.MinLength != nil {
		o.Set(minKey, *cs.MinLength)
	}
	if cs.MaxLength != nil {
		o.Set(maxKey, *cs.MaxLength)
	}
}

// numeric is update_with_validations(ValidationsMapping.numeric) for int_schema and
// float_schema: multipleOf, maximum (le), minimum (ge), exclusiveMaximum (lt) and
// exclusiveMinimum (gt), in that order, with the number as written in the tag.
func (g *SchemaGenerator) numeric(o *Object, t *Type, cs *reflectx.Constraints) {
	integer := t.Kind == KindInt || t.Kind == KindUint
	// The bounds are written as they are in the tag: pydantic keeps `ge=1.0` of an int
	// as 1.0 (the validator reads it as the integer 1; the schema says what was written).
	val := func(_ string, n *reflectx.Number) any {
		if n.IsInt {
			return n.Int
		}
		return n.Float
	}
	if cs.MultipleOf != nil {
		o.Set("multipleOf", val("multiple_of", cs.MultipleOf))
	}
	le, ge := anyOrNil(cs.Le, "le", val), anyOrNil(cs.Ge, "ge", val)
	if g.cfg.intRanges && integer {
		lo, hi := intRange(t)
		if le == nil || boundBeyond(le, hi, true) {
			le = hi
		}
		if ge == nil || boundBeyond(ge, lo, false) {
			ge = lo
		}
	}
	if le != nil {
		o.Set("maximum", le)
	}
	if ge != nil {
		o.Set("minimum", ge)
	}
	if cs.Lt != nil {
		o.Set("exclusiveMaximum", val("lt", cs.Lt))
	}
	if cs.Gt != nil {
		o.Set("exclusiveMinimum", val("gt", cs.Gt))
	}
}

func anyOrNil(n *reflectx.Number, tag string, val func(string, *reflectx.Number) any) any {
	if n == nil {
		return nil
	}
	return val(tag, n)
}

// intRange is the range of the Go integer type as JSON numbers.
func intRange(t *Type) (lo, hi any) {
	if t.Kind == KindInt {
		return minInt64(t.Bits), maxInt64(t.Bits)
	}
	return uint64(0), maxUint64(t.Bits)
}

// boundBeyond reports whether the user's bound b is looser than the type's limit
// (above it for an upper bound, below it for a lower one), in which case the type's
// range is the tighter one.
func boundBeyond(b, limit any, upper bool) bool {
	x, y := toBig(b), toBig(limit)
	if x == nil || y == nil {
		return false
	}
	c := x.Cmp(y)
	if upper {
		return c > 0
	}
	return c < 0
}

func toBig(v any) *big.Int {
	switch x := v.(type) {
	case int64:
		return big.NewInt(x)
	case uint64:
		return new(big.Int).SetUint64(x)
	case *big.Int:
		return x
	case float64:
		b, _ := new(big.Float).SetFloat64(x).Int(nil)
		return b
	}
	return nil
}

// literalSchema is literal_schema: const for one member, enum for several, and a
// type when the members agree on one.
func literalSchema(members []any) *Object {
	o := newObj()
	if len(members) == 1 {
		o.Set("const", members[0])
	} else {
		o.Set("enum", append([]any(nil), members...))
	}
	if typ := commonJSONType(members); typ != "" {
		o.Set("type", typ)
	}
	return o
}

func commonJSONType(members []any) string {
	typ := ""
	for _, m := range members {
		var t string
		switch m.(type) {
		case string:
			t = "string"
		case int64, uint64, int:
			t = "integer"
		case float64:
			t = "number"
		case bool:
			t = "boolean"
		default:
			return ""
		}
		if typ != "" && t != typ {
			return ""
		}
		typ = t
	}
	return typ
}

// listSchema is list_schema.
func (g *SchemaGenerator) listSchema(t *Type, mode Mode, cs *reflectx.Constraints) (*Object, error) {
	items, err := g.typeSchema(t.Elem, mode)
	if err != nil {
		return nil, err
	}
	o := objOf("type", "array", "items", items)
	lengths(o, cs, "minItems", "maxItems")
	return o, nil
}

// maxPrefixItems is the longest array that is described item by item (tuple_schema:
// prefixItems), and maxPrefixNodes the size of the schema that describes it (items
// times the nodes of one item). A longer array, or a nested one that would make a
// bigger schema, is a list with exactly that many items.
const (
	maxPrefixItems = 1024
	maxPrefixNodes = 4096
)

// countNodes is the number of Objects and lists in v.
func countNodes(v any) int {
	switch x := v.(type) {
	case *Object:
		n := 1
		for _, e := range x.All() {
			n += countNodes(e)
		}
		return n
	case []any:
		n := 1
		for _, e := range x {
			n += countNodes(e)
		}
		return n
	}
	return 0
}

// arraySchema is tuple_schema for a fixed-length Go array (a tuple of N equal types).
func (g *SchemaGenerator) arraySchema(t *Type, mode Mode) (*Object, error) {
	elem, err := g.typeSchema(t.Elem, mode)
	if err != nil {
		return nil, err
	}
	o := objOf("type", "array")
	if t.Len > maxPrefixItems || t.Len*max(countNodes(elem), 1) > maxPrefixNodes {
		o.Set("items", elem)
		o.Set("minItems", t.Len)
		o.Set("maxItems", t.Len)
		return o, nil
	}
	if t.Len > 0 {
		items := make([]any, t.Len)
		items[0] = elem
		for i := 1; i < t.Len; i++ {
			items[i] = elem.Clone()
		}
		o.Set("prefixItems", items)
	}
	o.Set("minItems", t.Len)
	o.Set("maxItems", t.Len)
	return o, nil
}

// mapSchema is _common_dict_schema.
func (g *SchemaGenerator) mapSchema(t *Type, mode Mode, cs *reflectx.Constraints) (*Object, error) {
	o := objOf("type", "object")
	keys, err := g.typeSchema(t.Key, mode)
	if err != nil {
		return nil, err
	}
	var keysPattern any
	if _, isRef := keys.Get("$ref"); !isRef {
		if p, ok := keys.Get("pattern"); ok {
			keysPattern = p
			keys.Delete("pattern")
		}
		keys.Delete("title")
	}
	values, err := g.typeSchema(t.Elem, mode)
	if err != nil {
		return nil, err
	}
	values.Delete("title")
	switch {
	case values.Len() > 0 || keysPattern != nil:
		if keysPattern == nil {
			o.Set("additionalProperties", values)
		} else {
			o.Set("patternProperties", objOf(keysPattern.(string), values))
		}
	default:
		o.Set("additionalProperties", true)
	}
	_, isRef := keys.Get("$ref")
	if typ, _ := getString(keys, "type"); (typ == "string" && keys.Len() > 1) || isRef {
		keys.Delete("type")
		o.Set("propertyNames", keys)
	}
	lengths(o, cs, "minProperties", "maxProperties")
	return o, nil
}

// enumBody is the definition of an Enum type (enum_schema).
func (g *SchemaGenerator) enumBody(t *Type, mode Mode) (*Object, error) {
	return g.withHooks(t, mode, func(t *Type, _ Mode) (*Object, error) {
		o := objOf("title", g.cfg.namer.Title(t))
		vals := make([]any, len(t.Enum.Values))
		for i, v := range t.Enum.Values {
			vals[i] = v.Value
		}
		o.Set("enum", vals)
		switch t.Enum.Base {
		case KindString:
			o.Set("type", "string")
		case KindInt, KindUint:
			o.Set("type", "integer")
		case KindFloat:
			o.Set("type", "number")
		}
		return o, nil
	})
}

// structBody is the definition of a model (model_schema, model_fields_schema,
// _update_class_schema).
func (g *SchemaGenerator) structBody(t *Type, mode Mode) (*Object, error) {
	return g.withHooks(t, mode, g.structSchema)
}

func (g *SchemaGenerator) structSchema(t *Type, mode Mode) (*Object, error) {
	props := newObj()
	var required []any
	for _, f := range t.Fields {
		fs, err := g.fieldSchema(f, mode, true)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", f.GoName, err)
		}
		props.Set(f.Name, fs)
		if f.Required {
			required = append(required, f.Name)
		}
	}
	o := objOf("type", "object", "properties", props)
	if len(required) > 0 && !g.cfg.mut.noRequired {
		o.Set("required", required)
	}
	cfg := &t.Config
	switch {
	case cfg.Title != nil:
		o.Set("title", *cfg.Title)
	case t.Name.Name != "":
		o.Set("title", g.cfg.namer.Title(t))
	}
	if cfg.Description != nil {
		o.Set("description", *cfg.Description)
	}
	switch cfg.Extra {
	case reflectx.ExtraForbid:
		o.Set("additionalProperties", false)
	case reflectx.ExtraAllow:
		o.Set("additionalProperties", true)
	}
	if len(cfg.Examples) > 0 {
		ex, err := jsonx.ParseOrdered(cfg.Examples)
		if err != nil {
			return nil, fmt.Errorf("the examples tag: %w", err)
		}
		o.Set("examples", ex)
	}
	return o, nil
}

// fieldSchema is the schema of a struct member (the schema of its type, the default,
// and the keywords that the field's metadata adds). With byName, a field whose schema
// has no title of its own gets one made from its name
// (_named_required_fields_schema).
func (g *SchemaGenerator) fieldSchema(f *Field, mode Mode, byName bool) (*Object, error) {
	ft := f.Type
	if f.optRejectsNull() {
		ft = ft.Elem // an Opt with a default that is not null is documented as T
	}
	s, err := g.typeSchema(ft, mode)
	if err != nil {
		return nil, err
	}
	// the json_schema_updates of the field (pydantic: _common_field_schema)
	m := &f.Meta
	if m.Title != nil {
		s.Set("title", *m.Title)
	}
	if m.Description != nil {
		s.Set("description", *m.Description)
	}
	if m.Deprecated {
		s.Set("deprecated", true)
	}
	if len(m.Examples) > 0 {
		ex, err := jsonx.ParseOrdered(m.Examples)
		if err != nil {
			return nil, fmt.Errorf("the examples tag: %w", err)
		}
		s.Set("examples", ex)
	}
	// json_schema_extra={"format": ...}
	if m.Format != nil {
		s.Set("format", *m.Format)
	}
	// default_schema. pydantic's order of the keys is the metadata updates (title,
	// description, deprecated, examples, the json_schema_extra format), then default;
	// the order shows in the roots that FastAPI puts into the document unsorted.
	if d, ok, err := g.fieldDefault(f); err != nil {
		return nil, err
	} else if ok {
		s.Set("default", d)
	}
	if byName {
		if _, has := s.Get("title"); !has && g.titleShouldBeSet(f.Type) {
			s.Set("title", titleFromFieldName(f.Name))
		}
		g.handleRefOverrides(s)
	}
	return s, nil
}

// titleShouldBeSet is field_title_should_be_set: a field gets a title from its name
// unless its schema is a reference (a model or an enum), which has its own.
func (g *SchemaGenerator) titleShouldBeSet(t *Type) bool {
	for t.Kind == KindPtr || t.Kind == KindOpt {
		t = t.Elem
	}
	switch t.Kind {
	case KindEnum:
		return false
	case KindStruct:
		return t.Name.Name == ""
	case KindSlice, KindArray, KindMap:
		return !g.recursiveNamed(t) // a recursive one is a reference
	}
	return true
}

// handleRefOverrides is handle_ref_overrides: a sibling of "$ref" that says what the
// referenced definition says is dropped. A definition that is still being built (a
// recursive reference) is not known yet, and nothing is dropped.
func (g *SchemaGenerator) handleRefOverrides(s *Object) {
	ref, ok := getString(s, "$ref")
	if !ok {
		return
	}
	def := g.defs[g.byRef[ref]]
	if def == nil {
		return
	}
	var drop []string
	for k, v := range s.All() {
		if k == "$ref" {
			continue
		}
		if dv, ok := def.Get(k); ok && canonKey(dv) == canonKey(v) {
			drop = append(drop, k)
		}
	}
	for _, k := range drop {
		s.Delete(k)
	}
}

// fieldDefault returns the default of a field as JSON (encode_default): the default
// tag, converted to the field's type and serialized, or null for a pointer or Opt
// field that is not required.
func (g *SchemaGenerator) fieldDefault(f *Field) (any, bool, error) {
	if f.Meta.Default == nil {
		if !f.Required && (f.Type.Kind == KindPtr || f.Type.Kind == KindOpt) {
			return nil, true, nil
		}
		return nil, false, nil
	}
	if isNullDefault(f) {
		return nil, true, nil
	}
	text := *f.Meta.Default
	// A float field written `default:"1"` has the int 1 as its default in Python
	// (`x: float = 1`), which pydantic writes as 1, not 1.0. A text that is an integer
	// is kept an integer.
	if baseKind(f.Type) == KindFloat {
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			return n, true, nil
		}
	}
	v, ok := parseDefault(f.Type, text)
	if !ok {
		return nil, false, nil // pydantic: the default is left out (a warning)
	}
	b, err := AppendJSON(nil, v.Interface(), ByAlias(true))
	if err != nil {
		return nil, false, nil
	}
	out, err := jsonx.ParseOrdered(b)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}

// baseKind is the kind behind pointers and Opt.
func baseKind(t *Type) Kind {
	for t.Kind == KindPtr || t.Kind == KindOpt {
		t = t.Elem
	}
	return t.Kind
}

// unionSchema is union_schema and tagged_union_schema. A smart or left_to_right
// union is an anyOf of the members' schemas (flattened and de-duplicated, and the
// schema itself when one member remains). A tagged union is a oneOf of the
// members' schemas, de-duplicated, with an OpenAPI discriminator whose mapping
// goes from each tag to the member's "$ref" (the member's schema itself when it has
// none). A union is never a definition: it has no name.
func (g *SchemaGenerator) unionSchema(t *Type, mode Mode) (*Object, error) {
	if d := t.Discriminator; d != nil {
		mapping := newObj()
		var oneOf []any
		seen := map[string]bool{}
		for _, c := range d.Choices {
			ms, err := g.typeSchema(t.Members[c.Member], mode)
			if err != nil {
				return nil, err
			}
			// str(tag): the integer 1 is "1"
			key := pyStr(c.Value)
			if ref, ok := getString(ms, "$ref"); ok {
				mapping.Set(key, ref)
			} else {
				mapping.Set(key, ms.Clone())
			}
			if k := canonKey(ms); !seen[k] {
				seen[k] = true
				oneOf = append(oneOf, ms)
			}
		}
		o := objOf("oneOf", oneOf)
		o.Set("discriminator", objOf("propertyName", d.Name, "mapping", mapping))
		return o, nil
	}
	members := make([]*Object, 0, len(t.Members))
	for _, m := range t.Members {
		ms, err := g.typeSchema(m, mode)
		if err != nil {
			return nil, err
		}
		members = append(members, ms)
	}
	if len(members) == 1 {
		return members[0], nil
	}
	return flattenedAnyOf(members), nil
}
