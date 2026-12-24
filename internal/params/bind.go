package params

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
// Package core's request handler (P2-08) calls BindInput;
// the type of the 422 error (RequestValidationError, P2-09) wraps BindResult.Errs.

// BindOptions are the route-level inputs of the binder.
type BindOptions struct {
	// LenientContentType is strict_content_type=False: a body without a
	// Content-Type header is parsed as JSON. The zero value is FastAPI's default,
	// strict.
	LenientContentType bool
	// EmbedBody is the route's embed_body_fields (FastAPI: computed over the body
	// parameters of the whole dependency tree). The dependant's own
	// ShouldEmbedBody is applied as well, as in request_body_to_args.
	EmbedBody bool
	// Inject supplies the values of injected fields; nil leaves them zero.
	Inject *InjectValues
	// SkipArgs leaves the path, query, body, form and file parameters of the input
	// struct unbound and unreported: the caller binds them itself (a GraphQL
	// resolver's arguments, docs/design/graphql.md §8.5.2). Header and cookie
	// parameters and the injected values are bound as usual.
	SkipArgs bool
}

// BindResult is what the binder produced.
type BindResult struct {
	// In is the input struct (addressable). When Errs is not empty it holds the
	// values that were valid and is not to be used.
	In reflect.Value
	// Errs are the validation errors, in FastAPI's order; the request is a 422.
	Errs []schema.ErrorDetail
	// Body is the parsed request body, for RequestValidationError.Body (FastAPI:
	// Body=None if body is Undefined else body); nil when there is none.
	Body *RequestBody
}

// BindInput reads the body the route needs and binds the input struct dep from
// the request (FastAPI: get_request_handler's body read followed by
// solve_dependencies for the endpoint's own parameters).
//
// Contract. BindInput works on ONE dependant: the media of the body it reads and
// the embedding it applies come from dep alone (plus o.embedBody). A route whose
// dependency tree has body parameters in several dependants must read the body
// once with readBody, using the media and the embed decision computed over the
// body parameters of the whole tree (P3), and then call BindInputWith for every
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
//   - *BodyJSONError: the body is not JSON (loc ["body", pos]); a 422 with one
//     error, raised before any parameter is looked at;
//   - *HTTPException with status 400 ("There was an error parsing the body", or a
//     form limit violation as Starlette words it);
//   - *http.MaxBytesError: the body limit was exceeded (P5-02 makes it a 413);
//   - an error wrapping ErrClientDisconnect: the client went away.
func BindInput(req Request, dep *Dependant, o BindOptions) (BindResult, error) {
	if err := dep.Prepare(); err != nil {
		return BindResult{}, err
	}
	body, err := readBody(req, dep.media, o.LenientContentType)
	if err != nil {
		return BindResult{}, err
	}
	return BindInputWith(req, dep, body, o), nil
}

// BindInputWith binds dep from the request and an already read body. A route whose
// dependencies each bind their own parameters reads the body once and calls it for
// every dependant (FastAPI passes the same body to every solve_dependencies). The
// dependant must have been prepared.
func BindInputWith(req Request, dep *Dependant, body *RequestBody, o BindOptions) BindResult {
	return BindInputInto(req, dep, body, o, reflect.New(dep.Typ).Elem())
}

// BindInputInto is BindInputWith that binds into in, an addressable struct value of the
// dependant's type that the caller made and filled in (a gRPC request message), instead of
// a new zero one. What the binder does not set keeps its value, and the result's In is in.
// It is a function of its own, not an option, so that BindInputWith does not let its
// options escape (the hot path keeps them on the stack).
func BindInputInto(req Request, dep *Dependant, body *RequestBody, o BindOptions, in reflect.Value) BindResult {
	b := binder{req: req, root: in}
	if !o.SkipArgs {
		b.bindText(dep.Path, mdPath)
		b.bindText(dep.Query, mdQuery)
	}
	b.bindText(dep.Header, mdHeader)
	b.bindText(dep.Cookie, mdCookie)
	if !o.SkipArgs {
		b.bindBody(dep, body, o)
	}
	if o.Inject != nil {
		dep.inject(in, o.Inject)
	}
	return BindResult{In: in, Errs: b.errs, Body: body}
}

// binder is the state of one BindInputWith call.
type binder struct {
	req  Request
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
	// echo maps, for a header model, the request name of a member whose name was
	// derived from the field name (x-client-name) to the field name
	// (x_client_name): FastAPI's model input is keyed by the validation alias,
	// which the errors echo.
	echo map[string]string
}

// prepare compiles the binder's plan of the dependant once: locations, decoders,
// defaults, hooks, the embed decision and the body media. The error is the list
// of definition mistakes found (a pattern that does not compile, a default that
// does not validate); checkParams reports it at Build.
func (d *Dependant) Prepare() error {
	d.prep.Do(func() { d.prepErr = d.doPrepare() })
	return d.prepErr
}

func (d *Dependant) doPrepare() error {
	var errs []error
	for _, list := range [][]*Param{d.Path, d.Query, d.Header, d.Cookie, d.Body} {
		for _, p := range list {
			if err := prepareParam(p); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", p.Desc, err))
			}
		}
	}
	d.media = BodyMediaOf(d.Body)
	d.embed = ShouldEmbedBody(d.Body)
	return errors.Join(errs...)
}

func prepareParam(p *Param) error {
	b := &paramBind{loc: schema.Loc{locSource(p.Source), p.Alias}}
	p.bind = b
	if p.Model != nil {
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

func prepareModel(p *Param, b *paramBind) error {
	b.loc = schema.Loc{locSource(p.Source)}
	dec, err := p.typ.Decoder()
	if err != nil {
		return err
	}
	b.dec = dec
	if len(p.Model.branches) > 0 {
		var errs []error
		for _, br := range p.Model.branches {
			names, _, err := prepareMembers(p, br)
			br.names = names
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}
	b.names, b.echo, err = prepareMembers(p, p.Model)
	return err
}

// prepareMembers prepares the members of the model m of p, and returns the request
// names of the members (the keys that are not extras) and, for a header model, the
// map from the header name of a member whose name was derived from the field name to
// that name.
func prepareMembers(p *Param, m *paramModel) (names []string, echo map[string]string, err error) {
	var errs []error
	for _, mp := range m.members {
		if err := prepareParam(mp); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", mp.Desc, err))
		}
		name := mp.Alias
		if p.Source == schema.SourceHeader {
			name = strings.ToLower(name)
		}
		names = append(names, name)
		if p.Source == schema.SourceHeader {
			// FastAPI also treats the field's own (underscore) name as taken when
			// the header name was derived from it (convert_underscores), so that
			// `save_data` is not an extra header of a model that has `save-data`.
			if under := strings.ReplaceAll(name, "-", "_"); under != name && mp.Alias == reflectx.KebabCase(reflectx.SnakeCase(mp.goName)) {
				names = append(names, under)
				if echo == nil {
					echo = map[string]string{}
				}
				echo[name] = under
			}
		}
	}
	return names, echo, errors.Join(errs...)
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
	case schema.KindSlice, schema.KindArray, schema.KindSet, schema.KindMap, schema.KindStruct, schema.KindAny:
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
func (b *binder) absent(p *Param, dst reflect.Value, loc schema.Loc) {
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
func (b *binder) setOne(p *Param, dst reflect.Value, s string) {
	if stripNullable(p.typ).Kind == schema.KindUnion {
		// a union reports the errors of every member, SetFromString only one
		if errs := p.typ.SetFromStrings(dst, []string{s}); len(errs) > 0 {
			for i := range errs {
				errs[i].Loc = append(slices.Clone(p.bind.loc), errs[i].Loc...)
			}
			b.errs = append(b.errs, errs...)
			return
		}
	} else if e := p.typ.SetFromString(dst, s); e != nil {
		e.Loc = slices.Clone(p.bind.loc)
		b.errs = append(b.errs, *e)
		return
	}
	if p.bind.hook {
		b.errs = append(b.errs, p.typ.ValidateHook(dst, s, slices.Clone(p.bind.loc))...)
	}
}

// setMany converts the values of a repeated parameter into the list dst.
func (b *binder) setMany(p *Param, dst reflect.Value, ss []string) {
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
func (b *binder) withElemHooks(p *Param, ss []string, errs []schema.ErrorDetail) []schema.ErrorDetail {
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
