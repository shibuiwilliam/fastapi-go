package schema

import (
	"errors"
	"fmt"
	"math/big"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// This file is the JSON decoder (P1-04): it validates a tree of Python-like
// values (see decode_input.go) against a compiled Type and stores the result in a
// Go value, collecting every error instead of stopping at the first. The rules
// are those of pydantic-core's validate_python in lax mode with
// from_attributes=True, which is how FastAPI validates a body (decision D-025,
// docs/reference/pydantic.md 0.2 and 3). The golden file
// testdata/decode_golden.json.gz records what real pydantic does.
//
// It is a two-pass design: the parser builds the value tree, then the decoders
// (one per Type node, built once by decoders) walk it and assign to the Go value.
// A fused single pass that skips the tree for the documents that need no conversion
// is DecodeJSON (decode_json.go); everything else, errors included, goes through the
// tree.

// Decoder validates input values and stores them in Go values of one Type
// (pydantic: the validator of a TypeAdapter). Build it once with (*Type).Decoder;
// it is immutable and safe for concurrent use.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Decoder struct {
	t *Type
	d *decoder
}

// Decoder returns the decoder of t. It builds, once per node, the decoders of t
// and of every type reachable from it, converts the default tags of the models and
// checks them, and reports definition mistakes (a default that does not validate)
// as an error. A Type from Compile or CompileField can be used.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (t *Type) Decoder() (*Decoder, error) {
	d, err := decoders.Build(t)
	if err != nil {
		return nil, err
	}
	if !d.checked.Load() {
		markRecursive(d)
		if err := d.checkDefaults(map[*decoder]bool{}); err != nil {
			return nil, err
		}
	}
	return &Decoder{t: t, d: d}, nil
}

// Type returns the type the decoder validates.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (d *Decoder) Type() *Type { return d.t }

// Decode validates input and stores it in dst, which must be settable and of type
// Type().GoType (a field, an element of a slice, or reflect.New(t).Elem()). It
// returns every validation error, in pydantic's order, with Loc starting with loc
// (pydantic: the loc prefix FastAPI adds, such as "body"); nil means success.
// input is a value tree as described in decode_input.go. dst is unspecified when
// errors are returned.
//
// The rules are pydantic's lax Python-mode rules (docs/reference/pydantic.md 3):
// an int field takes 1, 1.0, "1" and true; a str field takes only strings; a model
// takes only an object (model_attributes_type otherwise); a
// missing field is "missing" with the whole object as input; unknown fields are
// ignored, or extra_forbidden with `extra:"forbid"`.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (d *Decoder) Decode(dst reflect.Value, input any, loc Loc) []ErrorDetail {
	st := decState{prefix: loc}
	d.d.decode(&st, dst, input)
	if len(st.errs) == 0 {
		return nil
	}
	return st.errs
}

// DecodeUnionMembers is Decode for a union (the union may be behind a pointer or Opt):
// the member that is tried, or chosen by the tag, validates memberInput(i, input)
// instead of input, where i is the 0-based position of the member. The discriminator is
// read from input itself, and the errors of the union (a tag that is missing or
// invalid) show input. A form model uses it (FastAPI: _normalize_form_model, a
// BeforeValidator on each member): every member reads the form fields that are its own
// from the same form. Only the union at the top is affected, not the unions inside the
// members.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (d *Decoder) DecodeUnionMembers(dst reflect.Value, input any, loc Loc, memberInput func(member int, in any) any) []ErrorDetail {
	st := decState{prefix: loc, memberInput: memberInput}
	d.d.decode(&st, dst, input)
	if len(st.errs) == 0 {
		return nil
	}
	return st.errs
}

// ---------------------------------------------------------------------------
// state and errors

// locItem is one element of the location stack: a field name, a key or an index.
type locItem struct {
	name  string
	idx   int
	isIdx bool
}

// decState is the state of one Decode call.
type decState struct {
	prefix Loc
	stack  []locItem
	errs   []ErrorDetail
	rec    int // nesting of recursive nodes (see recursionLimit)
	// noChecks turns off the constraint tags and the Validate hooks: pydantic does not
	// validate a default (validate_default is false), so a default is decoded with
	// the type conversions only.
	noChecks bool
	// exact is how exactly the value being decoded matched its type, floored by the
	// converters; fieldsSet is the number of model fields set in it. Only the union
	// decoder reads them (pydantic: state.exactness and state.fields_set_count); the
	// zero values are "exact" and "no count".
	exact     exactness
	fieldsSet int
	hasFields bool
	// memberInput, when set by DecodeUnionMembers, makes the first union decoder reached
	// validate member i with memberInput(i, input) instead of the input.
	memberInput func(member int, in any) any
}

// exactness is how exactly an input matched a type (pydantic-core Exactness): a
// smaller value is a better match, so flooring raises the number.
type exactness uint8

const (
	exExact  exactness = iota // the input already is the type (a str for a str)
	exStrict                  // acceptable in strict mode (an int for a float)
	exLax                     // needed a lax conversion (a str for an int)
)

// floor lowers the exactness of the value being decoded to at most e.
func (st *decState) floor(e exactness) {
	if e > st.exact {
		st.exact = e
	}
}

// addFieldsSet adds n to the number of model fields set (pydantic: add_fields_set).
func (st *decState) addFieldsSet(n int) {
	st.fieldsSet += n
	st.hasFields = true
}

func (st *decState) push(name string) { st.stack = append(st.stack, locItem{name: name}) }
func (st *decState) pushIdx(i int)    { st.stack = append(st.stack, locItem{idx: i, isIdx: true}) }
func (st *decState) pop()             { st.stack = st.stack[:len(st.stack)-1] }

// loc returns the current location as a new Loc.
func (st *decState) loc() Loc {
	l := make(Loc, 0, len(st.prefix)+len(st.stack)+1)
	l = append(l, st.prefix...)
	for _, it := range st.stack {
		if it.isIdx {
			l = append(l, it.idx)
		} else {
			l = append(l, it.name)
		}
	}
	return l
}

// add records an error of the catalog at the current location.
func (st *decState) add(typ string, input any, kv ...any) {
	e := errDetail(typ, input, kv...)
	e.Loc = st.loc()
	st.errs = append(st.errs, *e)
}

// addAt records an error one level below the current location.
func (st *decState) addAt(name string, typ string, input any, kv ...any) {
	st.push(name)
	st.add(typ, input, kv...)
	st.pop()
}

// addIdx records an error at index i below the current location.
func (st *decState) addIdx(i int, typ string, input any, kv ...any) {
	st.pushIdx(i)
	st.add(typ, input, kv...)
	st.pop()
}

// addDetail records an error produced by a converter (empty Loc) at the current
// location followed by the extra location items.
func (st *decState) addDetail(e *ErrorDetail, extra ...any) {
	l := st.loc()
	l = append(l, extra...)
	e.Loc = append(l, e.Loc...)
	st.errs = append(st.errs, *e)
}

// ---------------------------------------------------------------------------
// the decoder of a node

// decodeMode says how a node is decoded.
type decodeMode uint8

const (
	modeKind    decodeMode = iota // by the node's Kind
	modeLiteral                   // an `enum` tag (Literal)
	modeJSON                      // the type implements json.Unmarshaler
)

// decoder is the compiled decoder of one Type node (the artifact of StageDecode).
type decoder struct {
	t    *Type
	kind Kind
	mode decodeMode

	elem *decoder // pointer, Opt, slice, array, map value
	key  *decoder // map key

	fields []decField // struct
	forbid bool       // extra:"forbid"

	union *unionDecoder // KindUnion

	validate bool            // the type implements Validator
	cons     *constraintPlan // the constraint tags of the node (P1-05), nil when there are none

	checked   atomic.Bool // defaults verified
	recursive atomic.Bool // the node is where a recursive type refers back to itself (see markRecursive)

	fastOnce sync.Once // fastRoot is built by the first DecodeJSON (decode_json.go)
	fastRoot *fastNode
}

// decField is a struct member of a decoder.
type decField struct {
	f        *Field
	name     string
	d        *decoder
	required bool
	notNull  bool // an Opt with a default that is not null: null is an error
	def      defaultMode
	defVal   reflect.Value // an immutable scalar default, converted once
	defTree  any           // the input a default is decoded from, once per use
	defText  string
}

type defaultMode uint8

const (
	noDefault  defaultMode = iota
	defScalar              // defVal holds the value
	defDecoded             // defTree is decoded afresh for every use (slices, maps, structs ...)
)

var decoders = NewBuilder(StageDecode, func(s *Session[decoder], t *Type, out *decoder) error {
	out.t, out.kind = t, t.Kind
	out.validate = t.Hooks.Validate
	out.cons = t.cons
	if t.Kind == KindUnion {
		return out.buildUnion(s, t)
	}
	switch {
	case t.Literal != nil:
		out.mode = modeLiteral
		return nil
	case t.Hooks.JSONUnmarshal && jsonHookKind(t.Kind):
		out.mode = modeJSON
		return nil
	}
	switch t.Kind {
	case KindPtr, KindOpt, KindSlice, KindArray, KindSet:
		e, err := s.Build(t.Elem)
		if err != nil {
			return err
		}
		out.elem = e
	case KindMap:
		k, err := s.Build(t.Key)
		if err != nil {
			return err
		}
		e, err := s.Build(t.Elem)
		if err != nil {
			return err
		}
		out.key, out.elem = k, e
	case KindStruct:
		out.forbid = t.Config.Extra == reflectx.ExtraForbid
		out.fields = make([]decField, len(t.Fields))
		var errs []error
		for i, f := range t.Fields {
			fd, err := s.Build(f.Type)
			if err != nil {
				return err
			}
			df := decField{f: f, name: f.Name, d: fd, required: f.Required, notNull: f.optRejectsNull()}
			if f.Meta.Default != nil {
				if err := df.buildDefault(t, f); err != nil {
					errs = append(errs, err)
				}
			}
			out.fields[i] = df
		}
		return errors.Join(errs...)
	}
	return nil
})

// jsonHookKind reports the kinds whose json.Unmarshaler is honoured: user types.
// The kinds with a built-in meaning (time.Time, UUID, enums, any ...) are decoded
// by their own rules.
func jsonHookKind(k Kind) bool {
	switch k {
	case KindBool, KindInt, KindUint, KindFloat, KindString, KindBytes, KindText,
		KindSlice, KindArray, KindMap, KindStruct:
		return true
	}
	return false
}

// buildDefault converts the default tag of a member. An immutable scalar is
// converted now; anything else keeps an input tree that is decoded for each use,
// so that no two decoded values share a slice, map or pointer.
func (df *decField) buildDefault(owner *Type, f *Field) error {
	text := *f.Meta.Default
	df.defText = text
	fail := func(err error) error {
		return &CompileError{GoType: owner.GoType, Field: f.GoName, Err: fmt.Errorf("invalid default %q: %v", text, err)}
	}
	if isNullDefault(f) {
		// default:"null" on a pointer or an Opt is null (pydantic: x: T | None = None),
		// not the text "null"
		df.def, df.defTree = defDecoded, nil
		return nil
	}
	if compositeKind(f.Type) {
		tree, err := jsonx.Parse([]byte(text))
		if err != nil {
			return fail(err)
		}
		df.def, df.defTree = defDecoded, tree
		return nil
	}
	if immutableKind(f.Type.Kind) {
		v := reflect.New(f.Type.GoType).Elem()
		if e := f.Type.convertString(v, text); e != nil {
			return fail(errors.New(e.Msg))
		}
		df.def, df.defVal = defScalar, v
		return nil
	}
	if bytesDefault(f.Type) {
		// the text of a bytes default is the bytes (b"abc"), whatever the mode of the
		// JSON strings: it is not base64 or hex to read
		df.def, df.defTree = defDecoded, []byte(text)
		return nil
	}
	df.def, df.defTree = defDecoded, text // a pointer, Opt, any or custom scalar: decoded from the text
	return nil
}

// compositeKind reports whether a default of the type is JSON: slices, arrays, maps,
// structs and any (json.RawMessage too), also behind pointers and Opt.
func compositeKind(t *Type) bool {
	for t.Kind == KindPtr || t.Kind == KindOpt {
		t = t.Elem
	}
	if t.Literal != nil {
		// a numeric or bool Literal is written as a JSON number or bool: the text "1"
		// is a str to setString and never matches Literal[1]
		return t.Kind != KindString
	}
	switch t.Kind {
	case KindSlice, KindArray, KindMap, KindStruct, KindAny, KindSet, KindUnion:
		return true
	}
	return false
}

func immutableKind(k Kind) bool {
	switch k {
	case KindBool, KindInt, KindUint, KindFloat, KindString, KindTime, KindDuration, KindUUID,
		KindIP, KindPrefix, KindEnum, KindDate, KindTimeOfDay, KindEmail, KindWebURL:
		return true
	}
	return false
}

// checkDefaults decodes every composite default once (the decoders are complete
// now), so that a default that does not validate is reported when the decoder is
// built, not on a request.
func (d *decoder) checkDefaults(seen map[*decoder]bool) error {
	if d == nil || seen[d] || d.checked.Load() {
		return nil
	}
	seen[d] = true
	var errs []error
	for i := range d.fields {
		df := &d.fields[i]
		if df.def == defDecoded {
			st := decState{noChecks: true}
			dst := reflect.New(df.f.Type.GoType).Elem()
			df.d.decode(&st, dst, df.defTree)
			if len(st.errs) > 0 {
				errs = append(errs, &CompileError{GoType: d.t.GoType, Field: df.f.GoName,
					Err: fmt.Errorf("invalid default %q: %v", df.defText, NewValidationError(st.errs...))})
			}
		}
		if err := df.d.checkDefaults(seen); err != nil {
			errs = append(errs, err)
		}
	}
	for _, c := range []*decoder{d.elem, d.key} {
		if err := c.checkDefaults(seen); err != nil {
			errs = append(errs, err)
		}
	}
	if d.union != nil {
		for _, m := range d.union.members {
			if err := m.checkDefaults(seen); err != nil {
				errs = append(errs, err)
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	d.checked.Store(true)
	return nil
}

// decode validates in and stores it in dst.
func (d *decoder) decode(st *decState, dst reflect.Value, in any) {
	in = canon(in)
	if d.recursive.Load() {
		if st.rec >= recursionLimit {
			st.addRecursion(in)
			return
		}
		st.rec++
		defer func() { st.rec-- }()
	}
	before := len(st.errs)
	switch d.mode {
	case modeLiteral:
		d.decodeLiteral(st, dst, in)
	case modeJSON:
		d.decodeJSON(st, dst, in)
	default:
		d.decodeKind(st, dst, in)
	}
	if len(st.errs) != before || st.noChecks {
		return
	}
	// The constraint tags of a scalar, a slice or a map are checked by the converters
	// (decodeScalar, decodeSlice, decodeMap), where pydantic checks them; only the
	// types a json.Unmarshaler fills are checked here, on the stored value. Then the
	// Validate hook, which runs after every constraint and only when nothing failed.
	if d.mode == modeJSON && d.cons != nil {
		if e := d.cons.checkValue(dst, in); e != nil {
			e.setInput(in)
			st.addDetail(e)
			return
		}
	}
	if d.validate {
		runValidateHook(st, dst, in)
	}
}

func (d *decoder) decodeKind(st *decState, dst reflect.Value, in any) {
	switch d.kind {
	case KindPtr:
		if in == nil {
			dst.SetZero()
			return
		}
		p := reflect.New(d.t.Elem.GoType)
		d.elem.decode(st, p.Elem(), in)
		dst.Set(p)
	case KindOpt:
		acc, ok := optAccess(dst)
		if !ok {
			st.add("model_attributes_type", in)
			return
		}
		if in == nil {
			acc.optSetState(optNull)
			return
		}
		acc.optSetState(optValue)
		d.elem.decode(st, reflect.ValueOf(acc.optValuePtr()).Elem(), in)
	case KindStruct:
		d.decodeStruct(st, dst, in)
	case KindSlice:
		d.decodeSlice(st, dst, in)
	case KindArray:
		st.floor(exLax) // a tuple from a list
		d.decodeArray(st, dst, in)
	case KindMap:
		d.decodeMap(st, dst, in)
	case KindSet:
		st.floor(exLax) // a set from a list
		d.decodeSet(st, dst, in)
	case KindAny:
		st.floor(exStrict)
		d.decodeAny(st, dst, in)
	case KindUnion:
		d.decodeUnion(st, dst, in)
	default:
		d.decodeScalar(st, dst, in)
	}
}

func (d *decoder) decodeStruct(st *decState, dst reflect.Value, in any) {
	dv, ok := dictOf(in)
	if !ok {
		// from_attributes=True: a model given anything but a dict is
		// model_attributes_type, never model_type (decision D-025)
		st.add("model_attributes_type", in)
		return
	}
	st.floor(exStrict) // a new model is built from the dict
	errsBefore, set := len(st.errs), 0
	for i := range d.fields {
		df := &d.fields[i]
		v, present := dv.get(df.name)
		if !present {
			switch {
			case df.def != noDefault:
				if fv, ok := df.f.Value(dst, true); ok {
					df.applyDefault(st, fv)
				}
			case df.required:
				st.addAt(df.name, "missing", in)
			}
			continue
		}
		fv, ok := df.f.Value(dst, true)
		if !ok {
			continue
		}
		st.push(df.name)
		fieldErrs := len(st.errs)
		if v == nil && df.notNull {
			// an Opt with a default is T, not T | None: null is an error of the element
			// (a type that accepts null, Opt[any] or Opt[*T], keeps it: the member is null)
			before := len(st.errs)
			df.d.elem.decode(st, reflect.New(df.d.t.Elem.GoType).Elem(), nil)
			if len(st.errs) == before {
				if a, ok := optAccess(fv); ok {
					a.optSetState(optNull)
				}
			}
		} else {
			df.d.decode(st, fv, v)
		}
		st.pop()
		if len(st.errs) == fieldErrs {
			set++
		}
	}
	if d.forbid {
		dv.each(func(k string, v any) {
			if d.t.FieldByName(k) == nil {
				st.addAt(k, "extra_forbidden", v)
			}
		})
	}
	if len(st.errs) == errsBefore {
		// the fields set by the input (not the defaults), for the union decoder to
		// pick the member that matches the most (pydantic: fields_set_count)
		st.addFieldsSet(set)
	}
}

// applyDefault stores the default of a member that is absent from the input.
func (df *decField) applyDefault(st *decState, fv reflect.Value) {
	if df.def == defScalar {
		fv.Set(df.defVal)
		return
	}

	// A default was checked when the decoder was built, so this does not fail; an
	// error would be a bug, and is recorded rather than lost. A default is not
	// validated against the constraint tags or the Validate hooks (pydantic's
	// validate_default is false).
	old, oldExact, oldFS, oldHas := st.noChecks, st.exact, st.fieldsSet, st.hasFields
	st.noChecks = true
	df.d.decode(st, fv, df.defTree)
	// a default says nothing about how well the input matched
	st.noChecks, st.exact, st.fieldsSet, st.hasFields = old, oldExact, oldFS, oldHas
	if df.f.Type.Kind == KindOpt {
		// pydantic: a default is not part of model_fields_set
		if a, ok := optAccess(fv); ok {
			a.optMarkDefault()
		}
	}
}

func (d *decoder) decodeSlice(st *decState, dst reflect.Value, in any) {
	list, ok := in.([]any)
	if !ok {
		st.add("list_type", in)
		return
	}
	p := d.cons
	if st.noChecks {
		p = nil
	}
	if p != nil && p.maxLen >= 0 && len(list) > p.maxLen {
		// pydantic counts the items while it validates them and stops at the first
		// one beyond max_length, dropping the errors of the earlier items: so the
		// only error is too_long, and the items need not be validated at all
		e := p.tooLong("List", len(list))
		e.setInput(in)
		st.addDetail(e)
		return
	}
	out := reflect.MakeSlice(d.t.GoType, len(list), len(list))
	before := len(st.errs)
	for i, v := range list {
		st.pushIdx(i)
		d.elem.decode(st, out.Index(i), v)
		st.pop()
	}
	if p != nil && p.minLen >= 0 && len(list) < p.minLen && len(st.errs) == before {
		// min_length is checked after the items, and only when they are all valid
		e := p.tooShort("List", len(list))
		e.setInput(in)
		st.addDetail(e)
		return
	}
	dst.Set(out)
}

func (d *decoder) decodeArray(st *decState, dst reflect.Value, in any) {
	list, ok := in.([]any)
	if !ok {
		st.add("tuple_type", in)
		return
	}
	n := d.t.Len
	if len(list) > n {
		// pydantic checks the length of a fixed tuple before its items
		st.add("too_long", list, "field_type", "Tuple", "max_length", n, "actual_length", len(list))
		return
	}
	out := reflect.New(d.t.GoType).Elem()
	for i := 0; i < n; i++ {
		if i >= len(list) {
			st.addIdx(i, "missing", list)
			continue
		}
		st.pushIdx(i)
		d.elem.decode(st, out.Index(i), list[i])
		st.pop()
	}
	dst.Set(out)
}

func (d *decoder) decodeMap(st *decState, dst reflect.Value, in any) {
	dv, ok := dictOf(in)
	if !ok {
		st.add("dict_type", in)
		return
	}
	out := reflect.MakeMapWithSize(d.t.GoType, dv.len())
	kt, vt := d.t.GoType.Key(), d.t.GoType.Elem()
	p := d.cons
	if st.noChecks {
		p = nil
	}
	before := len(st.errs)
	tooLong := false
	dv.each(func(k string, v any) {
		if tooLong {
			return
		}
		kv := reflect.New(kt).Elem()
		if d.key.kind != KindString {
			st.floor(exLax) // a key is a str in the input
		}
		failed := false
		if e := d.key.t.setString(kv, k); e != nil {
			// a key error is located at (key, "[key]"); the value is validated all the same
			st.addDetail(e, k, "[key]")
			failed = true
		}
		vv := reflect.New(vt).Elem()
		errsBefore := len(st.errs)
		st.push(k)
		d.elem.decode(st, vv, v)
		st.pop()
		if !failed && len(st.errs) == errsBefore {
			out.SetMapIndex(kv, vv)
			if p != nil && p.maxLen >= 0 && out.Len() > p.maxLen {
				// pydantic checks max_length as each valid entry is stored and stops
				// at the first one beyond it: the errors collected so far are dropped
				// and the count of the input is not known
				tooLong = true
			}
		}
	})
	if tooLong {
		st.errs = st.errs[:before]
		e := p.tooLong("Dictionary", -1)
		e.setInput(in)
		st.addDetail(e)
		return
	}
	if p != nil && p.minLen >= 0 && out.Len() < p.minLen && len(st.errs) == before {
		e := p.tooShort("Dictionary", out.Len())
		e.setInput(in)
		st.addDetail(e)
		return
	}
	dst.Set(out)
}

func (d *decoder) decodeAny(st *decState, dst reflect.Value, in any) {
	if dst.Kind() != reflect.Interface { // json.RawMessage
		b, err := jsonx.Marshal(in)
		if err != nil {
			st.add("value_error", in, "error", err)
			return
		}
		dst.SetBytes(b)
		return
	}
	v, err := plainValue(in, 0)
	if err != nil {
		st.add("recursion_depth_exceeded", nil)
		return
	}
	if v == nil {
		dst.SetZero()
		return
	}
	dst.Set(reflect.ValueOf(v))
}

// decodeJSON decodes into a type that implements json.Unmarshaler: the value tree
// is written as JSON and handed to UnmarshalJSON. An error is a value_error. The
// method runs on a fresh value, so dst is untouched on failure.
func (d *decoder) decodeJSON(st *decState, dst reflect.Value, in any) {
	b, err := jsonx.Marshal(in)
	if err != nil {
		st.add("value_error", in, "error", err)
		return
	}
	tmp := reflect.New(d.t.GoType)
	um, ok := tmp.Interface().(interface{ UnmarshalJSON([]byte) error })
	if !ok {
		st.add("model_attributes_type", in)
		return
	}
	if err := um.UnmarshalJSON(b); err != nil {
		st.add("value_error", in, "error", err)
		return
	}
	dst.Set(tmp.Elem())
}

// bigToFloat converts a big integer the way Python's float(int) does; ok is false
// when it overflows float64.
func bigToFloat(b *big.Int) (float64, bool) {
	f, _ := new(big.Float).SetInt(b).Float64()
	return f, !(f > 1.7976931348623157e308 || f < -1.7976931348623157e308)
}

// bytesDefault reports whether t is a bytes node, also behind pointers and Opt.
func bytesDefault(t *Type) bool {
	for t.Kind == KindPtr || t.Kind == KindOpt {
		t = t.Elem
	}
	return t.Kind == KindBytes
}
