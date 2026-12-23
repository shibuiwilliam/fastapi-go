package fastapi

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The request binder (P2-06, P2-07): it builds the input struct of a route from
// the request. It is FastAPI's request_params_to_args and request_body_to_args
// (fastapi/dependencies/utils.py) driven by the dependant that P2-05 compiled:
//
//   - path, query, header and cookie parameters are read from the request and
//     converted with schema's string converters (SetFromString/SetFromStrings),
//     which also check the constraint tags;
//   - param models (a struct under query:"", header:"", cookie:"" or form:"") are
//     gathered into one ordered object and validated by the struct's decoder, as
//     FastAPI validates the model with its extra policy;
//   - the body is read once by readBody (Content-Type, JSON parsing, form) and each
//     body, form and file parameter takes its part (bind_body.go).
//
// Errors are collected, never fail-fast: path, query, header, cookie and then body
// errors, in declaration order, exactly the order of FastAPI's 422 detail.
//
// Nothing here is exported. The route's request handler (P2-08) calls bindInput;
// the type of the 422 error (RequestValidationError, P2-09) wraps bindResult.Errs.

// bindOptions are the route-level inputs of the binder.
type bindOptions struct {
	// lenientContentType is strict_content_type=False: a body without a
	// Content-Type header is parsed as JSON. The zero value is FastAPI's default,
	// strict.
	lenientContentType bool
	// embedBody is the route's embed_body_fields (FastAPI: computed over the body
	// parameters of the whole dependency tree). The dependant's own
	// shouldEmbedBody is applied as well, as in request_body_to_args.
	embedBody bool
	// inject supplies the values of injected fields; nil leaves them zero.
	inject *injectValues
}

// bindResult is what the binder produced.
type bindResult struct {
	// In is the input struct (addressable). When Errs is not empty it holds the
	// values that were valid and is not to be used.
	In reflect.Value
	// Errs are the validation errors, in FastAPI's order; the request is a 422.
	Errs []schema.ErrorDetail
	// Body is the parsed request body, for RequestValidationError.Body (FastAPI:
	// body=None if body is Undefined else body); nil when there is none.
	Body *requestBody
}

// bindInput reads the body the route needs and binds the input struct dep from
// the request (FastAPI: get_request_handler's body read followed by
// solve_dependencies for the endpoint's own parameters).
//
// Contract. bindInput works on ONE dependant: the media of the body it reads and
// the embedding it applies come from dep alone (plus o.embedBody). A route whose
// dependency tree has body parameters in several dependants must read the body
// once with readBody, using the media and the embed decision computed over the
// body parameters of the whole tree (P3), and then call bindInputWith for every
// dependant. FastAPI reads the body before it solves any dependency, so a body
// that fails to parse (400, or the json_invalid 422) is answered before an
// error of a dependency (a 401 from a security scheme, say): P2-08 and P3-03 must
// keep that order and call readBody first.
//
// The body is read in full (BodyBytes), whatever its size: nothing here limits
// it. The server (uvicorn.Config) and the route must put a limit on the body
// reader first (http.MaxBytesReader, P5-02's max_body_size); without one a client
// can make the process buffer an arbitrarily large body.
//
// The number of validation errors is not limited (FastAPI has no limit either):
// a huge list whose elements all fail yields one error per element.
//
// The error is not a list of 422 details; it is one of
//
//   - *bodyJSONError: the body is not JSON (loc ["body", pos]); a 422 with one
//     error, raised before any parameter is looked at;
//   - *HTTPException with status 400 ("There was an error parsing the body", or a
//     form limit violation as Starlette words it);
//   - *http.MaxBytesError: the body limit was exceeded (P5-02 makes it a 413);
//   - an error wrapping ErrClientDisconnect: the client went away.
func bindInput(req *Request, dep *dependant, o bindOptions) (bindResult, error) {
	if err := dep.prepare(); err != nil {
		return bindResult{}, err
	}
	body, err := readBody(req, dep.media, o.lenientContentType)
	if err != nil {
		return bindResult{}, err
	}
	return bindInputWith(req, dep, body, o), nil
}

// bindInputWith binds dep from the request and an already read body. A route whose
// dependencies each bind their own parameters reads the body once and calls it for
// every dependant (FastAPI passes the same body to every solve_dependencies). The
// dependant must have been prepared.
func bindInputWith(req *Request, dep *dependant, body *requestBody, o bindOptions) bindResult {
	in := reflect.New(dep.typ).Elem()
	b := binder{req: req, root: in}
	b.bindText(dep.path, mdPath)
	b.bindText(dep.query, mdQuery)
	b.bindText(dep.header, mdHeader)
	b.bindText(dep.cookie, mdCookie)
	b.bindBody(dep, body, o)
	if o.inject != nil {
		dep.inject(in, o.inject)
	}
	return bindResult{In: in, Errs: b.errs, Body: body}
}

// binder is the state of one bindInputWith call.
type binder struct {
	req  *Request
	root reflect.Value
	errs []schema.ErrorDetail
}

// missingError is get_missing_field_error: a "missing" at loc whose input is null
// (not the container, whatever the container is).
func missingError(loc schema.Loc) schema.ErrorDetail {
	e := schema.NewErrorDetail("missing", nil, nil)
	e.Loc = slices.Clone(loc)
	return e
}

// locSource is the first item of an error location: the parameter's source, with
// the body, form and file parameters all under "body".
func locSource(src schema.Source) string {
	switch src {
	case schema.SourceForm, schema.SourceFile, schema.SourceBody:
		return "body"
	}
	return src.String()
}

// paramBind is what prepare compiles for one parameter.
type paramBind struct {
	// loc is the location of the parameter's errors: [source, alias], or [source]
	// for a param model and a single body parameter.
	loc schema.Loc
	// hook: the type implements schema.Validator (after the conversion);
	// elemHook: so do the elements of a list.
	hook, elemHook bool
	// dec is the decoder of the type: a body parameter, a param model and the
	// bytes of a file are validated by it.
	dec *schema.Decoder
	// setDefault stores the default of an absent parameter; nil when there is
	// none.
	setDefault func(dst reflect.Value)
	// names are, for a param model, the request names of its members (lower case
	// for a header model), the keys that are not extras.
	names []string
}

// prepare compiles the binder's plan of the dependant once: locations, decoders,
// defaults, hooks, the embed decision and the body media. The error is the list
// of definition mistakes found (a pattern that does not compile, a default that
// does not validate); checkParams reports it at Build.
func (d *dependant) prepare() error {
	d.prep.Do(func() { d.prepErr = d.doPrepare() })
	return d.prepErr
}

func (d *dependant) doPrepare() error {
	var errs []error
	for _, list := range [][]*param{d.path, d.query, d.header, d.cookie, d.body} {
		for _, p := range list {
			if err := prepareParam(p); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", p.desc, err))
			}
		}
	}
	d.media = bodyMediaOf(d.body)
	d.embed = shouldEmbedBody(d.body)
	return errors.Join(errs...)
}

func prepareParam(p *param) error {
	b := &paramBind{loc: schema.Loc{locSource(p.source), p.alias}}
	p.bind = b
	if p.model != nil {
		return prepareModel(p, b)
	}
	if p.typ == nil { // *UploadFile
		return nil
	}
	dec, err := p.typ.Decoder()
	if err != nil {
		return err
	}
	b.dec = dec
	node := stripNullable(p.typ)
	b.hook = node.Hooks.Validate
	if node.Kind == schema.KindSlice || node.Kind == schema.KindArray {
		b.elemHook = stripNullable(node.Elem).Hooks.Validate
	}
	if p.hasDefault() {
		set, err := defaultSetter(p.typ, dec, *p.meta.Default)
		if err != nil {
			return err
		}
		b.setDefault = set
	}
	return nil
}

func prepareModel(p *param, b *paramBind) error {
	b.loc = schema.Loc{locSource(p.source)}
	dec, err := p.typ.Decoder()
	if err != nil {
		return err
	}
	b.dec = dec
	var errs []error
	for _, mp := range p.model.members {
		if err := prepareParam(mp); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", mp.desc, err))
		}
		name := mp.alias
		if p.source == schema.SourceHeader {
			name = strings.ToLower(name)
		}
		b.names = append(b.names, name)
		if p.source == schema.SourceHeader {
			// FastAPI also treats the field's own (underscore) name as taken when
			// the header name was derived from it (convert_underscores), so that
			// `save_data` is not an extra header of a model that has `save-data`.
			if under := strings.ReplaceAll(name, "-", "_"); under != name && mp.alias == reflectx.KebabCase(reflectx.SnakeCase(mp.goName)) {
				b.names = append(b.names, under)
			}
		}
	}
	return errors.Join(errs...)
}

// compositeDefault reports whether the default tag of t is JSON (schema's rule for
// the default of a struct member: slices, arrays, maps, structs and any, and a
// numeric or boolean Literal).
func compositeDefault(t *schema.Type) bool {
	t = stripNullable(t)
	if t.Literal != nil {
		return t.Kind != schema.KindString
	}
	switch t.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindMap, schema.KindStruct, schema.KindAny:
		return true
	}
	return false
}

// defaultSetter returns the function that stores the default tag text in a
// destination of type t. A default is not validated, as in pydantic
// (validate_default=False): a scalar is only converted; a composite default is
// decoded from its JSON, afresh for each use so that no two requests share a
// slice. The default is tried once here so that a definition mistake is a Build
// error, not a request-time surprise.
func defaultSetter(t *schema.Type, dec *schema.Decoder, text string) (func(reflect.Value), error) {
	if compositeDefault(t) {
		tree, err := schema.ParseJSON([]byte(text))
		if err != nil {
			return nil, fmt.Errorf("default %q is not valid JSON: %v", text, err)
		}
		if errs := dec.Decode(reflect.New(t.GoType).Elem(), tree, nil); len(errs) > 0 {
			return nil, fmt.Errorf("default %q is not a valid value: %s", text, schema.NewValidationError(errs...))
		}
		return func(dst reflect.Value) { dec.Decode(dst, tree, nil) }, nil
	}
	if e := t.SetFromStringUnchecked(reflect.New(t.GoType).Elem(), text); e != nil {
		return nil, fmt.Errorf("default %q is not a valid value: %s", text, e.Msg)
	}
	return func(dst reflect.Value) { t.SetFromStringUnchecked(dst, text) }, nil
}

// absent handles a parameter that the request does not carry (FastAPI:
// _validate_value_with_model_field with Undefined): required is "missing", else the
// default, else the zero value stays.
func (b *binder) absent(p *param, dst reflect.Value, loc schema.Loc) {
	switch {
	case p.required:
		b.errs = append(b.errs, missingError(loc))
	case p.bind.setDefault != nil:
		p.bind.setDefault(dst)
	}
}

// withLoc returns errs with loc prepended to every location (a converter reports
// the location inside the value: the index of a list element).
func withLoc(loc schema.Loc, errs []schema.ErrorDetail) []schema.ErrorDetail {
	for i := range errs {
		l := make(schema.Loc, 0, len(loc)+len(errs[i].Loc))
		l = append(l, loc...)
		errs[i].Loc = append(l, errs[i].Loc...)
	}
	return errs
}

// setOne converts one text value into dst.
func (b *binder) setOne(p *param, dst reflect.Value, s string) {
	if e := p.typ.SetFromString(dst, s); e != nil {
		e.Loc = slices.Clone(p.bind.loc)
		b.errs = append(b.errs, *e)
		return
	}
	if p.bind.hook {
		b.errs = append(b.errs, p.typ.ValidateHook(dst, s, slices.Clone(p.bind.loc))...)
	}
}

// setMany converts the values of a repeated parameter into the list dst.
func (b *binder) setMany(p *param, dst reflect.Value, ss []string) {
	errs := p.typ.SetFromStrings(dst, ss)
	if p.bind.elemHook {
		errs = b.withElemHooks(p, ss, errs)
	}
	if len(errs) > 0 {
		b.errs = append(b.errs, withLoc(p.bind.loc, errs)...)
		return
	}
	if p.bind.hook {
		b.errs = append(b.errs, p.typ.ValidateHook(dst, ss, slices.Clone(p.bind.loc))...)
	}
}

// withElemHooks runs the Validate hook of every element of a list that converted,
// and merges the hook errors with the conversion errors errs in element order:
// pydantic validates each element on its own, so `?ns=3&ns=x` reports both the
// hook failure of 3 and the int_parsing of x. The elements are converted again
// into scratch values (so the destination needs no unwrapping, whether it is a
// slice, an array, a pointer or an Opt). When the list as a whole failed (an error
// without an element index, such as too_long) no element is looked at, as in
// pydantic, which stops at the list.
func (b *binder) withElemHooks(p *param, ss []string, errs []schema.ErrorDetail) []schema.ErrorDetail {
	for _, e := range errs {
		if len(e.Loc) == 0 {
			return errs
		}
		if _, ok := e.Loc[0].(int); !ok {
			return errs
		}
	}
	elem := stripNullable(p.typ).Elem
	var out []schema.ErrorDetail
	ei := 0
	for i, s := range ss {
		for ei < len(errs) && errs[ei].Loc[0].(int) == i {
			out = append(out, errs[ei])
			ei++
		}
		failed := len(out) > 0 && out[len(out)-1].Loc[0] == i
		if failed {
			continue
		}
		tmp := reflect.New(elem.GoType).Elem()
		if elem.SetFromString(tmp, s) != nil {
			continue
		}
		out = append(out, elem.ValidateHook(tmp, s, schema.Loc{i})...)
	}
	out = append(out, errs[ei:]...) // errors past the last value (a missing tuple element)
	return out
}
