package openapi

// Contact is the contact information of the API (FastAPI: openapi.models.Contact).
type Contact struct {
	Name string
	// URL is a pydantic AnyUrl: when marshalled, an http(s) URL with an empty
	// path gets a "/" ("http://example.com" becomes "http://example.com/").
	URL   string
	Email string
	Extra *Map[any]
}

// License is the license of the API (FastAPI: openapi.models.License).
type License struct {
	Name       string
	Identifier string
	URL        string // AnyUrl, see [Contact].URL
	Extra      *Map[any]
}

// Info is the metadata of the API (FastAPI: openapi.models.Info).
type Info struct {
	Title          string
	Summary        string
	Description    string
	TermsOfService string
	Contact        *Contact
	License        *License
	Version        string
	Extra          *Map[any]
}

// ServerVariable is a server URL template variable (FastAPI: openapi.models.ServerVariable).
type ServerVariable struct {
	// Enum is omitted when empty (pydantic requires at least one entry).
	Enum        []string
	Default     string
	Description string
	Extra       *Map[any]
}

// Server is a server entry (FastAPI: openapi.models.Server). URL is written as
// given (the pydantic type is AnyUrl | str, and a str is kept verbatim).
type Server struct {
	URL         string
	Description string
	Variables   *Map[*ServerVariable]
	Extra       *Map[any]
}

// Discriminator is the discriminator of a schema (FastAPI: openapi.models.Discriminator).
// The pydantic model ignores unknown keys, so there is no Extra.
type Discriminator struct {
	PropertyName string
	Mapping      *Map[string]
}

// XML is the XML metadata of a schema (FastAPI: openapi.models.XML).
type XML struct {
	Name      string
	Namespace string
	Prefix    string
	Attribute *bool
	Wrapped   *bool
	Extra     *Map[any]
}

// ExternalDocumentation links to external documentation
// (FastAPI: openapi.models.ExternalDocumentation).
type ExternalDocumentation struct {
	Description string
	URL         string // AnyUrl, see [Contact].URL
	Extra       *Map[any]
}

// Tag is a tag with optional metadata (FastAPI: openapi.models.Tag).
type Tag struct {
	Name         string
	Description  string
	ExternalDocs *ExternalDocumentation
	Extra        *Map[any]
}

// SchemaType is the "type" keyword of a schema: one type name ("string") or a
// list of them (["string", "null"]). The zero value is absent. A list with one
// element stays a list, as in JSON Schema.
type SchemaType struct {
	names []string
	list  bool
}

// Type returns the single-name form: "type": "object".
func Type(name string) SchemaType { return SchemaType{names: []string{name}} }

// Types returns the list form: "type": ["string", "null"].
func Types(names ...string) SchemaType { return SchemaType{names: names, list: true} }

// IsZero reports whether the type is absent.
func (t SchemaType) IsZero() bool { return len(t.names) == 0 && !t.list }

// IsList reports whether the type is the list form.
func (t SchemaType) IsList() bool { return t.list }

// Names returns the type names. The slice must not be modified.
func (t SchemaType) Names() []string { return t.names }

// Schema is a JSON Schema 2020-12 object with the OpenAPI 3.1 additions
// (FastAPI: openapi.models.Schema). A schema is either an object or a boolean:
// use [BoolSchema] for the boolean form (pydantic: SchemaOrBool).
//
// A $ref is just a Schema with Ref set (pydantic: Schema | Reference). Numeric
// keywords that FastAPI declares as float (MultipleOf, Maximum,
// ExclusiveMaximum, Minimum, ExclusiveMinimum) are written in Python's float
// repr, so Minimum: Ptr(1.0) becomes "minimum": 1.0.
//
// The string keywords other than Ref ($schema, $vocabulary, $id, $anchor,
// $dynamicAnchor, $dynamicRef, $comment, pattern, format, contentEncoding,
// contentMediaType, title, description) are *string: nil is omitted and a
// pointer to "" is written as "", because pydantic keeps an explicit empty
// string (Field(title="", description="")). Build them with [Ptr]. Ref stays a
// string (an empty "$ref" cannot be represented). Strings of the other models
// are plain strings where empty means omitted.
//
// Keywords are declared in FastAPI's order, which is the output order.
type Schema struct {
	boolean *bool // non-nil: the boolean schema, every other field is ignored

	// Core vocabulary.
	SchemaURI     *string // "$schema"
	Vocabulary    *string // "$vocabulary"
	ID            *string // "$id"
	Anchor        *string // "$anchor"
	DynamicAnchor *string // "$dynamicAnchor"
	Ref           string  // "$ref"
	DynamicRef    *string // "$dynamicRef"
	Defs          *Map[*Schema]
	Comment       *string // "$comment"

	// Applying subschemas.
	AllOf                 []*Schema
	AnyOf                 []*Schema
	OneOf                 []*Schema
	Not                   *Schema
	If                    *Schema
	Then                  *Schema
	Else                  *Schema
	DependentSchemas      *Map[*Schema]
	PrefixItems           []*Schema
	Items                 *Schema
	Contains              *Schema
	Properties            *Map[*Schema]
	PatternProperties     *Map[*Schema]
	AdditionalProperties  *Schema
	PropertyNames         *Schema
	UnevaluatedItems      *Schema
	UnevaluatedProperties *Schema

	// Structural validation.
	Type              SchemaType
	Enum              []any
	Const             any
	MultipleOf        *float64
	Maximum           *float64
	ExclusiveMaximum  *float64
	Minimum           *float64
	ExclusiveMinimum  *float64
	MaxLength         *int
	MinLength         *int
	Pattern           *string
	MaxItems          *int
	MinItems          *int
	UniqueItems       *bool
	MaxContains       *int
	MinContains       *int
	MaxProperties     *int
	MinProperties     *int
	Required          []string
	DependentRequired *Map[[]string]

	// Semantic content with "format".
	Format *string

	// String-encoded data.
	ContentEncoding  *string
	ContentMediaType *string
	ContentSchema    *Schema

	// Meta-data annotations.
	Title       *string
	Description *string
	Default     any
	Deprecated  *bool
	ReadOnly    *bool
	WriteOnly   *bool
	Examples    []any

	// OpenAPI additions.
	Discriminator *Discriminator
	XML           *XML
	ExternalDocs  *ExternalDocumentation
	Example       any // deprecated in OpenAPI 3.1; use Examples

	Extra *Map[any]
}

// BoolSchema returns the boolean schema true or false.
func BoolSchema(v bool) *Schema { return &Schema{boolean: &v} }

// Bool returns the value of a boolean schema. ok is false for an object schema.
func (s *Schema) Bool() (v, ok bool) {
	if s == nil || s.boolean == nil {
		return false, false
	}
	return *s.boolean, true
}

// Example is an example object (FastAPI: openapi.models.Example, a TypedDict).
type Example struct {
	Summary     string
	Description string
	Value       any
	// ExternalValue is an AnyUrl, see [Contact].URL.
	ExternalValue string
	// Ref is a "$ref" to a reusable example. Like any unknown key of the
	// pydantic TypedDict it is written with the extras, after the declared members.
	Ref   string
	Extra *Map[any]
}

// ParameterIn is the location of a parameter (FastAPI: ParameterInType).
type ParameterIn string

// Parameter locations.
const (
	InQuery  ParameterIn = "query"
	InHeader ParameterIn = "header"
	InPath   ParameterIn = "path"
	InCookie ParameterIn = "cookie"
)

// Encoding describes how one property of a form body is encoded
// (FastAPI: openapi.models.Encoding).
type Encoding struct {
	ContentType   string
	Headers       *Map[*Header]
	Style         string
	Explode       *bool
	AllowReserved *bool
	Extra         *Map[any]
}

// MediaType is the content of a request or response for one media type
// (FastAPI: openapi.models.MediaType).
type MediaType struct {
	Schema   *Schema
	Example  any
	Examples *Map[*Example]
	Encoding *Map[*Encoding]
	Extra    *Map[any]
}

// ParameterBase holds the fields shared by [Parameter] and [Header]
// (FastAPI: openapi.models.ParameterBase).
type ParameterBase struct {
	Description   string
	Required      *bool
	Deprecated    *bool
	Style         string
	Explode       *bool
	AllowReserved *bool
	Schema        *Schema
	Example       any
	Examples      *Map[*Example]
	Content       *Map[*MediaType]
}

// Parameter is an operation or path parameter (FastAPI: openapi.models.Parameter).
// The shared fields come first in the output, then name and in, as in the
// pydantic model (the FastAPI generator itself emits name and in first because
// it does not go through this model, see the package documentation).
type Parameter struct {
	ParameterBase
	Name string
	In   ParameterIn
	// Ref, when set, makes the parameter a reference: only {"$ref": Ref} is
	// written (pydantic: Parameter | Reference).
	Ref   string
	Extra *Map[any]
}

// Header is a header object (FastAPI: openapi.models.Header).
type Header struct {
	ParameterBase
	// Ref is a "$ref" to a reusable header. Like any unknown key of the
	// pydantic model it is written with the extras, after the declared members.
	Ref   string
	Extra *Map[any]
}

// RequestBody is the body of a request (FastAPI: openapi.models.RequestBody).
type RequestBody struct {
	Description string
	Content     *Map[*MediaType] // required: a nil Content is written as {}
	Required    *bool
	// Ref, when set, makes the body a reference: only {"$ref": Ref} is written.
	Ref   string
	Extra *Map[any]
}

// Link is a link between a response and an operation (FastAPI: openapi.models.Link).
type Link struct {
	OperationRef string
	OperationID  string
	Parameters   *Map[any]
	RequestBody  any
	Description  string
	Server       *Server
	// Ref is a "$ref" to a reusable link, written with the extras.
	Ref   string
	Extra *Map[any]
}

// Response is one response of an operation (FastAPI: openapi.models.Response).
type Response struct {
	Description string // required: written even when empty
	Headers     *Map[*Header]
	Content     *Map[*MediaType]
	Links       *Map[*Link]
	// Ref, when set, makes the response a reference: only {"$ref": Ref} is written.
	Ref   string
	Extra *Map[any]
}

// SecurityRequirement maps a security scheme name to its scopes
// (FastAPI: dict[str, list[str]]). An empty scope list is written as [].
type SecurityRequirement = *Map[[]string]

// Callback is a map from a runtime expression to a path item
// (FastAPI: dict[str, PathItem] | Reference).
type Callback struct {
	Paths *Map[*PathItem]
	// Ref, when set, makes the callback a reference: only {"$ref": Ref} is written.
	Ref string
}

// Operation is one operation of a path (FastAPI: openapi.models.Operation).
type Operation struct {
	Tags         []string
	Summary      string
	Description  string
	ExternalDocs *ExternalDocumentation
	OperationID  string
	Parameters   []*Parameter
	RequestBody  *RequestBody
	// Responses values are *Response, or any JSON value for specification
	// extensions ("x-" keys), as in pydantic's dict[str, Response | Any].
	Responses  *Map[any]
	Callbacks  *Map[*Callback]
	Deprecated *bool
	Security   []SecurityRequirement
	Servers    []*Server
	Extra      *Map[any]
}

// PathItem describes the operations of one path (FastAPI: openapi.models.PathItem).
type PathItem struct {
	Ref         string // "$ref"
	Summary     string
	Description string
	Get         *Operation
	Put         *Operation
	Post        *Operation
	Delete      *Operation
	Options     *Operation
	Head        *Operation
	Patch       *Operation
	Trace       *Operation
	Servers     []*Server
	Parameters  []*Parameter
	Extra       *Map[any]
}

// Components holds the reusable objects of a document (FastAPI: openapi.models.Components).
type Components struct {
	Schemas         *Map[*Schema]
	Responses       *Map[*Response]
	Parameters      *Map[*Parameter]
	Examples        *Map[*Example]
	RequestBodies   *Map[*RequestBody]
	Headers         *Map[*Header]
	SecuritySchemes *Map[SecurityScheme]
	Links           *Map[*Link]
	// Callbacks values are *Callback, or any JSON value for specification
	// extensions, as in pydantic's dict[str, dict[str, PathItem] | Reference | Any].
	Callbacks *Map[any]
	PathItems *Map[*PathItem]
	Extra     *Map[any]
}

// Document is a whole OpenAPI document (FastAPI: openapi.models.OpenAPI). The
// output starts with "openapi", "info", then the other members in the order
// below: FastAPI writes "paths" before "components".
type Document struct {
	OpenAPI           string
	Info              *Info
	JSONSchemaDialect string
	Servers           []*Server
	// Paths values are *PathItem, or any JSON value (typically a *Map[any]
	// kept verbatim, or a specification extension), as in pydantic's
	// dict[str, PathItem | Any]. See the package documentation for when
	// FastAPI ends up with the verbatim form.
	Paths        *Map[any]
	Webhooks     *Map[*PathItem]
	Components   *Components
	Security     []SecurityRequirement
	Tags         []*Tag
	ExternalDocs *ExternalDocumentation
	Extra        *Map[any]
}
