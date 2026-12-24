package openapi

import (
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The appendJSON methods are the implementation of the serialization. Each
// begins with the nil check that appends null (the caller then drops the member);
// the exported MarshalJSON and AppendJSON methods at the end wrap them.

func (c *Contact) appendJSON(dst []byte, depth int) ([]byte, error) {
	if c == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("name", c.Name)
	w.url("url", c.URL)
	w.str("email", c.Email)
	w.extra(c.Extra)
	return w.done()
}

func (l *License) appendJSON(dst []byte, depth int) ([]byte, error) {
	if l == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("name", l.Name)
	w.str("identifier", l.Identifier)
	w.url("url", l.URL)
	w.extra(l.Extra)
	return w.done()
}

func (i *Info) appendJSON(dst []byte, depth int) ([]byte, error) {
	if i == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("title", i.Title)
	w.str("summary", i.Summary)
	w.str("description", i.Description)
	w.str("termsOfService", i.TermsOfService)
	putPtr(&w, "contact", i.Contact)
	putPtr(&w, "license", i.License)
	w.reqStr("version", i.Version)
	w.extra(i.Extra)
	return w.done()
}

func (v *ServerVariable) appendJSON(dst []byte, depth int) ([]byte, error) {
	if v == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	if len(v.Enum) > 0 {
		w.strs("enum", v.Enum)
	}
	w.reqStr("default", v.Default)
	w.str("description", v.Description)
	w.extra(v.Extra)
	return w.done()
}

func (s *Server) appendJSON(dst []byte, depth int) ([]byte, error) {
	if s == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("url", s.URL)
	w.str("description", s.Description)
	putMap(&w, "variables", s.Variables)
	w.extra(s.Extra)
	return w.done()
}

func (d *Discriminator) appendJSON(dst []byte, depth int) ([]byte, error) {
	if d == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("propertyName", d.PropertyName)
	putMap(&w, "mapping", d.Mapping)
	return w.done()
}

func (x *XML) appendJSON(dst []byte, depth int) ([]byte, error) {
	if x == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("name", x.Name)
	w.str("namespace", x.Namespace)
	w.str("prefix", x.Prefix)
	w.boolp("attribute", x.Attribute)
	w.boolp("wrapped", x.Wrapped)
	w.extra(x.Extra)
	return w.done()
}

func (e *ExternalDocumentation) appendJSON(dst []byte, depth int) ([]byte, error) {
	if e == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("description", e.Description)
	w.reqStr("url", normalizeAnyURL(e.URL))
	w.extra(e.Extra)
	return w.done()
}

func (t *Tag) appendJSON(dst []byte, depth int) ([]byte, error) {
	if t == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("name", t.Name)
	w.str("description", t.Description)
	putPtr(&w, "externalDocs", t.ExternalDocs)
	w.extra(t.Extra)
	return w.done()
}

func (s *Schema) appendJSON(dst []byte, depth int) ([]byte, error) {
	if s == nil {
		return append(dst, "null"...), nil
	}
	if s.boolean != nil {
		return strconv.AppendBool(dst, *s.boolean), nil
	}
	w := newObjW(dst, depth)
	w.strp("$schema", s.SchemaURI)
	w.strp("$vocabulary", s.Vocabulary)
	w.strp("$id", s.ID)
	w.strp("$anchor", s.Anchor)
	w.strp("$dynamicAnchor", s.DynamicAnchor)
	w.str("$ref", s.Ref)
	w.strp("$dynamicRef", s.DynamicRef)
	putMap(&w, "$defs", s.Defs)
	w.strp("$comment", s.Comment)
	putList(&w, "allOf", s.AllOf)
	putList(&w, "anyOf", s.AnyOf)
	putList(&w, "oneOf", s.OneOf)
	putPtr(&w, "not", s.Not)
	putPtr(&w, "if", s.If)
	putPtr(&w, "then", s.Then)
	putPtr(&w, "else", s.Else)
	putMap(&w, "dependentSchemas", s.DependentSchemas)
	putList(&w, "prefixItems", s.PrefixItems)
	putPtr(&w, "items", s.Items)
	putPtr(&w, "contains", s.Contains)
	putMap(&w, "properties", s.Properties)
	putMap(&w, "patternProperties", s.PatternProperties)
	putPtr(&w, "additionalProperties", s.AdditionalProperties)
	putPtr(&w, "propertyNames", s.PropertyNames)
	putPtr(&w, "unevaluatedItems", s.UnevaluatedItems)
	putPtr(&w, "unevaluatedProperties", s.UnevaluatedProperties)
	if !s.Type.IsZero() {
		w.begin("type")
		if s.Type.list || len(s.Type.names) != 1 {
			w.b = appendStrings(w.b, s.Type.names)
		} else {
			w.b = jsonx.AppendString(w.b, s.Type.names[0])
		}
		w.n++
	}
	w.anys("enum", s.Enum)
	w.anyv("const", s.Const)
	w.floatp("multipleOf", s.MultipleOf)
	w.floatp("maximum", s.Maximum)
	w.floatp("exclusiveMaximum", s.ExclusiveMaximum)
	w.floatp("minimum", s.Minimum)
	w.floatp("exclusiveMinimum", s.ExclusiveMinimum)
	w.intp("maxLength", s.MaxLength)
	w.intp("minLength", s.MinLength)
	w.strp("pattern", s.Pattern)
	w.intp("maxItems", s.MaxItems)
	w.intp("minItems", s.MinItems)
	w.boolp("uniqueItems", s.UniqueItems)
	w.intp("maxContains", s.MaxContains)
	w.intp("minContains", s.MinContains)
	w.intp("maxProperties", s.MaxProperties)
	w.intp("minProperties", s.MinProperties)
	w.strs("required", s.Required)
	putMap(&w, "dependentRequired", s.DependentRequired)
	w.strp("format", s.Format)
	w.strp("contentEncoding", s.ContentEncoding)
	w.strp("contentMediaType", s.ContentMediaType)
	putPtr(&w, "contentSchema", s.ContentSchema)
	w.strp("title", s.Title)
	w.strp("description", s.Description)
	w.anyv("default", s.Default)
	w.boolp("deprecated", s.Deprecated)
	w.boolp("readOnly", s.ReadOnly)
	w.boolp("writeOnly", s.WriteOnly)
	w.anys("examples", s.Examples)
	putPtr(&w, "discriminator", s.Discriminator)
	putPtr(&w, "xml", s.XML)
	putPtr(&w, "externalDocs", s.ExternalDocs)
	w.anyv("example", s.Example)
	w.extra(s.Extra)
	return w.done()
}

func (e *Example) appendJSON(dst []byte, depth int) ([]byte, error) {
	if e == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("summary", e.Summary)
	w.str("description", e.Description)
	w.anyv("value", e.Value)
	w.url("externalValue", e.ExternalValue)
	w.refExtra(e.Ref, e.Extra)
	return w.done()
}

func (e *Encoding) appendJSON(dst []byte, depth int) ([]byte, error) {
	if e == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("contentType", e.ContentType)
	putMap(&w, "headers", e.Headers)
	w.str("style", e.Style)
	w.boolp("explode", e.Explode)
	w.boolp("allowReserved", e.AllowReserved)
	w.extra(e.Extra)
	return w.done()
}

func (m *MediaType) appendJSON(dst []byte, depth int) ([]byte, error) {
	if m == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	putPtr(&w, "schema", m.Schema)
	w.anyv("example", m.Example)
	putMap(&w, "examples", m.Examples)
	putMap(&w, "encoding", m.Encoding)
	w.extra(m.Extra)
	return w.done()
}

func (b *ParameterBase) write(w *objW) {
	w.str("description", b.Description)
	w.boolp("required", b.Required)
	w.boolp("deprecated", b.Deprecated)
	w.str("style", b.Style)
	w.boolp("explode", b.Explode)
	w.boolp("allowReserved", b.AllowReserved)
	putPtr(w, "schema", b.Schema)
	w.anyv("example", b.Example)
	putMap(w, "examples", b.Examples)
	putMap(w, "content", b.Content)
}

func (p *Parameter) appendJSON(dst []byte, depth int) ([]byte, error) {
	if p == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	if p.Ref != "" {
		w.reqStr("$ref", p.Ref)
		return w.done()
	}
	p.write(&w)
	w.reqStr("name", p.Name)
	w.reqStr("in", string(p.In))
	w.extra(p.Extra)
	return w.done()
}

func (h *Header) appendJSON(dst []byte, depth int) ([]byte, error) {
	if h == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	h.write(&w)
	w.refExtra(h.Ref, h.Extra)
	return w.done()
}

func (r *RequestBody) appendJSON(dst []byte, depth int) ([]byte, error) {
	if r == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	if r.Ref != "" {
		w.reqStr("$ref", r.Ref)
		return w.done()
	}
	w.str("description", r.Description)
	putMapAlways(&w, "content", r.Content)
	w.boolp("required", r.Required)
	w.extra(r.Extra)
	return w.done()
}

func (l *Link) appendJSON(dst []byte, depth int) ([]byte, error) {
	if l == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("operationRef", l.OperationRef)
	w.str("operationId", l.OperationID)
	putMap(&w, "parameters", l.Parameters)
	w.anyv("requestBody", l.RequestBody)
	w.str("description", l.Description)
	putPtr(&w, "server", l.Server)
	w.refExtra(l.Ref, l.Extra)
	return w.done()
}

func (r *Response) appendJSON(dst []byte, depth int) ([]byte, error) {
	if r == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	if r.Ref != "" {
		w.reqStr("$ref", r.Ref)
		return w.done()
	}
	w.reqStr("description", r.Description)
	putMap(&w, "headers", r.Headers)
	putMap(&w, "content", r.Content)
	putMap(&w, "links", r.Links)
	w.extra(r.Extra)
	return w.done()
}

func (c *Callback) appendJSON(dst []byte, depth int) ([]byte, error) {
	if c == nil {
		return append(dst, "null"...), nil
	}
	if c.Ref != "" {
		w := newObjW(dst, depth)
		w.reqStr("$ref", c.Ref)
		return w.done()
	}
	return appendMap(dst, c.Paths, depth)
}

func (o *Operation) appendJSON(dst []byte, depth int) ([]byte, error) {
	if o == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.strs("tags", o.Tags)
	w.str("summary", o.Summary)
	w.str("description", o.Description)
	putPtr(&w, "externalDocs", o.ExternalDocs)
	w.str("operationId", o.OperationID)
	putList(&w, "parameters", o.Parameters)
	putPtr(&w, "requestBody", o.RequestBody)
	putMap(&w, "responses", o.Responses)
	putMap(&w, "callbacks", o.Callbacks)
	w.boolp("deprecated", o.Deprecated)
	putSecurity(&w, "security", o.Security)
	putList(&w, "servers", o.Servers)
	w.extra(o.Extra)
	return w.done()
}

func (p *PathItem) appendJSON(dst []byte, depth int) ([]byte, error) {
	if p == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("$ref", p.Ref)
	w.str("summary", p.Summary)
	w.str("description", p.Description)
	putPtr(&w, "get", p.Get)
	putPtr(&w, "put", p.Put)
	putPtr(&w, "post", p.Post)
	putPtr(&w, "delete", p.Delete)
	putPtr(&w, "options", p.Options)
	putPtr(&w, "head", p.Head)
	putPtr(&w, "patch", p.Patch)
	putPtr(&w, "trace", p.Trace)
	putList(&w, "servers", p.Servers)
	putList(&w, "parameters", p.Parameters)
	w.extra(p.Extra)
	return w.done()
}

func (c *Components) appendJSON(dst []byte, depth int) ([]byte, error) {
	if c == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	putMap(&w, "schemas", c.Schemas)
	putMap(&w, "responses", c.Responses)
	putMap(&w, "parameters", c.Parameters)
	putMap(&w, "examples", c.Examples)
	putMap(&w, "requestBodies", c.RequestBodies)
	putMap(&w, "headers", c.Headers)
	putMap(&w, "securitySchemes", c.SecuritySchemes)
	putMap(&w, "links", c.Links)
	putMap(&w, "callbacks", c.Callbacks)
	putMap(&w, "pathItems", c.PathItems)
	w.extra(c.Extra)
	return w.done()
}

func (d *Document) appendJSON(dst []byte, depth int) ([]byte, error) {
	if d == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("openapi", d.OpenAPI)
	putPtr(&w, "info", d.Info)
	w.str("jsonSchemaDialect", d.JSONSchemaDialect)
	putList(&w, "servers", d.Servers)
	putMap(&w, "paths", d.Paths)
	putMap(&w, "webhooks", d.Webhooks)
	putPtr(&w, "components", d.Components)
	putSecurity(&w, "security", d.Security)
	putList(&w, "tags", d.Tags)
	putPtr(&w, "externalDocs", d.ExternalDocs)
	w.extra(d.Extra)
	return w.done()
}

// AppendJSON appends the compact JSON of the document to dst (FastAPI:
// jsonable_encoder(OpenAPI(**output), by_alias=True, exclude_none=True) passed
// through json.dumps). On error dst is returned with unspecified contents.
func (d *Document) AppendJSON(dst []byte) ([]byte, error) { return d.appendJSON(dst, 0) }

// Security schemes.

func (k *APIKey) appendJSON(dst []byte, depth int) ([]byte, error) {
	if k == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("type", "apiKey")
	w.str("description", k.Description)
	w.reqStr("in", string(k.In))
	w.reqStr("name", k.Name)
	w.extra(k.Extra)
	return w.done()
}

func (h *HTTPBase) appendJSON(dst []byte, depth int) ([]byte, error) {
	if h == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("type", "http")
	w.str("description", h.Description)
	w.reqStr("scheme", h.Scheme)
	w.extra(h.Extra)
	return w.done()
}

func (h *HTTPBearer) appendJSON(dst []byte, depth int) ([]byte, error) {
	if h == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("type", "http")
	w.str("description", h.Description)
	w.reqStr("scheme", "bearer")
	w.str("bearerFormat", h.BearerFormat)
	w.extra(h.Extra)
	return w.done()
}

type flowKind uint8

const (
	flowImplicit flowKind = iota
	flowPassword
	flowClientCredentials
	flowAuthorizationCode
)

func (f *OAuthFlow) appendFlow(dst []byte, kind flowKind, depth int) ([]byte, error) {
	if f == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.str("refreshUrl", f.RefreshURL)
	putMapAlways(&w, "scopes", f.Scopes)
	if kind == flowImplicit || kind == flowAuthorizationCode {
		w.reqStr("authorizationUrl", f.AuthorizationURL)
	}
	if kind != flowImplicit {
		w.reqStr("tokenUrl", f.TokenURL)
	}
	w.extra(f.Extra)
	return w.done()
}

func (f *OAuthFlows) appendJSON(dst []byte, depth int) ([]byte, error) {
	if f == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	for _, e := range [...]struct {
		key  string
		flow *OAuthFlow
		kind flowKind
	}{
		{"implicit", f.Implicit, flowImplicit},
		{"password", f.Password, flowPassword},
		{"clientCredentials", f.ClientCredentials, flowClientCredentials},
		{"authorizationCode", f.AuthorizationCode, flowAuthorizationCode},
	} {
		if e.flow == nil {
			continue
		}
		w.begin(e.key)
		var err error
		if w.b, err = e.flow.appendFlow(w.b, e.kind, w.depth+1); err != nil {
			w.fail(err)
		}
		w.n++
	}
	w.extra(f.Extra)
	return w.done()
}

func (o *OAuth2) appendJSON(dst []byte, depth int) ([]byte, error) {
	if o == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("type", "oauth2")
	w.str("description", o.Description)
	w.begin("flows")
	var err error
	if o.Flows == nil {
		w.b = append(w.b, "{}"...)
	} else if w.b, err = o.Flows.appendJSON(w.b, w.depth+1); err != nil {
		w.fail(err)
	}
	w.n++
	w.extra(o.Extra)
	return w.done()
}

func (o *OpenIDConnect) appendJSON(dst []byte, depth int) ([]byte, error) {
	if o == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("type", "openIdConnect")
	w.str("description", o.Description)
	w.reqStr("openIdConnectUrl", o.OpenIDConnectURL)
	w.extra(o.Extra)
	return w.done()
}

func (r *Reference) appendJSON(dst []byte, depth int) ([]byte, error) {
	if r == nil {
		return append(dst, "null"...), nil
	}
	w := newObjW(dst, depth)
	w.reqStr("$ref", r.Ref)
	return w.done()
}

// MarshalJSON implements [encoding/json.Marshaler]: the Contact in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (c *Contact) MarshalJSON() ([]byte, error) { return c.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the License in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (l *License) MarshalJSON() ([]byte, error) { return l.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Info in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (i *Info) MarshalJSON() ([]byte, error) { return i.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the ServerVariable in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (v *ServerVariable) MarshalJSON() ([]byte, error) { return v.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Server in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (s *Server) MarshalJSON() ([]byte, error) { return s.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Discriminator in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (d *Discriminator) MarshalJSON() ([]byte, error) { return d.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the XML in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (x *XML) MarshalJSON() ([]byte, error) { return x.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the ExternalDocumentation in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (e *ExternalDocumentation) MarshalJSON() ([]byte, error) { return e.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Tag in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (t *Tag) MarshalJSON() ([]byte, error) { return t.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Schema in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (s *Schema) MarshalJSON() ([]byte, error) { return s.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Example in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (e *Example) MarshalJSON() ([]byte, error) { return e.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Encoding in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (e *Encoding) MarshalJSON() ([]byte, error) { return e.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the MediaType in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (m *MediaType) MarshalJSON() ([]byte, error) { return m.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Parameter in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (p *Parameter) MarshalJSON() ([]byte, error) { return p.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Header in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (h *Header) MarshalJSON() ([]byte, error) { return h.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the RequestBody in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (r *RequestBody) MarshalJSON() ([]byte, error) { return r.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Link in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (l *Link) MarshalJSON() ([]byte, error) { return l.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Response in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (r *Response) MarshalJSON() ([]byte, error) { return r.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Callback in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (c *Callback) MarshalJSON() ([]byte, error) { return c.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Operation in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (o *Operation) MarshalJSON() ([]byte, error) { return o.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the PathItem in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (p *PathItem) MarshalJSON() ([]byte, error) { return p.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Components in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (c *Components) MarshalJSON() ([]byte, error) { return c.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Document in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (d *Document) MarshalJSON() ([]byte, error) { return d.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the APIKey in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (k *APIKey) MarshalJSON() ([]byte, error) { return k.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the HTTPBase in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (h *HTTPBase) MarshalJSON() ([]byte, error) { return h.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the HTTPBearer in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (h *HTTPBearer) MarshalJSON() ([]byte, error) { return h.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the OAuthFlows in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (f *OAuthFlows) MarshalJSON() ([]byte, error) { return f.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the OAuth2 in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (o *OAuth2) MarshalJSON() ([]byte, error) { return o.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the OpenIDConnect in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (o *OpenIDConnect) MarshalJSON() ([]byte, error) { return o.appendJSON(nil, 0) }

// MarshalJSON implements [encoding/json.Marshaler]: the Reference in FastAPI's JSON form (members in model order, extras last, nulls removed;
// see the package documentation). A nil receiver gives null.
func (r *Reference) MarshalJSON() ([]byte, error) { return r.appendJSON(nil, 0) }
