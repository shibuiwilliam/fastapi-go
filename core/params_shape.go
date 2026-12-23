package core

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
	case schema.KindSlice, schema.KindArray:
		if shapeOfElem(t.Elem) {
			return shapeSeq
		}
		return shapeComplex
	case schema.KindMap, schema.KindStruct:
		return shapeComplex
	}
	return shapeScalar
}

func shapeOfElem(e *schema.Type) bool {
	e = stripNullable(e)
	switch e.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindMap, schema.KindStruct:
		return false
	}
	return true
}

// validJSONArray reports whether s is a JSON array, the form of the default tag
// of a list parameter.
func validJSONArray(s string) bool {
	b := bytes.TrimSpace([]byte(s))
	return len(b) > 0 && b[0] == '[' && json.Valid(b)
}

// bodyMedia is the kind of request body a set of body parameters asks for
// (FastAPI: the media type of the synthesised body field).
type bodyMedia uint8

const (
	// bodyNone: no body parameter.
	bodyNone bodyMedia = iota
	// bodyJSON: application/json.
	bodyJSON
	// bodyForm: application/x-www-form-urlencoded (or multipart without files).
	bodyForm
	// bodyMultipart: multipart/form-data, because there is a file parameter.
	bodyMultipart
)

func (m bodyMedia) String() string {
	switch m {
	case bodyNone:
		return "none"
	case bodyJSON:
		return "json"
	case bodyForm:
		return "form"
	case bodyMultipart:
		return "multipart"
	}
	return fmt.Sprintf("bodyMedia(%d)", m)
}

// bodyMediaOf returns the media of the body that the parameters ps read (the
// flat body list of a route; FastAPI: _get_body_field): multipart if any is a
// file, a form if any is a form field, JSON otherwise.
func bodyMediaOf(ps []*param) bodyMedia {
	m := bodyNone
	for _, p := range ps {
		switch p.source {
		case schema.SourceFile:
			return bodyMultipart
		case schema.SourceForm:
			m = bodyForm
		default:
			if m == bodyNone {
				m = bodyJSON
			}
		}
	}
	return m
}

// shouldEmbedBody reports whether the body parameters ps (the route's flat list,
// in order) share one JSON object keyed by their names instead of the body being
// one value (FastAPI: _should_embed_body_fields).
//
// A body is embedded when there is more than one distinct parameter name, when
// the first one has the embed option, or when it is a form or file field that is
// not a form model (a form is a set of key-value pairs, so a lone scalar still
// needs its key). Two dependencies may declare the same name; that counts once.
func shouldEmbedBody(ps []*param) bool {
	if len(ps) == 0 {
		return false
	}
	names := make(map[string]struct{}, len(ps))
	for _, p := range ps {
		names[p.alias] = struct{}{}
	}
	if len(names) > 1 {
		return true
	}
	first := ps[0]
	if first.source == schema.SourceForm && first.model != nil {
		// Dependencies can use the same name for different form models.
		for _, p := range ps[1:] {
			if p.model == nil || p.model.typ != first.model.typ {
				return true
			}
		}
	}
	if first.embed {
		return true
	}
	return (first.source == schema.SourceForm || first.source == schema.SourceFile) && first.model == nil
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
	} {
		if n.set {
			names = append(names, n.name)
		}
	}
	return names
}

// fileParam analyses a file field. It reports false after recording an error.
func (a *analyzer) fileParam(p *param, f *reflectx.Field, sf reflect.StructField) bool {
	kind := classifyFile(f.Type)
	if kind == fileNone {
		a.failf(p.desc, "file parameter must be *fastapi.UploadFile, []*fastapi.UploadFile, []byte or [][]byte (a pointer to a slice makes it optional), not %s", reflectx.TypeString(f.Type))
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
			a.failf(p.desc, "the optional option of the file tag and the required tag contradict each other")
			return false
		}
		p.required = false
	case kind == fileUpload:
		p.required = true
	default:
		p.required = f.Required
	}
	if p.hasDefault() {
		a.failf(p.desc, "a file parameter cannot have a default (use a pointer to make it optional)")
		return false
	}
	if kind == fileUpload || kind == fileUploads {
		if cs := constraintNames(f.Tags.Constraints); len(cs) > 0 {
			a.failf(p.desc, "file parameter of type %s cannot have the constraint tag %q", reflectx.TypeString(f.Type), strings.Join(cs, ", "))
			return false
		}
		return true
	}
	fld, err := schema.CompileField(sf)
	if err != nil {
		a.failf(p.desc, "%v", err)
		return false
	}
	p.typ = fld.Type
	return true
}

// paramModel analyses the members of a param model (FastAPI: the fields of the
// BaseModel in _get_flat_fields_from_params). p.typ is the struct node. It
// reports false after recording an error.
func (a *analyzer) paramModel(p *param, f *reflectx.Field, fld *schema.Field) bool {
	st := fld.Type
	if st.Kind != schema.KindStruct {
		a.failf(p.desc, "a param model must be a struct, not %s", reflectx.TypeString(f.Type))
		return false
	}
	m := &paramModel{typ: st, goType: st.GoType, ptr: f.Ptr, extra: st.Config.Extra}
	label := typeLabel(st.GoType)
	ok := true
	for _, mf := range st.Fields {
		mp := &param{
			goName: mf.GoName, slot: slot{mf.Index}, source: p.source, alias: mf.Name,
			typ: mf.Type, goType: mf.Type.GoType, required: mf.Required, meta: mf.Meta,
			desc: fmt.Sprintf("%s: member %s.%s", p.desc, label, mf.GoName),
		}
		mp.multi, mp.pick = valueRule(p.source, mp.typ)
		switch shapeOf(mp.typ) {
		case shapeComplex:
			a.failf(mp.desc, "a member of a %s param model must be a scalar or a list of scalars, not %s", p.source, reflectx.TypeString(mf.Type.GoType))
			ok = false
			continue
		case shapeSeq:
			if p.source == schema.SourceCookie {
				a.failf(mp.desc, "a member of a cookie param model must be a scalar: a cookie has one value, not %s", reflectx.TypeString(mf.Type.GoType))
				ok = false
				continue
			}
		}
		a.checkStringSource(mp.desc, mp)
		m.members = append(m.members, mp)
	}
	p.model = m
	return ok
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
	each := func(class string, ps []*param) {
		for _, p := range ps {
			if p.model != nil {
				for _, mp := range p.model.members {
					add(class, mp.alias, mp.desc)
				}
				continue
			}
			add(class, p.alias, p.desc)
		}
	}
	each("path", a.d.path)
	each("query", a.d.query)
	each("header", a.d.header)
	each("cookie", a.d.cookie)
	// Form fields and files share the form data; JSON body fields are a separate
	// namespace.
	var forms, bodies []*param
	for _, p := range a.d.body {
		if p.source == schema.SourceBody {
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
	var body, form *param
	for _, p := range a.d.body {
		if p.source == schema.SourceBody {
			if body == nil {
				body = p
			}
		} else if form == nil {
			form = p
		}
	}
	if body != nil && form != nil {
		a.errs = append(a.errs, fmt.Errorf("%s: a body parameter %s cannot be combined with a form or file parameter %s: a request body is either JSON or a form",
			a.label, body.desc, form.desc))
	}
}
