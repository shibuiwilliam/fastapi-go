package openapi

import (
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// DecodeError reports why a JSON value is not a valid OpenAPI object (the
// equivalent of the pydantic ValidationError FastAPI raises).
type DecodeError struct {
	Path string // dotted path of the offending member, "" for the document
	Msg  string
}

// Error implements error.
func (e *DecodeError) Error() string {
	if e.Path == "" {
		return "openapi: " + e.Msg
	}
	return "openapi: " + e.Path + ": " + e.Msg
}

// UnmarshalJSON decodes an OpenAPI document the way FastAPI validates it
// (OpenAPI(**data)). Member order inside Extra and inside untyped values is
// kept. The decoding reproduces pydantic's choices for the three
// "Model | Any" unions of the specification (see the package documentation):
//
//   - a value of Document.Paths, Operation.Responses or Components.Callbacks
//     becomes the typed model when it validates without any type coercion, and
//     stays as the verbatim *Map[any] otherwise.
//
// Numbers are decoded as Python's json.loads would (int64, *big.Int or float64);
// NaN and Infinity are rejected.
func (d *Document) UnmarshalJSON(data []byte) error {
	v, err := jsonx.ParseOrdered(data)
	if err != nil {
		return err
	}
	dec := &decoder{}
	doc := dec.document(v)
	if dec.err != nil {
		return dec.err
	}
	*d = *doc
	return nil
}

// DocumentFromMap validates a raw tree the way FastAPI's final step does,
// OpenAPI(**output), and returns the typed document. The tree is what
// FastAPI's generator builds: ordered dicts (*Map[any]), []any lists and scalars
// (strings, bools, any Go integer or float type, *big.Int, json.Number, nil).
// It makes the same typed-or-verbatim choices as [Document.UnmarshalJSON] but
// without going through bytes, so a generator can assemble the dicts in
// FastAPI's insertion order and let this function apply pydantic's rules.
//
// Other values (models of this package, structs, typed slices and maps) are
// converted through their JSON encoding. The tree is not modified.
func DocumentFromMap(m *Map[any]) (*Document, error) {
	if m == nil {
		return nil, &DecodeError{Msg: "expected an object, got null"}
	}
	tree, err := fromGo(m, 0)
	if err != nil {
		return nil, err
	}
	dec := &decoder{}
	doc := dec.document(tree)
	if dec.err != nil {
		return nil, dec.err
	}
	return doc, nil
}

// fromGo converts a Go value of a raw tree to the parser's representation.
func fromGo(v any, depth int) (any, error) {
	if depth > maxDepth {
		return nil, ErrTooDeep
	}
	switch x := v.(type) {
	case nil, bool, string, int64, float64, *big.Int:
		if f, ok := x.(float64); ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return nil, &DecodeError{Msg: "out of range float values are not JSON compliant"}
		}
		return x, nil
	case *jsonx.Object:
		// An object built by a generator (a JSON Schema) can hold any Go number
		// type, so its values are converted like those of a *Map[any].
		if x == nil {
			return nil, nil
		}
		o := jsonx.NewObject()
		for k, e := range x.All() {
			c, err := fromGo(e, depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(k, c)
		}
		return o, nil
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint, uint64:
		return fromGoBytes(x)
	case float32:
		return fromGo(float64(x), depth)
	case *Map[any]:
		o := jsonx.NewObject()
		for k, e := range x.All() {
			c, err := fromGo(e, depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(k, c)
		}
		return o, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			c, err := fromGo(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = c
		}
		return out, nil
	case []string:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out, nil
	case map[string]any:
		o := jsonx.NewObject()
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			c, err := fromGo(x[k], depth+1)
			if err != nil {
				return nil, err
			}
			o.Set(k, c)
		}
		return o, nil
	}
	return fromGoBytes(v)
}

// fromGoBytes converts any other value through its JSON encoding.
func fromGoBytes(v any) (any, error) {
	b, err := appendAny(nil, v, 0)
	if err != nil {
		return nil, err
	}
	return jsonx.ParseOrdered(b)
}

// decoder carries the state of one validation: the path for error messages,
// the first error and whether a non-exact coercion happened. pydantic's smart
// union prefers the Any member when the model member needed a coercion that
// keeps the exactness below "exact" (a str converted to AnyUrl or to an enum, a
// list converted to a set, an integral float converted to an int); lax records
// that.
type decoder struct {
	path []string
	err  error
	lax  bool
}

func (d *decoder) fail(format string, args ...any) {
	if d.err == nil {
		d.err = &DecodeError{Path: strings.Join(d.path, "."), Msg: fmt.Sprintf(format, args...)}
	}
}

func (d *decoder) push(k string) { d.path = append(d.path, k) }
func (d *decoder) pop()          { d.path = d.path[:len(d.path)-1] }

// sub returns a decoder for a "Model | Any" member: its errors and coercions
// do not propagate.
func (d *decoder) sub() *decoder { return &decoder{path: slices.Clone(d.path)} }

func (d *decoder) obj(v any) *jsonx.Object {
	o, ok := v.(*jsonx.Object)
	if !ok {
		d.fail("expected an object, got %s", kind(v))
		return nil
	}
	return o
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case string:
		return "a string"
	case int64, *big.Int, float64:
		return "a number"
	case []any:
		return "an array"
	case *jsonx.Object:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

// toAny converts a parsed value to the public representation: objects become
// *Map[any], so no internal type escapes.
func toAny(v any) any {
	switch x := v.(type) {
	case *jsonx.Object:
		m := NewMap[any](x.Len())
		for k, e := range x.All() {
			m.Set(k, toAny(e))
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = toAny(e)
		}
		return out
	}
	return v
}

func setExtra(dst **Map[any], k string, v any) {
	if *dst == nil {
		*dst = NewMap[any](2)
	}
	(*dst).Set(k, toAny(v))
}

// Scalars.

func (d *decoder) str(dst *string, v any) {
	if v == nil {
		return
	}
	s, ok := v.(string)
	if !ok {
		d.fail("expected a string, got %s", kind(v))
		return
	}
	*dst = s
}

// strp decodes an optional string that keeps "" (nil for null or absent).
func (d *decoder) strp(dst **string, v any) {
	if v == nil {
		return
	}
	var s string
	d.str(&s, v)
	if d.err == nil {
		*dst = &s
	}
}

// url decodes an AnyUrl member: the str to Url conversion is a lax coercion.
func (d *decoder) url(dst *string, v any) {
	if v == nil {
		return
	}
	d.str(dst, v)
	d.lax = true
}

func (d *decoder) boolp(dst **bool, v any) {
	if v == nil {
		return
	}
	b, ok := v.(bool)
	if !ok {
		d.fail("expected a boolean, got %s", kind(v))
		return
	}
	*dst = &b
}

func (d *decoder) intp(dst **int, v any) {
	switch x := v.(type) {
	case nil:
		return
	case int64:
		n := int(x)
		*dst = &n
	case float64:
		// float64(math.MaxInt64) is 2^63, which does not fit: compare with <.
		if x != math.Trunc(x) || x < math.MinInt64 || x >= math.MaxInt64 || int64(x) != int64(int(x)) {
			d.fail("expected an integer, got %v", x)
			return
		}
		n := int(x)
		*dst = &n
		d.lax = true
	default:
		d.fail("expected an integer, got %s", kind(v))
	}
}

// nonNegInt decodes an int member declared with Field(ge=0).
func (d *decoder) nonNegInt(dst **int, v any) {
	d.intp(dst, v)
	if *dst != nil && **dst < 0 {
		d.fail("input should be greater than or equal to 0")
	}
}

func (d *decoder) floatp(dst **float64, v any) {
	var f float64
	switch x := v.(type) {
	case nil:
		return
	case int64:
		f = float64(x)
	case float64:
		f = x
	case *big.Int:
		f, _ = new(big.Float).SetInt(x).Float64()
	default:
		d.fail("expected a number, got %s", kind(v))
		return
	}
	*dst = &f
}

func (d *decoder) strs(dst *[]string, v any) {
	if v == nil {
		return
	}
	l, ok := v.([]any)
	if !ok {
		d.fail("expected an array, got %s", kind(v))
		return
	}
	out := make([]string, 0, len(l))
	for i, e := range l {
		s, ok := e.(string)
		if !ok {
			d.push(fmt.Sprint(i))
			d.fail("expected a string, got %s", kind(e))
			d.pop()
			return
		}
		out = append(out, s)
	}
	*dst = out
}

func (d *decoder) anyv(dst *any, v any) {
	if v != nil {
		*dst = toAny(v)
	}
}

func (d *decoder) anys(dst *[]any, v any) {
	if v == nil {
		return
	}
	l, ok := v.([]any)
	if !ok {
		d.fail("expected an array, got %s", kind(v))
		return
	}
	out := make([]any, len(l))
	for i, e := range l {
		out[i] = toAny(e)
	}
	*dst = out
}

// Generic containers.

func decPtr[T any](d *decoder, dst **T, v any, f func(*decoder, any) *T) {
	if v == nil {
		return
	}
	*dst = f(d, v)
}

func decList[T any](d *decoder, dst *[]*T, v any, f func(*decoder, any) *T) {
	if v == nil {
		return
	}
	l, ok := v.([]any)
	if !ok {
		d.fail("expected an array, got %s", kind(v))
		return
	}
	out := make([]*T, len(l))
	for i, e := range l {
		d.push(fmt.Sprint(i))
		out[i] = f(d, e)
		d.pop()
	}
	*dst = out
}

func decMap[V any](d *decoder, dst **Map[V], v any, f func(*decoder, any) V) {
	if v == nil {
		return
	}
	o := d.obj(v)
	if o == nil {
		return
	}
	m := NewMap[V](o.Len())
	for k, e := range o.All() {
		d.push(k)
		m.Set(k, f(d, e))
		d.pop()
	}
	*dst = m
}

func (d *decoder) strMap(dst **Map[string], v any) {
	decMap(d, dst, v, func(d *decoder, e any) string {
		var s string
		d.str(&s, e)
		return s
	})
}

func (d *decoder) security(dst *[]SecurityRequirement, v any) {
	if v == nil {
		return
	}
	l, ok := v.([]any)
	if !ok {
		d.fail("expected an array, got %s", kind(v))
		return
	}
	out := make([]SecurityRequirement, len(l))
	for i, e := range l {
		d.push(fmt.Sprint(i))
		var m *Map[[]string]
		decMap(d, &m, e, func(d *decoder, e any) []string {
			var ss []string
			d.strs(&ss, e)
			if ss == nil {
				ss = []string{}
			}
			return ss
		})
		out[i] = m
		d.pop()
	}
	*dst = out
}

// typedOrRaw decodes a "Model | Any" member: the typed value when it validates
// without coercion, the verbatim value otherwise (pydantic smart union).
func (d *decoder) typedOrRaw(v any, f func(*decoder, any) any) any {
	if v == nil {
		return nil
	}
	s := d.sub()
	typed := f(s, v)
	if s.err != nil || s.lax {
		return toAny(v)
	}
	return typed
}

// refOr decodes a "Model | Reference" member. pydantic falls back to
// Reference when the model does not validate and the value has a string
// "$ref" (the model's other members are dropped); without a "$ref" the
// validation error stands.
func refOr[T any](d *decoder, v any, f func(*decoder, any) *T, mk func(string) *T) *T {
	o, ok := v.(*jsonx.Object)
	if !ok {
		return f(d, v)
	}
	s := d.sub()
	r := f(s, v)
	if s.err == nil {
		d.lax = d.lax || s.lax
		return r
	}
	if ref, ok := o.Get("$ref"); ok {
		if str, ok := ref.(string); ok && str != "" { // an empty "$ref" cannot be represented
			return mk(str)
		}
	}
	if d.err == nil {
		d.err = s.err
	}
	return nil
}

// schemaRef decodes Schema | Reference: unlike SchemaOrBool it rejects booleans.
func (d *decoder) schemaRef(v any) *Schema {
	if _, ok := v.(bool); ok {
		d.fail("expected an object, got a boolean")
		return nil
	}
	return refOr(d, v, (*decoder).schema, func(r string) *Schema { return &Schema{Ref: r} })
}

func (d *decoder) parameterRef(v any) *Parameter {
	return refOr(d, v, (*decoder).parameter, func(r string) *Parameter { return &Parameter{Ref: r} })
}

func (d *decoder) headerRef(v any) *Header {
	return refOr(d, v, (*decoder).header, func(r string) *Header { return &Header{Ref: r} })
}

func (d *decoder) requestBodyRef(v any) *RequestBody {
	return refOr(d, v, (*decoder).requestBody, func(r string) *RequestBody { return &RequestBody{Ref: r} })
}

func (d *decoder) responseRef(v any) *Response {
	return refOr(d, v, (*decoder).response, func(r string) *Response { return &Response{Ref: r} })
}

func (d *decoder) exampleRef(v any) *Example {
	return refOr(d, v, (*decoder).example, func(r string) *Example { return &Example{Ref: r} })
}

func (d *decoder) linkRef(v any) *Link {
	return refOr(d, v, (*decoder).link, func(r string) *Link { return &Link{Ref: r} })
}

func (d *decoder) pathItemRef(v any) *PathItem {
	return refOr(d, v, (*decoder).pathItem, func(r string) *PathItem { return &PathItem{Ref: r} })
}

// Models.

func (d *decoder) contact(v any) *Contact {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	c := &Contact{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "name":
			d.str(&c.Name, e)
		case "url":
			d.url(&c.URL, e)
		case "email":
			d.str(&c.Email, e)
		default:
			setExtra(&c.Extra, k, e)
		}
		d.pop()
	}
	return c
}

func (d *decoder) license(v any) *License {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	l := &License{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "name":
			d.str(&l.Name, e)
		case "identifier":
			d.str(&l.Identifier, e)
		case "url":
			d.url(&l.URL, e)
		default:
			setExtra(&l.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "name")
	return l
}

func (d *decoder) info(v any) *Info {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	i := &Info{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "title":
			d.str(&i.Title, e)
		case "summary":
			d.str(&i.Summary, e)
		case "description":
			d.str(&i.Description, e)
		case "termsOfService":
			d.str(&i.TermsOfService, e)
		case "contact":
			decPtr(d, &i.Contact, e, (*decoder).contact)
		case "license":
			decPtr(d, &i.License, e, (*decoder).license)
		case "version":
			d.str(&i.Version, e)
		default:
			setExtra(&i.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "title", "version")
	return i
}

// required reports the first missing required member.
func (d *decoder) required(o *jsonx.Object, keys ...string) {
	for _, k := range keys {
		if e, ok := o.Get(k); !ok || e == nil {
			d.push(k)
			d.fail("field required")
			d.pop()
			return
		}
	}
}

func (d *decoder) serverVariable(v any) *ServerVariable {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	s := &ServerVariable{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "enum":
			d.strs(&s.Enum, e)
			if e != nil && len(s.Enum) == 0 {
				d.fail("enum: must have at least 1 item")
			}
		case "default":
			d.str(&s.Default, e)
		case "description":
			d.str(&s.Description, e)
		default:
			setExtra(&s.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "default")
	return s
}

func (d *decoder) server(v any) *Server {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	s := &Server{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "url":
			d.str(&s.URL, e) // AnyUrl | str: the str member matches exactly
		case "description":
			d.str(&s.Description, e)
		case "variables":
			decMap(d, &s.Variables, e, (*decoder).serverVariable)
		default:
			setExtra(&s.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "url")
	return s
}

func (d *decoder) discriminator(v any) *Discriminator {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &Discriminator{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "propertyName":
			d.str(&x.PropertyName, e)
		case "mapping":
			d.strMap(&x.Mapping, e)
		}
		d.pop() // unknown keys are ignored by the pydantic model
	}
	d.required(o, "propertyName")
	return x
}

func (d *decoder) xml(v any) *XML {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &XML{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "name":
			d.str(&x.Name, e)
		case "namespace":
			d.str(&x.Namespace, e)
		case "prefix":
			d.str(&x.Prefix, e)
		case "attribute":
			d.boolp(&x.Attribute, e)
		case "wrapped":
			d.boolp(&x.Wrapped, e)
		default:
			setExtra(&x.Extra, k, e)
		}
		d.pop()
	}
	return x
}

func (d *decoder) externalDocs(v any) *ExternalDocumentation {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &ExternalDocumentation{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "description":
			d.str(&x.Description, e)
		case "url":
			d.url(&x.URL, e)
		default:
			setExtra(&x.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "url")
	return x
}

func (d *decoder) tag(v any) *Tag {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	t := &Tag{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "name":
			d.str(&t.Name, e)
		case "description":
			d.str(&t.Description, e)
		case "externalDocs":
			decPtr(d, &t.ExternalDocs, e, (*decoder).externalDocs)
		default:
			setExtra(&t.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "name")
	return t
}

// schema decodes a SchemaOrBool.
func (d *decoder) schema(v any) *Schema {
	if b, ok := v.(bool); ok {
		return BoolSchema(b)
	}
	o := d.obj(v)
	if o == nil {
		return nil
	}
	s := &Schema{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "$schema":
			d.strp(&s.SchemaURI, e)
		case "$vocabulary":
			d.strp(&s.Vocabulary, e)
		case "$id":
			d.strp(&s.ID, e)
		case "$anchor":
			d.strp(&s.Anchor, e)
		case "$dynamicAnchor":
			d.strp(&s.DynamicAnchor, e)
		case "$ref":
			d.str(&s.Ref, e)
		case "$dynamicRef":
			d.strp(&s.DynamicRef, e)
		case "$defs":
			decMap(d, &s.Defs, e, (*decoder).schema)
		case "$comment":
			d.strp(&s.Comment, e)
		case "allOf":
			decList(d, &s.AllOf, e, (*decoder).schema)
		case "anyOf":
			decList(d, &s.AnyOf, e, (*decoder).schema)
		case "oneOf":
			decList(d, &s.OneOf, e, (*decoder).schema)
		case "not":
			decPtr(d, &s.Not, e, (*decoder).schema)
		case "if":
			decPtr(d, &s.If, e, (*decoder).schema)
		case "then":
			decPtr(d, &s.Then, e, (*decoder).schema)
		case "else":
			decPtr(d, &s.Else, e, (*decoder).schema)
		case "dependentSchemas":
			decMap(d, &s.DependentSchemas, e, (*decoder).schema)
		case "prefixItems":
			decList(d, &s.PrefixItems, e, (*decoder).schema)
		case "items":
			decPtr(d, &s.Items, e, (*decoder).schema)
		case "contains":
			decPtr(d, &s.Contains, e, (*decoder).schema)
		case "properties":
			decMap(d, &s.Properties, e, (*decoder).schema)
		case "patternProperties":
			decMap(d, &s.PatternProperties, e, (*decoder).schema)
		case "additionalProperties":
			decPtr(d, &s.AdditionalProperties, e, (*decoder).schema)
		case "propertyNames":
			decPtr(d, &s.PropertyNames, e, (*decoder).schema)
		case "unevaluatedItems":
			decPtr(d, &s.UnevaluatedItems, e, (*decoder).schema)
		case "unevaluatedProperties":
			decPtr(d, &s.UnevaluatedProperties, e, (*decoder).schema)
		case "type":
			d.schemaType(&s.Type, e)
		case "enum":
			d.anys(&s.Enum, e)
		case "const":
			d.anyv(&s.Const, e)
		case "multipleOf":
			d.floatp(&s.MultipleOf, e)
			if s.MultipleOf != nil && !(*s.MultipleOf > 0) {
				d.fail("input should be greater than 0")
			}
		case "maximum":
			d.floatp(&s.Maximum, e)
		case "exclusiveMaximum":
			d.floatp(&s.ExclusiveMaximum, e)
		case "minimum":
			d.floatp(&s.Minimum, e)
		case "exclusiveMinimum":
			d.floatp(&s.ExclusiveMinimum, e)
		case "maxLength":
			d.nonNegInt(&s.MaxLength, e)
		case "minLength":
			d.nonNegInt(&s.MinLength, e)
		case "pattern":
			d.strp(&s.Pattern, e)
		case "maxItems":
			d.nonNegInt(&s.MaxItems, e)
		case "minItems":
			d.nonNegInt(&s.MinItems, e)
		case "uniqueItems":
			d.boolp(&s.UniqueItems, e)
		case "maxContains":
			d.nonNegInt(&s.MaxContains, e)
		case "minContains":
			d.nonNegInt(&s.MinContains, e)
		case "maxProperties":
			d.nonNegInt(&s.MaxProperties, e)
		case "minProperties":
			d.nonNegInt(&s.MinProperties, e)
		case "required":
			d.strs(&s.Required, e)
		case "dependentRequired":
			// dict[str, set[str]]: a JSON array becomes a set, a lax coercion.
			decMap(d, &s.DependentRequired, e, func(d *decoder, e any) []string {
				var ss []string
				d.strs(&ss, e)
				d.lax = true
				return ss
			})
		case "format":
			d.strp(&s.Format, e)
		case "contentEncoding":
			d.strp(&s.ContentEncoding, e)
		case "contentMediaType":
			d.strp(&s.ContentMediaType, e)
		case "contentSchema":
			decPtr(d, &s.ContentSchema, e, (*decoder).schema)
		case "title":
			d.strp(&s.Title, e)
		case "description":
			d.strp(&s.Description, e)
		case "default":
			d.anyv(&s.Default, e)
		case "deprecated":
			d.boolp(&s.Deprecated, e)
		case "readOnly":
			d.boolp(&s.ReadOnly, e)
		case "writeOnly":
			d.boolp(&s.WriteOnly, e)
		case "examples":
			d.anys(&s.Examples, e)
		case "discriminator":
			decPtr(d, &s.Discriminator, e, (*decoder).discriminator)
		case "xml":
			decPtr(d, &s.XML, e, (*decoder).xml)
		case "externalDocs":
			decPtr(d, &s.ExternalDocs, e, (*decoder).externalDocs)
		case "example":
			d.anyv(&s.Example, e)
		default:
			setExtra(&s.Extra, k, e)
		}
		d.pop()
	}
	return s
}

var schemaTypes = []string{"array", "boolean", "integer", "null", "number", "object", "string"}

func (d *decoder) schemaType(dst *SchemaType, v any) {
	switch x := v.(type) {
	case nil:
		return
	case string:
		if !slices.Contains(schemaTypes, x) {
			d.fail("unknown type %q", x)
			return
		}
		*dst = Type(x)
	case []any:
		var names []string
		d.strs(&names, x)
		for _, n := range names {
			if !slices.Contains(schemaTypes, n) {
				d.fail("unknown type %q", n)
				return
			}
		}
		if names == nil {
			names = []string{}
		}
		*dst = Types(names...)
	default:
		d.fail("expected a string or an array, got %s", kind(v))
	}
}

// example decodes the Example TypedDict; "$ref" and every unknown key are extras.
func (d *decoder) example(v any) *Example {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &Example{}
	lax, before := d.local(func() {
		for k, e := range o.All() {
			d.push(k)
			switch k {
			case "summary":
				d.str(&x.Summary, e)
			case "description":
				d.str(&x.Description, e)
			case "value":
				d.anyv(&x.Value, e)
			case "externalValue":
				d.url(&x.ExternalValue, e)
			default:
				setExtra(&x.Extra, k, e)
			}
			d.pop()
		}
	})
	if ref, ok := bareRef(o, true, lax, "summary", "description", "value", "externalValue"); ok {
		d.lax = before
		return &Example{Ref: ref}
	}
	return x
}

func (d *decoder) encoding(v any) *Encoding {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &Encoding{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "contentType":
			d.str(&x.ContentType, e)
		case "headers":
			decMap(d, &x.Headers, e, (*decoder).headerRef)
		case "style":
			d.str(&x.Style, e)
		case "explode":
			d.boolp(&x.Explode, e)
		case "allowReserved":
			d.boolp(&x.AllowReserved, e)
		default:
			setExtra(&x.Extra, k, e)
		}
		d.pop()
	}
	return x
}

func (d *decoder) mediaType(v any) *MediaType {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &MediaType{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "schema":
			decPtr(d, &x.Schema, e, (*decoder).schemaRef)
		case "example":
			d.anyv(&x.Example, e)
		case "examples":
			decMap(d, &x.Examples, e, (*decoder).exampleRef)
		case "encoding":
			decMap(d, &x.Encoding, e, (*decoder).encoding)
		default:
			setExtra(&x.Extra, k, e)
		}
		d.pop()
	}
	return x
}

// paramBase handles the ParameterBase members; it reports whether k was one.
func (d *decoder) paramBase(b *ParameterBase, k string, e any) bool {
	switch k {
	case "description":
		d.str(&b.Description, e)
	case "required":
		d.boolp(&b.Required, e)
	case "deprecated":
		d.boolp(&b.Deprecated, e)
	case "style":
		d.str(&b.Style, e)
	case "explode":
		d.boolp(&b.Explode, e)
	case "allowReserved":
		d.boolp(&b.AllowReserved, e)
	case "schema":
		decPtr(d, &b.Schema, e, (*decoder).schemaRef)
	case "example":
		d.anyv(&b.Example, e)
	case "examples":
		decMap(d, &b.Examples, e, (*decoder).exampleRef)
	case "content":
		decMap(d, &b.Content, e, (*decoder).mediaType)
	default:
		return false
	}
	return true
}

// isRef reports whether o is a bare reference: it has a "$ref" and lacks the
// required members of the model, so only pydantic's Reference matches.
func isRef(o *jsonx.Object, required ...string) (string, bool) {
	ref, ok := o.Get("$ref")
	s, isStr := ref.(string)
	if !ok || !isStr || s == "" {
		return "", false
	}
	for _, k := range required {
		if e, ok := o.Get(k); !ok || e == nil {
			return s, true
		}
	}
	return "", false
}

func (d *decoder) parameter(v any) *Parameter {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	if ref, ok := isRef(o, "name", "in"); ok {
		return &Parameter{Ref: ref}
	}
	p := &Parameter{}
	for k, e := range o.All() {
		d.push(k)
		switch {
		case d.paramBase(&p.ParameterBase, k, e):
		case k == "name":
			d.str(&p.Name, e)
		case k == "in":
			var s string
			d.str(&s, e)
			switch ParameterIn(s) {
			case InQuery, InHeader, InPath, InCookie:
				p.In = ParameterIn(s)
				d.lax = true // str to Enum
			default:
				if e != nil {
					d.fail("input should be 'query', 'header', 'path' or 'cookie'")
				}
			}
		default:
			setExtra(&p.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "name", "in")
	return p
}

func (d *decoder) header(v any) *Header {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	h := &Header{}
	_, before := d.local(func() {
		for k, e := range o.All() {
			d.push(k)
			if !d.paramBase(&h.ParameterBase, k, e) {
				setExtra(&h.Extra, k, e)
			}
			d.pop()
		}
	})
	if ref, ok := bareRef(o, false, false, "description", "required", "deprecated", "style", "explode", "allowReserved", "schema", "example", "examples", "content"); ok {
		d.lax = before
		return &Header{Ref: ref}
	}
	return h
}

// bareRef decides pydantic's smart union between an all-optional model (or
// TypedDict) and Reference for a value that has a string "$ref". Both validate;
// the winner is the one with more declared members set (Reference has one).
// Reference wins when the model sets none of its declared members; its other
// members are dropped. On a tie of one member, a TypedDict (Example, useLax)
// that needed a coercion loses to Reference; a BaseModel (Header, Link) keeps
// winning, as observed with pydantic 2.14 even when the coercion happened
// inside a nested union.
func bareRef(o *jsonx.Object, useLax bool, lax bool, declared ...string) (string, bool) {
	n := 0
	for _, k := range declared {
		if _, ok := o.Get(k); ok {
			n++
		}
	}
	if n > 1 || (n == 1 && (!useLax || !lax)) {
		return "", false
	}
	ref, _ := o.Get("$ref")
	s, ok := ref.(string)
	return s, ok && s != ""
}

// local runs f and reports whether it needed a coercion, without hiding that
// from the enclosing decoder.
//
// The coercion flag of the enclosing decoder is updated as if f had run
// inline; a caller that drops the decoded value in favour of a Reference
// restores it with d.lax = before.
func (d *decoder) local(f func()) (lax, before bool) {
	before = d.lax
	d.lax = false
	f()
	lax = d.lax
	d.lax = before || lax
	return lax, before
}

func (d *decoder) requestBody(v any) *RequestBody {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	if ref, ok := isRef(o, "content"); ok {
		return &RequestBody{Ref: ref}
	}
	r := &RequestBody{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "description":
			d.str(&r.Description, e)
		case "content":
			decMap(d, &r.Content, e, (*decoder).mediaType)
		case "required":
			d.boolp(&r.Required, e)
		default:
			setExtra(&r.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "content")
	return r
}

func (d *decoder) link(v any) *Link {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	l := &Link{}
	_, before := d.local(func() {
		for k, e := range o.All() {
			d.push(k)
			switch k {
			case "operationRef":
				d.str(&l.OperationRef, e)
			case "operationId":
				d.str(&l.OperationID, e)
			case "parameters":
				decMap(d, &l.Parameters, e, func(d *decoder, e any) any { return toAny(e) })
			case "requestBody":
				d.anyv(&l.RequestBody, e)
			case "description":
				d.str(&l.Description, e)
			case "server":
				decPtr(d, &l.Server, e, (*decoder).server)
			default:
				setExtra(&l.Extra, k, e)
			}
			d.pop()
		}
	})
	if ref, ok := bareRef(o, false, false, "operationRef", "operationId", "parameters", "requestBody", "description", "server"); ok {
		d.lax = before
		return &Link{Ref: ref}
	}
	return l
}

func (d *decoder) response(v any) *Response {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	if ref, ok := isRef(o, "description"); ok {
		return &Response{Ref: ref}
	}
	r := &Response{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "description":
			d.str(&r.Description, e)
		case "headers":
			decMap(d, &r.Headers, e, (*decoder).headerRef)
		case "content":
			decMap(d, &r.Content, e, (*decoder).mediaType)
		case "links":
			decMap(d, &r.Links, e, (*decoder).linkRef)
		default:
			setExtra(&r.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "description")
	return r
}

// callback decodes dict[str, PathItem] | Reference.
func (d *decoder) callback(v any) *Callback {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	if e, ok := o.Get("$ref"); ok {
		if s, ok := e.(string); ok && s != "" {
			return &Callback{Ref: s}
		}
	}
	c := &Callback{}
	decMap(d, &c.Paths, v, (*decoder).pathItem)
	return c
}

func (d *decoder) operation(v any) *Operation {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &Operation{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "tags":
			d.strs(&x.Tags, e)
		case "summary":
			d.str(&x.Summary, e)
		case "description":
			d.str(&x.Description, e)
		case "externalDocs":
			decPtr(d, &x.ExternalDocs, e, (*decoder).externalDocs)
		case "operationId":
			d.str(&x.OperationID, e)
		case "parameters":
			decList(d, &x.Parameters, e, (*decoder).parameterRef)
		case "requestBody":
			decPtr(d, &x.RequestBody, e, (*decoder).requestBodyRef)
		case "responses":
			decMap(d, &x.Responses, e, func(d *decoder, e any) any {
				return d.typedOrRaw(e, func(d *decoder, e any) any { return d.response(e) })
			})
		case "callbacks":
			decMap(d, &x.Callbacks, e, (*decoder).callback)
		case "deprecated":
			d.boolp(&x.Deprecated, e)
		case "security":
			d.security(&x.Security, e)
		case "servers":
			decList(d, &x.Servers, e, (*decoder).server)
		default:
			setExtra(&x.Extra, k, e)
		}
		d.pop()
	}
	return x
}

func (d *decoder) pathItem(v any) *PathItem {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	p := &PathItem{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "$ref":
			d.str(&p.Ref, e)
		case "summary":
			d.str(&p.Summary, e)
		case "description":
			d.str(&p.Description, e)
		case "get":
			decPtr(d, &p.Get, e, (*decoder).operation)
		case "put":
			decPtr(d, &p.Put, e, (*decoder).operation)
		case "post":
			decPtr(d, &p.Post, e, (*decoder).operation)
		case "delete":
			decPtr(d, &p.Delete, e, (*decoder).operation)
		case "options":
			decPtr(d, &p.Options, e, (*decoder).operation)
		case "head":
			decPtr(d, &p.Head, e, (*decoder).operation)
		case "patch":
			decPtr(d, &p.Patch, e, (*decoder).operation)
		case "trace":
			decPtr(d, &p.Trace, e, (*decoder).operation)
		case "servers":
			decList(d, &p.Servers, e, (*decoder).server)
		case "parameters":
			decList(d, &p.Parameters, e, (*decoder).parameterRef)
		default:
			setExtra(&p.Extra, k, e)
		}
		d.pop()
	}
	return p
}

func (d *decoder) securityScheme(v any) SecurityScheme {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	typ, _ := o.Get("type")
	t, _ := typ.(string)
	switch t {
	case "apiKey":
		x := &APIKey{}
		for k, e := range o.All() {
			d.push(k)
			switch k {
			case "type":
			case "description":
				d.str(&x.Description, e)
			case "in":
				var s string
				d.str(&s, e)
				switch APIKeyIn(s) {
				case APIKeyInQuery, APIKeyInHeader, APIKeyInCookie:
					x.In = APIKeyIn(s)
					d.lax = true
				default:
					if e != nil {
						d.fail("input should be 'query', 'header' or 'cookie'")
					}
				}
			case "name":
				d.str(&x.Name, e)
			default:
				setExtra(&x.Extra, k, e)
			}
			d.pop()
		}
		d.required(o, "in", "name")
		return x
	case "http":
		scheme, hasScheme := o.Get("scheme")
		// HTTPBearer's scheme defaults to "bearer", so a scheme-less http
		// object validates as HTTPBearer; HTTPBase requires the member.
		if s, _ := scheme.(string); s == "bearer" || !hasScheme || scheme == nil {
			x := &HTTPBearer{}
			for k, e := range o.All() {
				d.push(k)
				switch k {
				case "type", "scheme":
				case "description":
					d.str(&x.Description, e)
				case "bearerFormat":
					d.str(&x.BearerFormat, e)
				default:
					setExtra(&x.Extra, k, e)
				}
				d.pop()
			}
			return x
		}
		x := &HTTPBase{}
		for k, e := range o.All() {
			d.push(k)
			switch k {
			case "type":
			case "description":
				d.str(&x.Description, e)
			case "scheme":
				d.str(&x.Scheme, e)
			default:
				setExtra(&x.Extra, k, e)
			}
			d.pop()
		}
		d.required(o, "scheme")
		return x
	case "oauth2":
		x := &OAuth2{}
		for k, e := range o.All() {
			d.push(k)
			switch k {
			case "type":
			case "description":
				d.str(&x.Description, e)
			case "flows":
				decPtr(d, &x.Flows, e, (*decoder).oauthFlows)
			default:
				setExtra(&x.Extra, k, e)
			}
			d.pop()
		}
		d.required(o, "flows")
		return x
	case "openIdConnect":
		x := &OpenIdConnect{}
		for k, e := range o.All() {
			d.push(k)
			switch k {
			case "type":
			case "description":
				d.str(&x.Description, e)
			case "openIdConnectUrl":
				d.str(&x.OpenIDConnectURL, e)
			default:
				setExtra(&x.Extra, k, e)
			}
			d.pop()
		}
		d.required(o, "openIdConnectUrl")
		return x
	}
	if ref, ok := isRef(o, "type"); ok {
		return &Reference{Ref: ref}
	}
	d.fail("unknown security scheme type %q", t)
	return nil
}

func (d *decoder) oauthFlows(v any) *OAuthFlows {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	x := &OAuthFlows{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "implicit":
			x.Implicit = d.oauthFlow(e, flowImplicit)
		case "password":
			x.Password = d.oauthFlow(e, flowPassword)
		case "clientCredentials":
			x.ClientCredentials = d.oauthFlow(e, flowClientCredentials)
		case "authorizationCode":
			x.AuthorizationCode = d.oauthFlow(e, flowAuthorizationCode)
		default:
			setExtra(&x.Extra, k, e)
		}
		d.pop()
	}
	return x
}

func (d *decoder) oauthFlow(v any, kind flowKind) *OAuthFlow {
	if v == nil {
		return nil
	}
	o := d.obj(v)
	if o == nil {
		return nil
	}
	hasAuth := kind == flowImplicit || kind == flowAuthorizationCode
	hasToken := kind != flowImplicit
	f := &OAuthFlow{}
	for k, e := range o.All() {
		d.push(k)
		switch {
		case k == "refreshUrl":
			d.str(&f.RefreshURL, e)
		case k == "scopes":
			d.strMap(&f.Scopes, e)
		case k == "authorizationUrl" && hasAuth:
			d.str(&f.AuthorizationURL, e)
		case k == "tokenUrl" && hasToken:
			d.str(&f.TokenURL, e)
		default:
			setExtra(&f.Extra, k, e)
		}
		d.pop()
	}
	if hasAuth {
		d.required(o, "authorizationUrl")
	}
	if hasToken {
		d.required(o, "tokenUrl")
	}
	return f
}

func (d *decoder) components(v any) *Components {
	o := d.obj(v)
	if o == nil {
		return nil
	}
	c := &Components{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "schemas":
			decMap(d, &c.Schemas, e, (*decoder).schemaRef)
		case "responses":
			decMap(d, &c.Responses, e, (*decoder).responseRef)
		case "parameters":
			decMap(d, &c.Parameters, e, (*decoder).parameterRef)
		case "examples":
			decMap(d, &c.Examples, e, (*decoder).exampleRef)
		case "requestBodies":
			decMap(d, &c.RequestBodies, e, (*decoder).requestBodyRef)
		case "headers":
			decMap(d, &c.Headers, e, (*decoder).headerRef)
		case "securitySchemes":
			decMap(d, &c.SecuritySchemes, e, (*decoder).securityScheme)
		case "links":
			decMap(d, &c.Links, e, (*decoder).linkRef)
		case "callbacks":
			decMap(d, &c.Callbacks, e, func(d *decoder, e any) any {
				return d.typedOrRaw(e, func(d *decoder, e any) any { return d.callback(e) })
			})
		case "pathItems":
			decMap(d, &c.PathItems, e, (*decoder).pathItemRef)
		default:
			setExtra(&c.Extra, k, e)
		}
		d.pop()
	}
	return c
}

func (d *decoder) document(v any) *Document {
	o := d.obj(v)
	if o == nil {
		return &Document{}
	}
	doc := &Document{}
	for k, e := range o.All() {
		d.push(k)
		switch k {
		case "openapi":
			d.str(&doc.OpenAPI, e)
		case "info":
			decPtr(d, &doc.Info, e, (*decoder).info)
		case "jsonSchemaDialect":
			d.str(&doc.JSONSchemaDialect, e)
		case "servers":
			decList(d, &doc.Servers, e, (*decoder).server)
		case "paths":
			decMap(d, &doc.Paths, e, func(d *decoder, e any) any {
				return d.typedOrRaw(e, func(d *decoder, e any) any { return d.pathItem(e) })
			})
		case "webhooks":
			decMap(d, &doc.Webhooks, e, (*decoder).pathItemRef)
		case "components":
			decPtr(d, &doc.Components, e, (*decoder).components)
		case "security":
			d.security(&doc.Security, e)
		case "tags":
			decList(d, &doc.Tags, e, (*decoder).tag)
		case "externalDocs":
			decPtr(d, &doc.ExternalDocs, e, (*decoder).externalDocs)
		default:
			setExtra(&doc.Extra, k, e)
		}
		d.pop()
	}
	d.required(o, "openapi", "info")
	return doc
}
