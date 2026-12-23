package reflectx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// TagPair is one key:"value" pair of a struct tag, with the value unquoted.
type TagPair struct {
	Key, Value string
}

// LexTag splits a struct tag into its key/value pairs. It accepts exactly the
// syntax of reflect.StructTag but, unlike Lookup, reports malformed input and
// duplicate keys instead of silently ignoring them: a tag such as `ge:5` (no
// quotes) would otherwise lose a constraint without any diagnostic.
func LexTag(tag string) ([]TagPair, error) {
	var out []TagPair
	for {
		tag = strings.TrimLeft(tag, " ")
		if tag == "" {
			return out, nil
		}
		i := 0
		for i < len(tag) && tag[i] > ' ' && tag[i] != ':' && tag[i] != '"' && tag[i] != 0x7f {
			i++
		}
		if i == 0 {
			return nil, fmt.Errorf("malformed tag %q: empty key", tag)
		}
		if i >= len(tag) || tag[i] != ':' {
			return nil, fmt.Errorf("malformed tag: expected a colon after key %q", tag[:i])
		}
		key := tag[:i]
		if i+1 >= len(tag) || tag[i+1] != '"' {
			return nil, fmt.Errorf("malformed tag: value of key %q must be a quoted string", key)
		}
		tag = tag[i+1:]
		i = 1
		for i < len(tag) && tag[i] != '"' {
			if tag[i] == '\\' {
				i++
			}
			i++
		}
		if i >= len(tag) {
			return nil, fmt.Errorf("malformed tag: unterminated value of key %q", key)
		}
		value, err := strconv.Unquote(tag[:i+1])
		if err != nil {
			return nil, fmt.Errorf("malformed tag: invalid quoted value for key %q", key)
		}
		tag = tag[i+1:]
		for _, p := range out {
			if p.Key == key {
				return nil, fmt.Errorf("malformed tag: duplicate tag key %q", key)
			}
		}
		out = append(out, TagPair{key, value})
	}
}

// Source identifies where a parameter value comes from. Each constant is
// named after its struct tag key (CLAUDE.md §5.2, docs/design/api.md §4.1).
type Source uint8

// The source tags. SourceNone means the field has no source tag.
const (
	SourceNone Source = iota
	SourcePath
	SourceQuery
	SourceHeader
	SourceCookie
	SourceBody
	SourceForm
	SourceFile
	SourceDepends
	SourceSecurity
)

var sourceNames = [...]string{
	SourceNone: "", SourcePath: "path", SourceQuery: "query", SourceHeader: "header",
	SourceCookie: "cookie", SourceBody: "body", SourceForm: "form", SourceFile: "file",
	SourceDepends: "depends", SourceSecurity: "security",
}

// String returns the tag key ("query"), or "" for SourceNone.
func (s Source) String() string {
	if int(s) < len(sourceNames) {
		return sourceNames[s]
	}
	return fmt.Sprintf("Source(%d)", s)
}

var sourceByKey = func() map[string]Source {
	m := map[string]Source{}
	for s := SourcePath; s <= SourceSecurity; s++ {
		m[sourceNames[s]] = s
	}
	return m
}()

// DepScope is the value of the scope= option of a depends / security tag
// (FastAPI: Depends(scope=...)).
type DepScope uint8

// The dependency scopes. DepScopeUnset means no scope= option was given.
const (
	DepScopeUnset DepScope = iota
	DepScopeFunction
	DepScopeRequest
	DepScopeLifespan
)

// String returns the option value ("request"), or "" for DepScopeUnset.
func (s DepScope) String() string {
	switch s {
	case DepScopeFunction:
		return "function"
	case DepScopeRequest:
		return "request"
	case DepScopeLifespan:
		return "lifespan"
	}
	return ""
}

// DepOptions are the options of a depends / security tag.
type DepOptions struct {
	// NoCache is `nocache` (FastAPI: use_cache=False).
	NoCache bool
	// Scope is `scope=function|request|lifespan` (FastAPI: scope=).
	Scope DepScope
	// MaxConcurrency is `max_concurrency=N` (FastAPI: max_concurrency=); 0 when unset.
	MaxConcurrency int
}

// SourceTag is the parsed source tag of a field.
type SourceTag struct {
	// Source is the tag key; SourceNone if the field has no source tag.
	Source Source
	// Name is the name as written in the tag; "" when omitted.
	Name string
	// Embed is the `embed` option of a body tag (FastAPI: Body(embed=True)).
	Embed bool
	// Scopes are the OAuth2 scopes of a security tag (FastAPI: Security(scopes=[...])).
	Scopes []string
	// Dep holds the options of a depends / security tag.
	Dep DepOptions
	// Optional is the `optional` option of a file tag: the file parameter may be
	// absent (FastAPI: UploadFile | None = None). A file parameter is required
	// otherwise (decision D-049).
	Optional bool
}

// parseSourceTag extracts the (at most one) source tag from pairs.
func parseSourceTag(pairs []TagPair) (SourceTag, error) {
	var found []TagPair
	for _, p := range pairs {
		if _, ok := sourceByKey[p.Key]; ok {
			found = append(found, p)
		}
	}
	switch len(found) {
	case 0:
		return SourceTag{}, nil
	case 1:
	default:
		keys := make([]string, len(found))
		for i, p := range found {
			keys[i] = p.Key
		}
		return SourceTag{}, fmt.Errorf("more than one source tag (%s)", strings.Join(keys, ", "))
	}
	p := found[0]
	st := SourceTag{Source: sourceByKey[p.Key]}
	var err error
	switch st.Source {
	case SourceDepends:
		var opts []string
		if p.Value != "" {
			opts = strings.Split(p.Value, ",")
		}
		st.Dep, err = parseDepOptions(p.Key, opts)
	case SourceSecurity:
		scopes, rest, hasOpts := strings.Cut(p.Value, ",")
		if f := strings.Fields(scopes); len(f) > 0 {
			st.Scopes = f
		}
		if hasOpts {
			st.Dep, err = parseDepOptions(p.Key, strings.Split(rest, ","))
		}
	case SourceBody:
		var opts string
		var has bool
		st.Name, opts, has = strings.Cut(p.Value, ",")
		if has {
			for _, o := range strings.Split(opts, ",") {
				switch strings.TrimSpace(o) {
				case "embed":
					if st.Embed {
						return SourceTag{}, fmt.Errorf("%s: duplicate option %q", p.Key, o)
					}
					st.Embed = true
				case "":
					return SourceTag{}, fmt.Errorf("%s: empty option", p.Key)
				default:
					return SourceTag{}, fmt.Errorf("%s: unknown option %q", p.Key, o)
				}
			}
		}
	case SourceFile:
		var opts string
		var has bool
		st.Name, opts, has = strings.Cut(p.Value, ",")
		if has {
			for _, o := range strings.Split(opts, ",") {
				switch strings.TrimSpace(o) {
				case "optional":
					if st.Optional {
						return SourceTag{}, fmt.Errorf("%s: duplicate option %q", p.Key, o)
					}
					st.Optional = true
				case "":
					return SourceTag{}, fmt.Errorf("%s: empty option", p.Key)
				default:
					return SourceTag{}, fmt.Errorf("%s: unknown option %q", p.Key, o)
				}
			}
		}
	default:
		var opts string
		var has bool
		st.Name, opts, has = strings.Cut(p.Value, ",")
		if has {
			return SourceTag{}, fmt.Errorf("%s: unknown option %q", p.Key, opts)
		}
	}
	if err != nil {
		return SourceTag{}, err
	}
	return st, nil
}

func parseDepOptions(key string, items []string) (DepOptions, error) {
	var o DepOptions
	var seenNoCache, seenScope, seenMax bool
	for _, raw := range items {
		item := strings.TrimSpace(raw)
		name, val, hasVal := strings.Cut(item, "=")
		switch name {
		case "":
			return DepOptions{}, fmt.Errorf("%s: empty option", key)
		case "nocache":
			if hasVal {
				return DepOptions{}, fmt.Errorf("%s: option nocache takes no value", key)
			}
			if seenNoCache {
				return DepOptions{}, fmt.Errorf("%s: duplicate option nocache", key)
			}
			seenNoCache, o.NoCache = true, true
		case "scope":
			if seenScope {
				return DepOptions{}, fmt.Errorf("%s: duplicate option scope", key)
			}
			seenScope = true
			switch val {
			case "function":
				o.Scope = DepScopeFunction
			case "request":
				o.Scope = DepScopeRequest
			case "lifespan":
				o.Scope = DepScopeLifespan
			default:
				return DepOptions{}, fmt.Errorf("%s: option scope must be function, request or lifespan, got %q", key, val)
			}
		case "max_concurrency":
			if seenMax {
				return DepOptions{}, fmt.Errorf("%s: duplicate option max_concurrency", key)
			}
			seenMax = true
			n, err := strconv.Atoi(val)
			if !hasVal || err != nil || n < 1 {
				return DepOptions{}, fmt.Errorf("%s: option max_concurrency must be an integer >= 1, got %q", key, val)
			}
			o.MaxConcurrency = n
		default:
			return DepOptions{}, fmt.Errorf("%s: unknown option %q", key, item)
		}
	}
	return o, nil
}

// Number is a numeric constraint value. Int is valid when IsInt; Float always
// holds the value as a float64. Raw is the text as written in the tag, so a
// consumer can keep the integer / float distinction pydantic makes in error
// contexts and in JSON Schema.
type Number struct {
	Raw   string
	IsInt bool
	Int   int64
	Float float64
}

func parseNumber(key, s string) (*Number, error) {
	if i, err := strconv.ParseInt(s, 10, 64); err == nil {
		return &Number{Raw: s, IsInt: true, Int: i, Float: float64(i)}, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%s: %q is not a finite number", key, s)
	}
	return &Number{Raw: s, Float: f}, nil
}

func parseLength(key, s string) (*int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("%s: %q is not a non-negative integer", key, s)
	}
	return &n, nil
}

// Constraints are the validation tags of docs/design/api.md §4.2 (pydantic
// Field() constraints). A nil pointer / nil slice means the tag is absent.
// Whether a constraint applies to the field's type is checked by the schema
// compiler, which knows the type.
type Constraints struct {
	Gt, Ge, Lt, Le, MultipleOf *Number
	MinLength, MaxLength       *int
	// Pattern is a validated RE2 expression (the text as written).
	Pattern *string
	// Enum lists the `enum:"a,b"` members as text (Literal["a", "b"]).
	Enum []string
	// Items holds the `items_` tags (items_gt:"0", items_min_length:"3", ...): the
	// constraints of the elements of a slice or array, or of the values of a map
	// (pydantic: list[Annotated[int, Field(gt=0)]]). nil when there are none. Only
	// one level exists: Items.Items is always nil, and the tags of an element of an
	// element (items_items_gt) are rejected by ParseFieldTags.
	Items *Constraints
}

// ItemsPrefix is the prefix that turns a constraint tag into the same constraint on
// the elements of a slice, array or map (`items_gt:"0"`).
const ItemsPrefix = "items_"

// itemKeys are the constraint tags that may follow ItemsPrefix, in the order the
// error messages list them.
var itemKeys = []string{"gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length", "pattern", "enum"}

// setConstraint parses the constraint tag name (gt, ge, ... enum) with the value
// into c. key is the key as written in the tag (items_gt), for the error messages.
// It reports false when name is not a constraint tag.
func setConstraint(c *Constraints, key, name, value string) (ok bool, err error) {
	ok = true
	switch name {
	case "gt":
		c.Gt, err = parseNumber(key, value)
	case "ge":
		c.Ge, err = parseNumber(key, value)
	case "lt":
		c.Lt, err = parseNumber(key, value)
	case "le":
		c.Le, err = parseNumber(key, value)
	case "multiple_of":
		c.MultipleOf, err = parseNumber(key, value)
		if err == nil && c.MultipleOf.Float <= 0 {
			err = fmt.Errorf("%s: %q must be greater than 0", key, value)
		}
	case "min_length":
		c.MinLength, err = parseLength(key, value)
	case "max_length":
		c.MaxLength, err = parseLength(key, value)
	case "pattern":
		if _, cerr := regexp.Compile(value); cerr != nil {
			err = fmt.Errorf("%s: invalid regular expression %q: %w", key, value, cerr)
		} else {
			v := value
			c.Pattern = &v
		}
	case "enum":
		c.Enum, err = parseEnum(value)
		if err != nil && key != name {
			err = fmt.Errorf("%s: %w", key, err)
		}
	default:
		ok = false
	}
	return ok, err
}

// parseItemTag handles a key that starts with ItemsPrefix: the constraint of the same
// name on the elements.
func parseItemTag(c *Constraints, key, value string) error {
	name := strings.TrimPrefix(key, ItemsPrefix)
	if strings.HasPrefix(name, ItemsPrefix) {
		return fmt.Errorf("%s: only one level of items_ exists (the constraints of the elements of the elements are not supported: give the inner type a named type with a Validate method)", key)
	}
	if c.Items == nil {
		c.Items = &Constraints{}
	}
	ok, err := setConstraint(c.Items, key, name, value)
	if !ok {
		return fmt.Errorf("unknown tag %q: the tags that may follow %q are %s", key, ItemsPrefix, strings.Join(itemKeys, ", "))
	}
	return err
}

// Meta is the documentation / default part of the tags.
type Meta struct {
	// Format is `format:"..."` (json_schema_extra format).
	Format *string
	// Default is the raw `default:"..."` text: the scalar's input
	// representation, or JSON for composite types. nil when absent
	// (`default:""` is a valid, present, empty default).
	Default     *string
	Title       *string
	Description *string
	// Examples is the raw JSON array of `examples:"[...]"`.
	Examples json.RawMessage
	// The boolean tags below are presence-based: deprecated, hidden, required.
	Deprecated bool
	Hidden     bool
	Required   bool
}

// JSONTag is the parsed json struct tag. Only what the framework needs is
// kept: the name and the omit options.
type JSONTag struct {
	Present   bool
	Name      string
	Skip      bool // json:"-"
	OmitEmpty bool
	OmitZero  bool
	String    bool
}

func parseJSONTag(v string) JSONTag {
	t := JSONTag{Present: true}
	if v == "-" {
		t.Skip = true
		return t
	}
	name, opts, _ := strings.Cut(v, ",")
	t.Name = name
	for opts != "" {
		var o string
		o, opts, _ = strings.Cut(opts, ",")
		switch o {
		case "omitempty":
			t.OmitEmpty = true
		case "omitzero":
			t.OmitZero = true
		case "string":
			t.String = true
		}
	}
	return t
}

// UnionTag is the parsed `discriminator` and `union_mode` tags (docs/design/union.md §3.2).
type UnionTag struct {
	// Discriminator is nil when the tag is absent. Its value is the external name of
	// the members' tag field ("pet_type": Field(discriminator="pet_type")), "" for
	// the mark on the tag field of a member struct (`discriminator:""`), or "-" to
	// ignore the members' marks and match in smart mode.
	Discriminator *string
	// Mode is the `union_mode` tag: "smart" or "left_to_right"; "" when absent.
	Mode string
}

// UnionModeLeftToRight and UnionModeSmart are the values of the union_mode tag.
const (
	UnionModeSmart       = "smart"
	UnionModeLeftToRight = "left_to_right"
)

// FieldTags is everything parsed from a field's struct tag.
type FieldTags struct {
	Source      SourceTag
	JSON        JSONTag
	Constraints Constraints
	Meta        Meta
	// Union holds the discriminator and union_mode tags of a union-typed field
	// (or the discriminator mark of a member struct's tag field).
	Union UnionTag
	// FirstConstraintTag is the first constraint / default / documentation
	// tag key present (gt, default, description, ...), or "". The plan builder
	// uses it to reject such tags on a field that has no source tag.
	FirstConstraintTag string
}

// constraintKeys are the tags that are meaningful on a parameter or body
// field, and therefore rejected on a depends / security field.
var constraintKeys = map[string]struct{}{
	"gt": {}, "ge": {}, "lt": {}, "le": {}, "multiple_of": {}, "min_length": {}, "max_length": {},
	"pattern": {}, "enum": {}, "format": {}, "default": {}, "required": {}, "title": {},
	"description": {}, "examples": {}, "deprecated": {}, "hidden": {}, "discriminator": {}, "union_mode": {},
}

// ParseFieldTags parses the struct tag of one field: the source tag, the
// json tag, constraints, defaults and documentation. Unknown keys (db, yaml,
// ...) are ignored. Malformed syntax, bad values and invalid combinations
// are errors; the caller attaches the field name.
func ParseFieldTags(tag string) (FieldTags, error) {
	pairs, err := LexTag(tag)
	if err != nil {
		return FieldTags{}, err
	}
	if err := checkTypos(pairs); err != nil {
		return FieldTags{}, err
	}
	var ft FieldTags
	if ft.Source, err = parseSourceTag(pairs); err != nil {
		return FieldTags{}, err
	}
	firstConstraint := ""
	for _, p := range pairs {
		_, isConstraintKey := constraintKeys[p.Key]
		if (isConstraintKey || strings.HasPrefix(p.Key, ItemsPrefix)) && firstConstraint == "" {
			firstConstraint = p.Key
		}
		if strings.HasPrefix(p.Key, ItemsPrefix) {
			if ierr := parseItemTag(&ft.Constraints, p.Key, p.Value); ierr != nil {
				return FieldTags{}, ierr
			}
			continue
		}
		if isCons, cerr := setConstraint(&ft.Constraints, p.Key, p.Key, p.Value); isCons {
			if cerr != nil {
				return FieldTags{}, cerr
			}
			continue
		}
		switch p.Key {
		case "json":
			ft.JSON = parseJSONTag(p.Value)
		case "format":
			v := p.Value
			ft.Meta.Format = &v
		case "default":
			v := p.Value
			ft.Meta.Default = &v
		case "title":
			v := p.Value
			ft.Meta.Title = &v
		case "description":
			v := p.Value
			ft.Meta.Description = &v
		case "examples":
			ft.Meta.Examples, err = parseExamples(p.Value)
		case "deprecated":
			ft.Meta.Deprecated, err = parseBoolTag(p.Key, p.Value)
		case "hidden":
			ft.Meta.Hidden, err = parseBoolTag(p.Key, p.Value)
		case "required":
			ft.Meta.Required, err = parseBoolTag(p.Key, p.Value)
		case "discriminator":
			v := p.Value
			ft.Union.Discriminator = &v
		case "union_mode":
			switch p.Value {
			case UnionModeSmart, UnionModeLeftToRight:
				ft.Union.Mode = p.Value
			default:
				err = fmt.Errorf("union_mode: %q must be %q or %q", p.Value, UnionModeSmart, UnionModeLeftToRight)
			}
		}
		if err != nil {
			return FieldTags{}, err
		}
	}
	if ft.Meta.Required && ft.Meta.Default != nil {
		return FieldTags{}, errors.New("required and default cannot be combined")
	}
	ft.FirstConstraintTag = firstConstraint
	if s := ft.Source.Source; (s == SourceDepends || s == SourceSecurity) && firstConstraint != "" {
		return FieldTags{}, fmt.Errorf("tag %q is not allowed on a %s field", firstConstraint, s)
	}
	return ft, nil
}

// parseBoolTag implements the boolean tag rule of docs/design/api.md §4.2:
// "" and "true" are true, "false" is false, anything else is an error.
func parseBoolTag(key, v string) (bool, error) {
	switch v {
	case "", "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s: %q is not a boolean (use \"\", \"true\" or \"false\")", key, v)
}

// parseEnum splits `enum:"a,b,c"`. A member containing a comma or a backslash
// escapes it with a backslash (`a\,b`, `c\\d`).
func parseEnum(v string) ([]string, error) {
	if v == "" {
		return nil, errors.New("enum: no members")
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '\\':
			if i+1 >= len(v) || (v[i+1] != ',' && v[i+1] != '\\') {
				return nil, fmt.Errorf("enum: invalid escape in %q (only \\, and \\\\ are allowed)", v)
			}
			i++
			cur.WriteByte(v[i])
		case ',':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, cur.String()), nil
}

func parseExamples(v string) (json.RawMessage, error) {
	b := []byte(v)
	if !json.Valid(b) || !bytes.HasPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte("[")) {
		return nil, fmt.Errorf("examples: %q is not a JSON array", v)
	}
	return json.RawMessage(bytes.Clone(b)), nil
}

// ExtraMode is the `extra` model setting (pydantic: model_config["extra"]).
type ExtraMode uint8

// The extra modes. ExtraDefault means the setting is absent (pydantic: ignore,
// but FastAPI's param models treat it as such too).
const (
	ExtraDefault ExtraMode = iota
	ExtraForbid
	ExtraAllow
	ExtraIgnore
)

// BytesMode is how a []byte is written in a JSON string (pydantic: the values of
// val_json_bytes and ser_json_bytes).
type BytesMode uint8

// The bytes modes. BytesUTF8 is the default: the string's UTF-8 bytes.
const (
	BytesUTF8 BytesMode = iota
	BytesBase64
	BytesHex
)

// String returns the name pydantic uses ("utf8", "base64", "hex").
func (m BytesMode) String() string {
	switch m {
	case BytesBase64:
		return "base64"
	case BytesHex:
		return "hex"
	}
	return "utf8"
}

// ParseBytesMode converts "utf8", "base64" or "hex" to a BytesMode.
func ParseBytesMode(s string) (BytesMode, bool) {
	switch s {
	case "utf8":
		return BytesUTF8, true
	case "base64":
		return BytesBase64, true
	case "hex":
		return BytesHex, true
	}
	return BytesUTF8, false
}

// ModelConfig is the model-level configuration written on blank-identifier
// fields (`_ struct{} `extra:"forbid" description:"..."“, api.md §4.3).
type ModelConfig struct {
	Extra       ExtraMode
	Title       *string
	Description *string
	Examples    json.RawMessage
	// ValJSONBytes and SerJSONBytes are `val_json_bytes` and `ser_json_bytes`
	// (pydantic: model_config["val_json_bytes"], ["ser_json_bytes"]): how the
	// []byte members of the model are read from and written to a JSON string. The
	// zero value is BytesUTF8; the Set flags tell an explicit "utf8" apart.
	ValJSONBytes, SerJSONBytes BytesMode
	valBytesSet, serBytesSet   bool
}

// ParseModelConfig parses the tag of a blank-identifier field. Unknown keys
// are ignored.
func ParseModelConfig(tag string) (ModelConfig, error) {
	pairs, err := LexTag(tag)
	if err != nil {
		return ModelConfig{}, err
	}
	if err := checkTypos(pairs); err != nil {
		return ModelConfig{}, err
	}
	var mc ModelConfig
	for _, p := range pairs {
		switch p.Key {
		case "extra":
			switch p.Value {
			case "forbid":
				mc.Extra = ExtraForbid
			case "allow":
				mc.Extra = ExtraAllow
			case "ignore":
				mc.Extra = ExtraIgnore
			default:
				return ModelConfig{}, fmt.Errorf("extra: %q must be forbid, allow or ignore", p.Value)
			}
		case "title":
			v := p.Value
			mc.Title = &v
		case "description":
			v := p.Value
			mc.Description = &v
		case "examples":
			if mc.Examples, err = parseExamples(p.Value); err != nil {
				return ModelConfig{}, err
			}
		case "val_json_bytes", "ser_json_bytes":
			m, ok := ParseBytesMode(p.Value)
			if !ok {
				return ModelConfig{}, fmt.Errorf("%s: %q must be utf8, base64 or hex", p.Key, p.Value)
			}
			if p.Key == "val_json_bytes" {
				mc.ValJSONBytes, mc.valBytesSet = m, true
			} else {
				mc.SerJSONBytes, mc.serBytesSet = m, true
			}
		}
	}
	return mc, nil
}

// merge folds src into dst; setting the same key twice is an error.
func (dst *ModelConfig) merge(src ModelConfig) error {
	if src.Extra != ExtraDefault {
		if dst.Extra != ExtraDefault {
			return errors.New("extra is set more than once")
		}
		dst.Extra = src.Extra
	}
	if src.Title != nil {
		if dst.Title != nil {
			return errors.New("title is set more than once")
		}
		dst.Title = src.Title
	}
	if src.Description != nil {
		if dst.Description != nil {
			return errors.New("description is set more than once")
		}
		dst.Description = src.Description
	}
	if src.Examples != nil {
		if dst.Examples != nil {
			return errors.New("examples is set more than once")
		}
		dst.Examples = src.Examples
	}
	if src.valBytesSet {
		if dst.valBytesSet {
			return errors.New("val_json_bytes is set more than once")
		}
		dst.ValJSONBytes, dst.valBytesSet = src.ValJSONBytes, true
	}
	if src.serBytesSet {
		if dst.serBytesSet {
			return errors.New("ser_json_bytes is set more than once")
		}
		dst.SerJSONBytes, dst.serBytesSet = src.SerJSONBytes, true
	}
	return nil
}

// override returns dst with every key that src sets replaced by src's
// value: the more specific model wins over the embedded one (pydantic: a
// subclass's model_config overrides its parent's).
func (dst ModelConfig) override(src ModelConfig) ModelConfig {
	if src.Extra != ExtraDefault {
		dst.Extra = src.Extra
	}
	if src.Title != nil {
		dst.Title = src.Title
	}
	if src.Description != nil {
		dst.Description = src.Description
	}
	if src.Examples != nil {
		dst.Examples = src.Examples
	}
	if src.valBytesSet {
		dst.ValJSONBytes, dst.valBytesSet = src.ValJSONBytes, true
	}
	if src.serBytesSet {
		dst.SerJSONBytes, dst.serBytesSet = src.SerJSONBytes, true
	}
	return dst
}

// knownTagKeys are the keys this package interprets, in the order suggestions
// are searched.
var knownTagKeys = func() []string {
	keys := []string{"json", "extra"}
	for s := SourcePath; s <= SourceSecurity; s++ {
		keys = append(keys, sourceNames[s])
	}
	return append(keys, "gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length", "pattern", "enum",
		"format", "default", "required", "title", "description", "examples", "deprecated", "hidden",
		"discriminator", "union_mode", "val_json_bytes", "ser_json_bytes")
}()

// foreignTagKeys are well-known keys of other libraries; they are never
// reported as typos of ours.
var foreignTagKeys = map[string]struct{}{
	"xml": {}, "yaml": {}, "yml": {}, "toml": {}, "db": {}, "bson": {}, "gorm": {}, "sql": {}, "validate": {},
	"validator": {}, "binding": {}, "mapstructure": {}, "msgpack": {}, "protobuf": {}, "pb": {}, "arg": {},
	"graphql": {}, "metadata": {}, "env": {}, "csv": {}, "ini": {}, "uri": {}, "param": {}, "name": {},
	"type": {}, "tag": {}, "doc": {}, "id": {}, "long": {}, "short": {}, "flag": {}, "koanf": {}, "hcl": {},
	"cbor": {}, "avro": {}, "parquet": {}, "spanner": {}, "dynamodbav": {}, "firestore": {}, "datastore": {},
	"ldap": {}, "redis": {}, "column": {}, "table": {}, "index": {}, "primary": {}, "unique": {}, "mapping": {},
	"label": {}, "comment": {}, "len": {}, "help": {}, "kong": {},
}

func normalizeKey(k string) string {
	var b strings.Builder
	for i := 0; i < len(k); i++ {
		switch c := k[i]; {
		case c == '_' || c == '-':
		case c >= 'A' && c <= 'Z':
			b.WriteByte(c + ('a' - 'A'))
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// checkTypos reports unknown tag keys that look like a misspelling of a key of
// this package (maxlength, min_len, extras, gte, ...): such a tag would
// otherwise be ignored silently and the constraint lost. A key is suspicious
// when, ignoring case, '_' and '-', it is within edit distance 2 of a known key
// (1 for short keys) or is a prefix (4+ letters) of one. Keys of other
// libraries are left alone.
func checkTypos(pairs []TagPair) error {
	for _, p := range pairs {
		if isKnownKey(p.Key) || strings.HasPrefix(p.Key, ItemsPrefix) {
			continue // the items_ keys are checked by parseItemTag
		}
		if p.Key == "items" || strings.HasPrefix(p.Key, "item_") {
			// the constraint of the elements: items_gt, not item_gt
			suffix := strings.TrimPrefix(strings.TrimPrefix(p.Key, "items"), "item_")
			return fmt.Errorf("unknown tag %q; did you mean %q? (the constraints of the elements are written items_gt, items_min_length, ...)", p.Key, ItemsPrefix+strings.TrimPrefix(suffix, "_"))
		}
		if _, ok := foreignTagKeys[p.Key]; ok {
			continue
		}
		nk := normalizeKey(p.Key)
		if len(nk) < 3 {
			continue
		}
		best, bestD := "", 1<<30
		for _, k := range knownTagKeys {
			nk2 := normalizeKey(k)
			d := levenshtein(nk, nk2)
			limit := 2
			if len(nk2) <= 3 {
				limit = 1
			}
			if d > limit {
				d = 1 << 30
				if len(nk) >= 4 && len(nk) < len(nk2) && strings.HasPrefix(nk2, nk) {
					d = len(nk2) - len(nk) // prefix abbreviation
				}
			}
			if d < bestD {
				best, bestD = k, d
			}
		}
		if best != "" && bestD < 1<<30 {
			return fmt.Errorf("unknown tag %q; did you mean %q? (unknown tags are ignored, so a misspelled constraint would be lost)", p.Key, best)
		}
	}
	return nil
}

func isKnownKey(k string) bool {
	for _, kk := range knownTagKeys {
		if kk == k {
			return true
		}
	}
	return false
}

// levenshtein is the edit distance between a and b (byte-wise; tag keys are ASCII).
func levenshtein(a, b string) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}
