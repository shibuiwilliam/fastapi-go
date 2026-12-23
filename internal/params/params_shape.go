package params

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// shape classifies a compiled type for the parameter rules (FastAPI:
// field_annotation_is_scalar, field_annotation_is_scalar_sequence).
type shape uint8

const (
	// shapeScalar: a value that one string converts to (a number, a string,
	// bytes, a time, an enum, a custom text type, any), possibly behind a
	// pointer or Opt.
	shapeScalar shape = iota
	// shapeSeq: a slice or array of scalars (FastAPI: a scalar sequence).
	shapeSeq
	// shapeComplex: a struct, a map, or a list of anything that is not a scalar.
	shapeComplex
)

func (s shape) String() string {
	switch s {
	case shapeScalar:
		return "scalar"
	case shapeSeq:
		return "sequence"
	case shapeComplex:
		return "complex"
	}
	return fmt.Sprintf("shape(%d)", s)
}

func stripNullable(t *schema.Type) *schema.Type {
	for t.Kind == schema.KindPtr || t.Kind == schema.KindOpt {
		t = t.Elem
	}
	return t
}

// shapeOf classifies t. Pointers and Opt are looked through: nullability is not
// part of the shape.
func shapeOf(t *schema.Type) shape {
	t = stripNullable(t)
	switch t.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindSet:
		if shapeOfElem(t.Elem) {
			return shapeSeq
		}
		return shapeComplex
	case schema.KindMap, schema.KindStruct:
		return shapeComplex
	case schema.KindUnion:
		// FastAPI's field_annotation_is_scalar / _is_scalar_sequence over the members
		// (docs/design/union.md §8.1): all scalars is a scalar; a sequence of scalars
		// among scalars is a sequence; any member that is complex makes it complex.
		seq := false
		for _, m := range t.Members {
			switch shapeOf(m) {
			case shapeComplex:
				return shapeComplex
			case shapeSeq:
				seq = true
			}
		}
		if seq {
			return shapeSeq
		}
		return shapeScalar
	}
	return shapeScalar
}

func shapeOfElem(e *schema.Type) bool {
	e = stripNullable(e)
	switch e.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindMap, schema.KindStruct:
		return false
	case schema.KindUnion:
		return shapeOf(e) == shapeScalar
	}
	return true
}

// validJSONArray reports whether s is a JSON array, the form of the default tag
// of a list parameter.
func validJSONArray(s string) bool {
	b := bytes.TrimSpace([]byte(s))
	return len(b) > 0 && b[0] == '[' && json.Valid(b)
}

// BodyMedia is the kind of request body a set of body parameters asks for
// (FastAPI: the media type of the synthesised body field).
type BodyMedia uint8

const (
	// BodyNone: no body parameter.
	BodyNone BodyMedia = iota
	// BodyJSON: application/json.
	BodyJSON
	// BodyForm: application/x-www-form-urlencoded (or multipart without files).
	BodyForm
	// BodyMultipart: multipart/form-data, because there is a file parameter.
	BodyMultipart
)

func (m BodyMedia) String() string {
	switch m {
	case BodyNone:
		return "none"
	case BodyJSON:
		return "json"
	case BodyForm:
		return "form"
	case BodyMultipart:
		return "multipart"
	}
	return fmt.Sprintf("bodyMedia(%d)", m)
}

// BodyMediaOf returns the media of the body that the parameters ps read (the
// flat body list of a route; FastAPI: _get_body_field): multipart if any is a
// file, a form if any is a form field, JSON otherwise.
func BodyMediaOf(ps []*Param) BodyMedia {
	m := BodyNone
	for _, p := range ps {
		switch p.Source {
		case schema.SourceFile:
			return BodyMultipart
		case schema.SourceForm:
			m = BodyForm
		default:
			if m == BodyNone {
				m = BodyJSON
			}
		}
	}
	return m
}

// ShouldEmbedBody reports whether the body parameters ps (the route's flat list,
// in order) share one JSON object keyed by their names instead of the body being
// one value (FastAPI: _should_embed_body_fields).
//
// A body is embedded when there is more than one distinct parameter name, when
// the first one has the embed option, or when it is a form or file field that is
// not a form model (a form is a set of key-value pairs, so a lone scalar still
// needs its key). Two dependencies may declare the same name; that counts once.
func ShouldEmbedBody(ps []*Param) bool {
	if len(ps) == 0 {
		return false
	}
	names := make(map[string]struct{}, len(ps))
	for _, p := range ps {
		names[p.Alias] = struct{}{}
	}
	if len(names) > 1 {
		return true
	}
	first := ps[0]
	if first.Source == schema.SourceForm && first.Model != nil {
		// Dependencies can use the same name for different form models.
		for _, p := range ps[1:] {
			if p.Model == nil || p.Model.typ != first.Model.typ {
				return true
			}
		}
	}
	if first.embed {
		return true
	}
	return (first.Source == schema.SourceForm || first.Source == schema.SourceFile) && first.Model == nil
}

var (
	uploadFileType = reflect.TypeFor[*datastructures.UploadFile]()
	uploadsType    = reflect.TypeFor[[]*datastructures.UploadFile]()
	bytesType      = reflect.TypeFor[[]byte]()
	bytesListType  = reflect.TypeFor[[][]byte]()
)

// classifyFile returns the kind of a file parameter of type t, or fileNone. A
// pointer to a slice makes the parameter optional (api.md §4.2).
func classifyFile(t reflect.Type) fileKind {
	if t == uploadFileType {
		return fileUpload
	}
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t {
	case uploadsType:
		return fileUploads
	case bytesType:
		return fileBytes
	case bytesListType:
		return fileBytesList
	}
	return fileNone
}

// constraintNames lists the validation tags set in c, in the order of
// docs/design/api.md §4.2.
func constraintNames(c reflectx.Constraints) (names []string) {
	for _, n := range []struct {
		name string
		set  bool
	}{
		{"gt", c.Gt != nil}, {"ge", c.Ge != nil}, {"lt", c.Lt != nil}, {"le", c.Le != nil},
		{"multiple_of", c.MultipleOf != nil}, {"min_length", c.MinLength != nil},
		{"max_length", c.MaxLength != nil}, {"pattern", c.Pattern != nil}, {"enum", c.Enum != nil},
		{"items_*", c.Items != nil},
	} {
		if n.set {
			names = append(names, n.name)
		}
	}
	return names
}

// fileParam analyses a file field. It reports false after recording an error.
func (a *analyzer) fileParam(p *Param, f *reflectx.Field, sf reflect.StructField) bool {
	kind := classifyFile(f.Type)
	if kind == fileNone {
		a.failf(p.Desc, "file parameter must be *fastapi.UploadFile, []*fastapi.UploadFile, []byte or [][]byte (a pointer to a slice makes it optional), not %s", reflectx.TypeString(f.Type))
		return false
	}
	p.file = kind
	p.multi = kind == fileUploads || kind == fileBytesList
	// A file is required unless the tag says `optional` (decision D-049; FastAPI:
	// `file: UploadFile` is required, `UploadFile | None = None` is not). A
	// pointer to a slice stays optional, as for any pointer (api.md 4.2).
	switch {
	case f.Tags.Source.Optional:
		if f.Tags.Meta.Required {
			a.failf(p.Desc, "the optional option of the file tag and the required tag contradict each other")
			return false
		}
		p.required = false
	case kind == fileUpload:
		p.required = true
	default:
		p.required = f.Required
	}
	if p.hasDefault() {
		a.failf(p.Desc, "a file parameter cannot have a default (use a pointer to make it optional)")
		return false
	}
	if kind == fileUpload || kind == fileUploads {
		if cs := constraintNames(f.Tags.Constraints); len(cs) > 0 {
			a.failf(p.Desc, "file parameter of type %s cannot have the constraint tag %q", reflectx.TypeString(f.Type), strings.Join(cs, ", "))
			return false
		}
		return true
	}
	fld, err := schema.CompileField(sf)
	if err != nil {
		a.failf(p.Desc, "%v", err)
		return false
	}
	p.typ = fld.Type
	return true
}

// paramModel analyses the members of a param model (FastAPI: the fields of the
// BaseModel in _get_flat_fields_from_params). p.typ is the struct node. It
// reports false after recording an error.
func (a *analyzer) paramModel(p *Param, f *reflectx.Field, fld *schema.Field) bool {
	st := fld.Type
	if st.Kind != schema.KindStruct {
		a.failf(p.Desc, "a param model must be a struct, not %s", reflectx.TypeString(f.Type))
		return false
	}
	m, ok := a.modelOf(p, st, f.Ptr)
	p.Model = m
	return ok
}

// formUnionModels returns the struct nodes of the members of t when t (behind a
// pointer) is a union of at least two models, which a form field with an empty name
// reads as FastAPI reads `Annotated[A | B | None, Form()]` (_get_form_union_models);
// nil otherwise.
func formUnionModels(t *schema.Type) []*schema.Type {
	u := stripNullable(t)
	if u.Kind != schema.KindUnion || len(u.Members) < 2 {
		return nil
	}
	out := make([]*schema.Type, len(u.Members))
	for i, m := range u.Members {
		if m.Kind != schema.KindStruct {
			return nil
		}
		out[i] = m
	}
	return out
}

// formUnion analyses a form field whose type is a union of models (FastAPI 0.168:
// Form(discriminator=...) on A | B). Each member is a model whose fields are read from
// the form; the union decoder picks the member, by the tag or by trying them. It
// reports false after recording an error.
func (a *analyzer) formUnion(p *Param, f *reflectx.Field, models []*schema.Type) bool {
	if f.IsOpt {
		a.failf(p.Desc, "a union of form models cannot be an Opt: use a pointer to make it optional")
		return false
	}
	p.Alias = ""
	p.multi, p.pick = false, pickSingle
	m := &paramModel{typ: p.typ, goType: stripNullable(p.typ).GoType, ptr: f.Ptr}
	ok := true
	for _, st := range models {
		b, bok := a.modelOf(p, st, false)
		ok = ok && bok
		m.branches = append(m.branches, b)
	}
	p.Model = m
	return ok
}

// modelOf analyses the struct node st as a param model of p.
func (a *analyzer) modelOf(p *Param, st *schema.Type, ptr bool) (*paramModel, bool) {
	m := &paramModel{typ: st, goType: st.GoType, ptr: ptr, extra: st.Config.Extra}
	label := TypeLabel(st.GoType)
	ok := true
	for _, mf := range st.Fields {
		mp := &Param{
			goName: mf.GoName, slot: slot{mf.Index}, Source: p.Source, Alias: mf.Name,
			typ: mf.Type, goType: mf.Type.GoType, required: mf.Required, meta: mf.Meta,
			Desc:   fmt.Sprintf("%s: member %s.%s", p.Desc, label, mf.GoName),
			parent: p,
		}
		mp.multi, mp.pick = valueRule(p.Source, mp.typ)
		switch shapeOf(mp.typ) {
		case shapeComplex:
			a.failf(mp.Desc, "a member of a %s param model must be a scalar or a list of scalars, not %s", p.Source, reflectx.TypeString(mf.Type.GoType))
			ok = false
			continue
		case shapeSeq:
			if p.Source == schema.SourceCookie {
				a.failf(mp.Desc, "a member of a cookie param model must be a scalar: a cookie has one value, not %s", reflectx.TypeString(mf.Type.GoType))
				ok = false
				continue
			}
		}
		a.checkStringSource(mp.Desc, mp)
		m.members = append(m.members, mp)
	}
	return m, ok
}

// checkNames reports external names that two parameters of one source claim
// (FastAPI does not check; the second one would silently win). Header names are
// compared without case. Members of param models take part. reflectx has already
// reported duplicates between plain fields, so what is left are the ones that
// involve a model member.
func (a *analyzer) checkNames() {
	type claim struct {
		desc string
	}
	seen := map[string]claim{}
	reported := map[string]bool{}
	add := func(class, alias, desc string) {
		key := alias
		if class == "header" {
			key = strings.ToLower(alias)
		}
		k := class + "\x00" + key
		prev, dup := seen[k]
		if !dup {
			seen[k] = claim{desc}
			return
		}
		if reported[k] {
			return
		}
		reported[k] = true
		a.errs = append(a.errs, fmt.Errorf("%s: duplicate %s parameter name %q: also claimed by %s", desc, class, key, prev.desc))
	}
	each := func(class string, ps []*Param) {
		for _, p := range ps {
			if p.Model != nil {
				for _, mp := range p.Model.members {
					add(class, mp.Alias, mp.Desc)
				}
				continue
			}
			add(class, p.Alias, p.Desc)
		}
	}
	each("path", a.d.Path)
	each("query", a.d.Query)
	each("header", a.d.Header)
	each("cookie", a.d.Cookie)
	// Form fields and files share the form data; JSON body fields are a separate
	// namespace.
	var forms, bodies []*Param
	for _, p := range a.d.Body {
		if p.Source == schema.SourceBody {
			bodies = append(bodies, p)
		} else {
			forms = append(forms, p)
		}
	}
	each("form", forms)
	each("body", bodies)
}

// checkBodyKinds reports a JSON body mixed with form fields: a request has one
// body, JSON or form (the Body / Form combination FastAPI's documentation
// forbids).
func (a *analyzer) checkBodyKinds() {
	var body, form *Param
	for _, p := range a.d.Body {
		if p.Source == schema.SourceBody {
			if body == nil {
				body = p
			}
		} else if form == nil {
			form = p
		}
	}
	if body != nil && form != nil {
		a.errs = append(a.errs, fmt.Errorf("%s: a body parameter %s cannot be combined with a form or file parameter %s: a request body is either JSON or a form",
			a.label, body.Desc, form.Desc))
	}
}
