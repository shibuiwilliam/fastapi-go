package schema

import (
	"errors"
	"fmt"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// This file is the public face of the JSON Schema generator (P1-07), the
// counterpart of pydantic's GenerateJsonSchema (json_schema.py). The generation
// rules are in jsonschema_type.go (a type and its fields), the naming and the
// $defs bookkeeping in jsonschema_defs.go, and the names in jsonschema_namer.go.
//
// Two entry points mirror the two ways pydantic and FastAPI use the generator:
//
//   - JSONSchema (and TypeAdapter.JSONSchema) is GenerateJsonSchema.generate: one
//     type, a self-contained schema with "$defs", every object sorted;
//   - SchemaGenerator is generate_definitions: many (type, mode) inputs share one
//     generator, so the naming and the collision rules apply to the whole
//     application, and the definitions come out as one object. This is what
//     fastapi/_compat/v2.py:get_definitions does for components.schemas.

// Object is an ordered JSON object, the form every generated schema takes (the
// order of the keys is part of the output; docs/reference/pydantic.md 4.0). It
// is the type of the values a JSONSchemaer may return for a key whose order
// matters ("properties", "default").
type Object = jsonx.Object

// Member is one key/value pair of an Object.
type Member = jsonx.Member

// NewObject returns an Object holding members in the given order.
func NewObject(members ...Member) *Object { return jsonx.NewObject(members...) }

// DefaultRefTemplate is pydantic's DEFAULT_REF_TEMPLATE. FastAPI uses
// "#/components/schemas/{model}" (fastapi.openapi.constants.REF_TEMPLATE).
const DefaultRefTemplate = "#/$defs/{model}"

// SchemaOption configures a SchemaGenerator or JSONSchema.
type SchemaOption interface{ applySchema(c *schemaConfig) } //nolint:revive // the name is the one in docs/design/api.md

type schemaOption func(c *schemaConfig)

func (o schemaOption) applySchema(c *schemaConfig) { o(c) }

type schemaConfig struct {
	refTemplate  string
	namer        Namer
	fastapiBytes bool
	intRanges    bool
	mut          schemaMutation
}

// schemaMutation breaks the generator on purpose. Only tests set it, to show that the
// golden comparison notices when the generator itself goes wrong (a generator that
// does not sort, writes anyOf backwards, forgets "required" or names every
// definition by its short name).
type schemaMutation struct {
	noSort       bool
	reverseAnyOf bool
	noRequired   bool
	simpleNames  bool
}

// WithRefTemplate sets the format of "$ref" values; "{model}" is replaced with
// the name of the definition (pydantic: ref_template). The default is
// DefaultRefTemplate.
func WithRefTemplate(tmpl string) SchemaOption {
	return schemaOption(func(c *schemaConfig) { c.refTemplate = tmpl })
}

// WithNamer sets how types are named: the title of a model, the candidates for its
// $defs key. The default is DefaultNamer{}.
func WithNamer(n Namer) SchemaOption {
	return schemaOption(func(c *schemaConfig) { c.namer = n })
}

// WithFastAPIBytes makes a []byte schema what FastAPI generates,
// {"type": "string", "contentMediaType": "application/octet-stream"}
// (fastapi/_compat/v2.py:GenerateJsonSchema.bytes_schema), instead of pydantic's
// {"type": "string", "format": "binary"}. FastAPI adds "contentEncoding": "base64"
// when the model is configured for it: val_json_bytes:"base64" in the request
// (validation) schema and ser_json_bytes:"base64" in the response (serialization)
// schema. Without the option, pydantic writes "format": "base64url" for a type
// whose ser_json_bytes is "base64", in both schemas.
func WithFastAPIBytes() SchemaOption {
	return schemaOption(func(c *schemaConfig) { c.fastapiBytes = true })
}

// WithIntegerRanges adds the range of the Go integer type to the schema of an
// integer: "minimum" and "maximum" for int8 ... int64, and "minimum": 0 and
// "maximum" for uint8 ... uint64 (tags that are tighter win). pydantic's int has
// no range, so the schema of a Python int field has none either, and that is the
// default; the decoder rejects an out-of-range value either way (decision D-027
// D1).
func WithIntegerRanges() SchemaOption {
	return schemaOption(func(c *schemaConfig) { c.intRanges = true })
}

func newSchemaConfig(opts []SchemaOption) (schemaConfig, error) {
	c := schemaConfig{refTemplate: DefaultRefTemplate, namer: DefaultNamer{}}
	for _, o := range opts {
		if o != nil {
			o.applySchema(&c)
		}
	}
	if !strings.Contains(c.refTemplate, "{model}") {
		return c, fmt.Errorf("schema: the ref template %q has no {model} placeholder", c.refTemplate)
	}
	if c.namer == nil {
		c.namer = DefaultNamer{}
	}
	return c, nil
}

// JSONSchema returns the JSON Schema of t for the mode (pydantic:
// TypeAdapter(T).json_schema(mode=...), GenerateJsonSchema.generate): one schema
// with its "$defs" and every object sorted by key, except "properties" and
// "default", which keep their order. A model that is referred to only once and is
// the root is the root itself, not a "$ref".
//
// The result is a fresh object that the caller may modify.
func JSONSchema(t *Type, mode Mode, opts ...SchemaOption) (*Object, error) {
	g := NewSchemaGenerator(opts...)
	return g.single(t, mode)
}

// SchemaGenerator generates the JSON Schemas of many types into one shared set of
// definitions (pydantic: one GenerateJsonSchema instance and generate_definitions).
// The names of the definitions are decided for the whole set: a model used in one
// mode only is "Item", one whose validation and serialization schemas are equal is
// "Item", one whose schemas differ is "Item-Input" and "Item-Output", and models that
// share a name are told apart by their package (decision P1-14, DefaultNamer).
//
// Usage:
//
//	g := schema.NewSchemaGenerator(schema.WithRefTemplate("#/components/schemas/{model}"))
//	body, _ := g.Add(bodyType, schema.ModeValidation)
//	resp, _ := g.Add(respType, schema.ModeSerialization)
//	defs, _ := g.Definitions() // finishes the generator
//
// The schemas Add returns hold provisional "$ref" values; Definitions rewrites them
// in place to the final names. So: call Add for every input, call Definitions, and
// only then read or modify the roots (Object.Clone gives a copy to work on, for
// example to add a title or to place a root inside another document). A schema
// modified before Definitions may be rewritten wrongly. A generator is used once:
// Add after Definitions is an error. After an Add (or Definitions) has failed, the
// generator is in an undefined state: it refuses everything with that first error
// and must be discarded. It is not safe for concurrent use; the objects it returns
// can be shared once Definitions has returned.
//
// The roots Add returns are not sorted (pydantic does not sort them either; FastAPI
// reorders their keys when it writes the OpenAPI document); the definitions are.
type SchemaGenerator struct { //nolint:revive // the name is the one in docs/design/api.md
	cfg schemaConfig
	err error

	// definitions: the bodies by their provisional (unique) names, in the order they
	// were completed
	defs  map[string]*Object
	order []string
	// core maps (type, mode) to the provisional name; prio is the candidates of a
	// provisional name in order of preference; byRef maps "$ref" values back
	core  map[coreKey]string
	prio  map[string][]string
	byRef map[string]string
	// occurrence index of the types that share a qualified name
	occ  map[*Type]int
	occN map[string]int
	// inline types being generated (a recursion through types without a name)
	busy map[coreKey]bool
	// recur caches recursiveNamed
	recur map[*Type]bool

	roots []*Object
	used  bool
}

type coreKey struct {
	t    *Type
	mode Mode
}

// NewSchemaGenerator returns a generator. An invalid option is reported by the
// first Add.
func NewSchemaGenerator(opts ...SchemaOption) *SchemaGenerator {
	cfg, err := newSchemaConfig(opts)
	return &SchemaGenerator{
		cfg: cfg, err: err,
		defs: map[string]*Object{}, core: map[coreKey]string{}, prio: map[string][]string{},
		byRef: map[string]string{}, occ: map[*Type]int{}, occN: map[string]int{}, busy: map[coreKey]bool{},
		recur: map[*Type]bool{},
	}
}

// Add generates the schema of t for the mode and returns it (pydantic: one input of
// generate_definitions). A named struct or enum is a {"$ref": ...} whose definition
// is collected for Definitions.
func (g *SchemaGenerator) Add(t *Type, mode Mode) (*Object, error) {
	if err := g.check(); err != nil {
		return nil, err
	}
	root, err := g.typeSchema(t, mode)
	if err != nil {
		return nil, g.poison(g.fail(t, err))
	}
	g.roots = append(g.roots, root)
	return root, nil
}

// AddField is Add for a field (CompileField) rather than a type: the schema also has
// the field's default, title, description, examples, deprecated and format, and
// no title derived from the field's name (FastAPI sets the title of a parameter or
// body itself).
func (g *SchemaGenerator) AddField(f *Field, mode Mode) (*Object, error) {
	if err := g.check(); err != nil {
		return nil, err
	}
	root, err := g.fieldSchema(f, mode, false)
	if err != nil {
		return nil, g.poison(g.fail(f.Type, err))
	}
	g.roots = append(g.roots, root)
	return root, nil
}

func (g *SchemaGenerator) check() error {
	if g.err != nil {
		return g.err
	}
	if g.used {
		return errors.New("schema: this SchemaGenerator has already produced its definitions; use a new one")
	}
	return nil
}

// poison records the failure of a generation: the definitions built so far may be
// incomplete (a nested definition stays behind when its parent fails), so the
// generator accepts nothing more.
func (g *SchemaGenerator) poison(err error) error {
	g.err = err
	return err
}

func (g *SchemaGenerator) fail(t *Type, err error) error {
	if t == nil {
		return fmt.Errorf("schema: JSON Schema: %w", err)
	}
	return fmt.Errorf("schema: JSON Schema of %v: %w", t.GoType, err)
}

// Definitions finishes the generator: it names the definitions, rewrites the "$ref"
// values of every root that Add returned, and returns the definitions (what goes
// to "$defs" or "components.schemas") with every object sorted by key, "properties"
// and "default" excepted.
func (g *SchemaGenerator) Definitions() (*Object, error) {
	if err := g.check(); err != nil {
		return nil, err
	}
	g.used = true
	rm, err := g.buildRemapping(g.order)
	if err != nil {
		return nil, g.poison(err)
	}
	for _, r := range g.roots {
		remapRefs(r, rm.refs)
	}
	return g.sortSchema(g.definitionsObject(g.order, rm)).(*Object), nil
}

// single is GenerateJsonSchema.generate.
func (g *SchemaGenerator) single(t *Type, mode Mode) (*Object, error) {
	if err := g.check(); err != nil {
		return nil, err
	}
	g.used = true
	root, err := g.typeSchema(t, mode)
	if err != nil {
		return nil, g.poison(g.fail(t, err))
	}
	counts := g.refCounts(root)
	// A root that is only a reference, to a definition nothing else refers to, is
	// that definition.
	if ref, ok := root.Get("$ref"); ok && root.Len() == 1 {
		if s, isStr := ref.(string); isStr {
			if body := g.defs[g.byRef[s]]; body != nil && counts[s] == 1 {
				root = shallowCopy(body)
			}
		}
	}
	kept := g.reachable(root)
	rm, err := g.buildRemapping(kept)
	if err != nil {
		return nil, g.poison(err)
	}
	remapRefs(root, rm.refs)
	if len(kept) > 0 {
		root.Set("$defs", g.definitionsObject(kept, rm))
	}
	return g.sortSchema(root).(*Object), nil
}

// sortSchema is the final sort (GenerateJsonSchema.sort), skipped by the test
// mutation that stands for a generator that forgot it.
func (g *SchemaGenerator) sortSchema(v any) any {
	if g.cfg.mut.noSort {
		return v
	}
	return sortSchema(v, "")
}

// JSONSchema returns the JSON Schema of T as JSON (pydantic: TypeAdapter.json_schema)
// for the mode, with the default ref template "#/$defs/{model}".
func (a *TypeAdapter[T]) JSONSchema(mode Mode) ([]byte, error) {
	s, err := JSONSchema(a.t, mode)
	if err != nil {
		return nil, err
	}
	return s.AppendJSON(nil)
}
