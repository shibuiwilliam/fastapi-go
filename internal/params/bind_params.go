package params

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// mdKind says which multidict of the request a parameter is read from.
type mdKind uint8

const (
	mdPath   mdKind = iota // request.path_params
	mdQuery                // request.query_params (last value of a key)
	mdHeader               // request.headers (first value of a name)
	mdCookie               // request.cookies
	mdForm                 // the parsed form (last value; "" is absent)
)

// multiDict is the received_params of request_params_to_args: one of the
// request's key-value collections with Starlette's get and getlist.
type multiDict struct {
	kind mdKind
	req  Request
	// ci is the connection info of the request (the path parameters); nil for
	// a request that no router matched. Set for mdPath only.
	ci *conninfo.Info
	q  datastructures.QueryParams
	h  datastructures.Headers
	c  map[string]string
	f  *datastructures.FormData
}

func newMultiDict(req Request, kind mdKind) multiDict {
	md := multiDict{kind: kind, req: req}
	switch kind {
	case mdPath:
		md.ci = conninfo.Of(req.HTTPRequest())
	case mdQuery:
		md.q = req.QueryParams()
	case mdHeader:
		md.h = req.Headers()
	case mdCookie:
		md.c = req.CookieMap()
	}
	return md
}

// has reports whether the key is in the collection at all (`key in received_params`),
// whatever its value.
func (md *multiDict) has(name string) bool {
	switch md.kind {
	case mdPath:
		_, ok := md.path(name)
		return ok
	case mdQuery:
		return md.q.Has(name)
	case mdHeader:
		return md.h.Has(name)
	case mdCookie:
		_, ok := md.c[name]
		return ok
	}
	_, ok := md.f.Get(name)
	return ok
}

func (md *multiDict) path(name string) (string, bool) {
	if md.ci != nil {
		return md.ci.PathParam(name)
	}
	if v := md.req.HTTPRequest().PathValue(name); v != "" {
		return v, true
	}
	return "", false
}

// isEmptyFile is _is_empty_file_input: browsers send an empty filename and no
// content when no file was selected.
func isEmptyFile(f *datastructures.UploadFile) bool {
	return f != nil && f.Filename == "" && f.Size == 0
}

// fileAt is an uploaded file found among the values of a list parameter, at its
// position in the combined sequence of values.
type fileAt struct {
	idx  int
	file *datastructures.UploadFile
}

// lookup is _get_multidict_value for a text parameter: the value of p, or
// present=false for Undefined (not in the request, or, for a form, an empty string
// or no values). A list parameter gets every value, a scalar one (the last, or the
// first for a header). A file where a text value was expected is returned as
// file (scalar) or files (list, with the positions it had among the values; many
// holds the text values only); the caller reports it.
func (md *multiDict) lookup(p *Param) (one string, many []string, file *datastructures.UploadFile, files []fileAt, present bool) {
	name := p.Alias
	if p.multi {
		switch md.kind {
		case mdQuery:
			many = md.q.GetList(name)
		case mdHeader:
			many = md.h.GetList(name)
		case mdForm:
			n := 0
			for _, it := range md.f.GetList(name) {
				switch {
				case it.File == nil:
					many = append(many, it.Value)
					n++
				case isEmptyFile(it.File): // filtered out, as FastAPI does
				default:
					files = append(files, fileAt{idx: n, file: it.File})
					n++
				}
			}
		default:
			if v, ok := md.single(name); ok {
				many = []string{v}
			}
		}
		return "", many, nil, files, len(many)+len(files) > 0
	}
	switch md.kind {
	case mdQuery:
		one, present = md.q.Get(name)
	case mdHeader:
		one, present = md.h.Get(name)
	case mdForm:
		it, ok := md.f.Get(name)
		if !ok {
			return "", nil, nil, nil, false
		}
		if it.File != nil {
			if isEmptyFile(it.File) {
				return "", nil, nil, nil, false
			}
			return "", nil, it.File, nil, true
		}
		return it.Value, nil, nil, nil, it.Value != ""
	default:
		one, present = md.single(name)
	}
	return one, nil, nil, nil, present
}

// single is the lookup of a collection that has one value per key.
func (md *multiDict) single(name string) (string, bool) {
	switch md.kind {
	case mdPath:
		return md.path(name)
	case mdCookie:
		v, ok := md.c[name]
		return v, ok
	case mdQuery:
		return md.q.Get(name)
	case mdHeader:
		return md.h.Get(name)
	}
	it, ok := md.f.Get(name)
	return it.Value, ok && it.File == nil
}

// bindText binds the path, query, header or cookie parameters ps (FastAPI:
// request_params_to_args).
func (b *binder) bindText(ps []*Param, kind mdKind) {
	if len(ps) == 0 {
		return
	}
	md := newMultiDict(b.req, kind)
	b.bindFrom(ps, &md)
}

// bindFrom binds ps from md. Errors are appended and the loop goes on, so that
// every error of the request is reported.
func (b *binder) bindFrom(ps []*Param, md *multiDict) {
	for _, p := range ps {
		if p.Model != nil {
			if len(p.Model.branches) > 0 {
				b.bindModelUnion(p, md)
			} else {
				b.bindModel(p, md)
			}
			continue
		}
		dst := p.of(b.root)
		one, many, file, files, ok := md.lookup(p)
		switch {
		case !ok:
			b.absent(p, dst, p.bind.loc)
		case file != nil:
			b.errs = append(b.errs, fileForTextError(p, file, p.typ, nil))
		case len(files) > 0:
			b.setManyWithFiles(p, many, files)
		case p.multi:
			b.setMany(p, dst, many)
		default:
			b.setOne(p, dst, one)
		}
	}
}

// fileForTextError is the error of an uploaded file sent for a field that takes
// text: the file is not a str, int, float or bool for pydantic, and the error type
// is the one of the field's type (idx is the position in a list, nil for a scalar).
func fileForTextError(p *Param, f *datastructures.UploadFile, t *schema.Type, idx *int) schema.ErrorDetail {
	typ := "string_type"
	if t != nil {
		n := stripNullable(t)
		if n.Kind == schema.KindSlice || n.Kind == schema.KindArray || n.Kind == schema.KindSet {
			n = stripNullable(n.Elem)
		}
		switch n.Kind {
		case schema.KindInt, schema.KindUint:
			typ = "int_type"
		case schema.KindFloat:
			typ = "float_type"
		case schema.KindBool:
			typ = "bool_type"
		case schema.KindBytes:
			typ = "bytes_type"
		case schema.KindUUID:
			typ = "uuid_type"
		case schema.KindDuration:
			typ = "time_delta_type"
		case schema.KindTime:
			typ = "datetime_type"
		}
	}
	e := schema.NewErrorDetail(typ, f, nil)
	e.Loc = append(schema.Loc(nil), p.bind.loc...)
	if idx != nil {
		e.Loc = append(e.Loc, *idx)
	}
	return e
}

// setManyWithFiles validates a list parameter of a form that has uploaded files
// among its values: each file is a type error at its position, and the text
// values are converted as usual, their errors reported at their own positions
// (pydantic validates every element independently).
func (b *binder) setManyWithFiles(p *Param, many []string, files []fileAt) {
	tmp := reflect.New(p.goType).Elem()
	errs := p.typ.SetFromStrings(tmp, many)
	total := len(many) + len(files)
	// Map the position of a text value in many to its position among all values.
	pos := make([]int, 0, len(many))
	fi := 0
	for i := 0; i < total; i++ {
		if fi < len(files) && files[fi].idx == i {
			fi++
			continue
		}
		pos = append(pos, i)
	}
	out := make([]schema.ErrorDetail, 0, len(errs)+len(files))
	ei := 0
	for i := 0; i < total; i++ {
		if fi := slicesIndexFile(files, i); fi >= 0 {
			idx := i
			out = append(out, fileForTextError(p, files[fi].file, p.typ, &idx))
			continue
		}
		for ei < len(errs) && len(errs[ei].Loc) > 0 {
			ti, ok := errs[ei].Loc[0].(int)
			if !ok || ti >= len(pos) || pos[ti] != i {
				break
			}
			e := errs[ei]
			e.Loc = append(append(schema.Loc(nil), p.bind.loc...), append(schema.Loc{i}, e.Loc[1:]...)...)
			out = append(out, e)
			ei++
		}
	}
	// What is left (an error of the list itself) goes last.
	for ; ei < len(errs); ei++ {
		out = append(out, withLoc(p.bind.loc, errs[ei:ei+1])...)
	}
	b.errs = append(b.errs, out...)
}

func slicesIndexFile(files []fileAt, idx int) int {
	for i, f := range files {
		if f.idx == idx {
			return i
		}
	}
	return -1
}

// bindModel binds a param model (FastAPI: _request_param_model_to_args). The
// request's values for the model's members, then the request's other keys (the
// model's extras), are gathered into an ordered object that the struct decoder
// validates; the decoder applies the model's own rules (required members,
// defaults, extra="forbid", the Validate hook). Other parameters' names are
// extras of the model: FastAPI computes the extras of each model from everything
// the request has that the model does not name.
func (b *binder) bindModel(p *Param, md *multiDict) {
	m, mb := p.Model, p.bind
	obj := jsonx.NewObject()
	own := false
	for _, mp := range m.members {
		if md.has(mp.Alias) {
			own = true
		}
		one, many, _, _, ok := md.lookup(mp)
		if !ok {
			continue
		}
		if mp.multi {
			obj.Set(mp.Alias, anyStrings(many))
		} else {
			obj.Set(mp.Alias, one)
		}
	}
	needExtras := m.extra == reflectx.ExtraForbid || (m.ptr && m.extra == reflectx.ExtraAllow)
	if needExtras {
		md.addExtras(obj, mb.names)
	}
	dst := p.of(b.root)
	if m.ptr {
		// Optional[Model]: the model is built only if the request names one of its
		// members, or the model takes extras and the request has anything.
		supplied := own
		if !supplied && (m.extra == reflectx.ExtraAllow || m.extra == reflectx.ExtraForbid) {
			if md.kind == mdForm {
				supplied = md.f.Len() > 0
			} else {
				supplied = obj.Len() > 0
			}
		}
		if !supplied {
			if p.required {
				b.errs = append(b.errs, missingError(mb.loc))
			}
			return
		}
	}
	target := dst
	var tmp reflect.Value
	if m.ptr {
		tmp = reflect.New(m.goType)
		target = tmp.Elem()
	}
	errs := mb.dec.Decode(target, obj, mb.loc)
	if len(errs) > 0 {
		if !needExtras {
			// The errors show the model's input; FastAPI's has the extras in it.
			md.addExtras(obj, mb.names)
		}
		if mb.echo != nil {
			echoed := echoInput(obj, mb.echo)
			for i := range errs {
				if errs[i].Input == any(obj) {
					errs[i].Input = echoed
				}
			}
		}
		b.errs = append(b.errs, errs...)
		return
	}
	if m.ptr {
		dst.Set(tmp)
	}
}

// echoInput returns a copy of obj with the keys in rename renamed, in the same
// order: the input a header model's errors show names a member by the field name
// (x_client_name), not by the header (x-client-name).
func echoInput(obj *jsonx.Object, rename map[string]string) *jsonx.Object {
	out := jsonx.NewObject()
	for k, v := range obj.All() {
		if n, ok := rename[k]; ok {
			k = n
		}
		out.Set(k, v)
	}
	return out
}

// bindModelUnion binds a union of form models (FastAPI: _extract_form_model with
// several models, and _normalize_form_model, a BeforeValidator on each member). The
// union validates the object of every key of the form (a repeated key is a list), which
// is where a discriminator is read; the member that is tried or chosen validates its
// own object: the form fields that are its own, then the other keys of the form (the
// extras of that model), as bindModel makes it. An optional union (a pointer) is nil
// when none of the models is supplied: one of the names of its members is in the form,
// or the model takes extras and the form has anything.
func (b *binder) bindModelUnion(p *Param, md *multiDict) {
	m, mb := p.Model, p.bind
	if m.ptr {
		supplied := false
		for _, br := range m.branches {
			if br.supplied(md) {
				supplied = true
				break
			}
		}
		if !supplied {
			if p.required {
				b.errs = append(b.errs, missingError(mb.loc))
			}
			return
		}
	}
	raw := jsonx.NewObject()
	md.addExtras(raw, nil)
	tmp := reflect.New(p.typ.GoType).Elem()
	errs := mb.dec.DecodeUnionMembers(tmp, raw, mb.loc, func(i int, _ any) any {
		br := m.branches[i]
		return md.modelInput(br)
	})
	if len(errs) > 0 {
		b.errs = append(b.errs, errs...)
		return
	}
	p.of(b.root).Set(tmp)
}

// supplied is _is_form_model_supplied: the form has a key that is a name of a member of
// the model, or the model takes extras and the form is not empty.
func (m *paramModel) supplied(md *multiDict) bool {
	for _, mp := range m.members {
		if md.has(mp.Alias) {
			return true
		}
	}
	return (m.extra == reflectx.ExtraAllow || m.extra == reflectx.ExtraForbid) && md.f.Len() > 0
}

// modelInput is the object that the model m validates: the values of its members found
// in the request, in the order of the members, then every other key (see bindModel).
func (md *multiDict) modelInput(m *paramModel) *jsonx.Object {
	obj := jsonx.NewObject()
	for _, mp := range m.members {
		one, many, _, _, ok := md.lookup(mp)
		if !ok {
			continue
		}
		if mp.multi {
			obj.Set(mp.Alias, anyStrings(many))
		} else {
			obj.Set(mp.Alias, one)
		}
	}
	md.addExtras(obj, m.names)
	return obj
}

func anyStrings(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = s
	}
	return out
}

// addExtras appends to obj every key of the collection that is not one of names,
// in order of first appearance (FastAPI: _get_multidict_extras): a key that
// occurs once has its value, a repeated one the list of its values. Header names
// are lower case and compared as such.
func (md *multiDict) addExtras(obj *jsonx.Object, names []string) {
	own := func(k string) bool {
		for _, n := range names {
			if n == k {
				return true
			}
		}
		return false
	}
	switch md.kind {
	case mdQuery:
		groupKV(obj, len(datastructures.QueryItems(md.q)), func(i int) (string, any) {
			return datastructures.QueryItems(md.q)[i].Key, datastructures.QueryItems(md.q)[i].Value
		}, own)
	case mdHeader:
		groupKV(obj, len(datastructures.HeaderItems(md.h)), func(i int) (string, any) {
			return datastructures.HeaderItems(md.h)[i].Key, datastructures.HeaderItems(md.h)[i].Value
		}, own)
	case mdForm:
		items := datastructures.FormItems(md.f)
		groupKV(obj, len(items), func(i int) (string, any) {
			if items[i].File != nil {
				return items[i].Key, items[i].File
			}
			return items[i].Key, items[i].Value
		}, own)
	case mdCookie:
		for _, kv := range orderedCookies(md.req.Headers()) {
			if !own(kv.Key) {
				obj.Set(kv.Key, kv.Value)
			}
		}
	}
}

// groupKV adds the pairs n items yield to obj, grouping repeated keys into lists,
// skipping the keys own reports.
func groupKV(obj *jsonx.Object, n int, item func(i int) (string, any), own func(string) bool) {
	type group struct {
		key  string
		vals []any
	}
	var groups []group
	index := map[string]int{}
	for i := range n {
		k, v := item(i)
		if own(k) {
			continue
		}
		g, ok := index[k]
		if !ok {
			g = len(groups)
			index[k] = g
			groups = append(groups, group{key: k})
		}
		groups[g].vals = append(groups[g].vals, v)
	}
	for _, g := range groups {
		if len(g.vals) == 1 {
			obj.Set(g.key, g.vals[0])
		} else {
			obj.Set(g.key, g.vals)
		}
	}
}

// orderedCookies lists the request's cookies in the order Python's dict has them:
// a name keeps the place of its first appearance and the value of its last.
func orderedCookies(h datastructures.Headers) []datastructures.KeyValue {
	var out []datastructures.KeyValue
	pos := map[string]int{}
	items := datastructures.HeaderItems(h)
	for i := range items {
		if items[i].Key != "cookie" {
			continue
		}
		urlx.CookieParse(items[i].Value, func(name, value string) {
			if j, ok := pos[name]; ok {
				out[j].Value = value
				return
			}
			pos[name] = len(out)
			out = append(out, datastructures.KeyValue{Key: name, Value: value})
		})
	}
	return out
}
