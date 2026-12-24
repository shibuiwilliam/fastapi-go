package protogen

import (
	"errors"
	"fmt"
	"math"
	"reflect"
	"strings"

	"google.golang.org/protobuf/types/descriptorpb"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type fdt = descriptorpb.FieldDescriptorProto_Type

const (
	tBool     = descriptorpb.FieldDescriptorProto_TYPE_BOOL
	tInt32    = descriptorpb.FieldDescriptorProto_TYPE_INT32
	tInt64    = descriptorpb.FieldDescriptorProto_TYPE_INT64
	tUint32   = descriptorpb.FieldDescriptorProto_TYPE_UINT32
	tUint64   = descriptorpb.FieldDescriptorProto_TYPE_UINT64
	tSint32   = descriptorpb.FieldDescriptorProto_TYPE_SINT32
	tSint64   = descriptorpb.FieldDescriptorProto_TYPE_SINT64
	tFixed32  = descriptorpb.FieldDescriptorProto_TYPE_FIXED32
	tFixed64  = descriptorpb.FieldDescriptorProto_TYPE_FIXED64
	tSfixed32 = descriptorpb.FieldDescriptorProto_TYPE_SFIXED32
	tSfixed64 = descriptorpb.FieldDescriptorProto_TYPE_SFIXED64
	tFloat    = descriptorpb.FieldDescriptorProto_TYPE_FLOAT
	tDouble   = descriptorpb.FieldDescriptorProto_TYPE_DOUBLE
	tString   = descriptorpb.FieldDescriptorProto_TYPE_STRING
	tBytes    = descriptorpb.FieldDescriptorProto_TYPE_BYTES
	tMessage  = descriptorpb.FieldDescriptorProto_TYPE_MESSAGE
	tEnum     = descriptorpb.FieldDescriptorProto_TYPE_ENUM
)

// member is one field of a message: the Go field, its compiled schema field and
// its pb tag.
type member struct {
	sf  reflect.StructField
	f   *schema.Field
	tag Tag
}

// scope is the message being filled.
type scope struct {
	desc   *descriptorpb.DescriptorProto
	full   string // dotted, without the leading dot
	goType reflect.Type

	names   map[string]string // proto field name -> Go field
	numbers map[int32]string  // field number -> Go field
	nested  map[string]bool
	oneofs  map[string]bool
	synth   []*descriptorpb.FieldDescriptorProto
}

func newScope(desc *descriptorpb.DescriptorProto, full string, gt reflect.Type) *scope {
	return &scope{desc: desc, full: full, goType: gt, names: map[string]string{}, numbers: map[int32]string{}, nested: map[string]bool{}, oneofs: map[string]bool{}}
}

// opts tracks which options of a pb tag a type mapping used.
type opts struct {
	tag                  Tag
	zigzagUsed, fixedUse bool
}

// leaf is the protobuf type of a singular value.
type leaf struct {
	typ  fdt
	name string // the type name (with the leading dot) of a message or an enum
}

func (l leaf) isMessage() bool { return l.typ == tMessage }

func (fb *fileBuilder) wkt(path, name string) leaf {
	fb.use(path)
	return leaf{typ: tMessage, name: ".google.protobuf." + name}
}

// peel strips pointers and Opt and reports whether there were any.
func peel(t *schema.Type) (*schema.Type, bool) {
	p := false
	for t != nil && (t.Kind == schema.KindPtr || t.Kind == schema.KindOpt) {
		t, p = t.Elem, true
	}
	return t, p
}

// isStructMap is map[string]any (google.protobuf.Struct); isListValue is []any
// (google.protobuf.ListValue).
func isStructMap(t *schema.Type) bool {
	return t.Kind == schema.KindMap && t.Key != nil && t.Key.Kind == schema.KindString && t.GoType.Elem().Kind() == reflect.Interface
}

func isListValue(t *schema.Type) bool {
	return t.Kind == schema.KindSlice && t.GoType.Elem().Kind() == reflect.Interface
}

// modelMessage returns the full name (with the leading dot) of the message for
// the struct type st, creating it on first use. fallback names an unnamed struct.
func (fb *fileBuilder) modelMessage(st reflect.Type, fallback string) string {
	if mi, ok := fb.models[st]; ok {
		return mi.full
	}
	cst, err := schema.Compile(st)
	if err != nil {
		fb.addErr(err)
		return ""
	}
	if cst.Kind != schema.KindStruct {
		fb.errorf("grpcx: %v is not a message type (it is a %v)", st, cst.Kind)
		return ""
	}
	name := fallback
	if st.Name() != "" {
		var ok bool
		if name, ok = messageName(st, cst.Name); !ok {
			fb.errorf("grpcx: cannot derive a protobuf message name for %v (give it a ProtoMessageName() string method)", st)
			return ""
		}
	}
	if !fb.claim(name, st.String()) {
		return ""
	}
	full := "." + fb.pkg + "." + name
	fb.models[st] = &modelInfo{full: full}
	fb.typeNames[st] = fb.pkg + "." + name
	d := &descriptorpb.DescriptorProto{Name: ptr(name)}
	fb.fd.MessageType = append(fb.fd.MessageType, d)
	if cst.Config.Description != nil {
		fb.comment(fb.pkg+"."+name, *cst.Config.Description)
	} else if cst.Config.Title != nil {
		fb.comment(fb.pkg+"."+name, *cst.Config.Title)
	}
	fb.fill(newScope(d, fb.pkg+"."+name, st), fb.modelMembers(cst))
	return full
}

// modelMembers lists the fields of a compiled struct with their pb tags and
// reports the fields that have none.
func (fb *fileBuilder) modelMembers(st *schema.Type) []member {
	fb.errs = append(fb.errs, hiddenFieldErrors(st.GoType)...)
	var out []member
	for _, f := range st.Fields {
		sf := st.GoType.FieldByIndex(f.Index)
		tag, err := ParseTag(st.GoType, sf)
		switch {
		case err != nil:
			fb.addErr(err)
		case !tag.Present:
			fb.addErr(&TagError{Type: st.GoType, Field: sf.Name, Msg: `the field has no pb tag; write pb:"N" (the field number) or pb:"-" to leave it out of the message`})
		case tag.Skip:
		case tag.Star:
			fb.addErr(&TagError{Type: st.GoType, Field: sf.Name, Tag: "*", Msg: `pb:"*" is for the In struct of a method, not for a field of a message`})
		default:
			out = append(out, member{sf: sf, f: f, tag: tag})
		}
	}
	return out
}

// hiddenFieldErrors finds the fields that schema leaves out of a model (json:"-",
// unexported, an embedded struct that is flattened) but that carry a pb number:
// the number would be silently lost.
func hiddenFieldErrors(t reflect.Type) []error {
	var errs []error
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Name == "_" {
			continue
		}
		tag, err := ParseTag(t, sf)
		if err != nil {
			continue // modelMembers reports it for a field that is a member
		}
		live := tag.Present && !tag.Skip
		jsonName := strings.Split(sf.Tag.Get("json"), ",")[0]
		switch {
		case sf.Anonymous && jsonName == "" && structOf(sf.Type) != nil && !isOptOrUnion(sf.Type):
			if live {
				errs = append(errs, &TagError{Type: t, Field: sf.Name, Tag: sf.Tag.Get("pb"), Msg: "an embedded struct is flattened into its parent and cannot have a pb tag; give each of its fields a pb tag, or name the field"})
			}
			errs = append(errs, hiddenFieldErrors(structOf(sf.Type))...)
		case live && sf.Tag.Get("json") == "-":
			errs = append(errs, &TagError{Type: t, Field: sf.Name, Tag: sf.Tag.Get("pb"), Msg: `the field has json:"-", so it is not part of the model; remove the json tag or use pb:"-"`})
		case live && !sf.IsExported():
			errs = append(errs, &TagError{Type: t, Field: sf.Name, Tag: sf.Tag.Get("pb"), Msg: "an unexported field cannot be part of a message"})
		}
	}
	return errs
}

func structOf(t reflect.Type) reflect.Type {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() == reflect.Struct {
		return t
	}
	return nil
}

func isOptOrUnion(t reflect.Type) bool {
	st := structOf(t)
	return st != nil && (reflectx.DefaultIsOpt(st) || reflectx.DefaultIsUnion(st))
}

func injectKind(sf reflect.StructField) string {
	if k := reflectx.DefaultInject(sf.Type); k != reflectx.InjectNone {
		return k.String()
	}
	return ""
}

// walkInput calls cb for every field of the In struct t that has a pb tag (and for
// every tag that cannot be parsed), looking inside embedded structs that have no
// tags of their own. idx is the index path for reflect's FieldByIndex.
func walkInput(t reflect.Type, prefix []int, cb func(sf reflect.StructField, tag Tag, idx []int, err error)) {
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Name == "_" {
			continue
		}
		idx := append(append([]int(nil), prefix...), i)
		tag, err := ParseTag(t, sf)
		if err != nil {
			cb(sf, tag, idx, err)
			continue
		}
		if !tag.Present {
			if sf.Anonymous {
				if st := structOf(sf.Type); st != nil && !isOptOrUnion(sf.Type) && reflectx.DefaultInject(sf.Type) == reflectx.InjectNone {
					if ft, ferr := reflectx.ParseFieldTags(string(sf.Tag)); ferr == nil && ft.Source.Source == reflectx.SourceNone {
						walkInput(st, idx, cb)
					}
				}
			}
			continue
		}
		if !sf.IsExported() && !tag.Skip {
			cb(sf, tag, idx, &TagError{Type: t, Field: sf.Name, Tag: sf.Tag.Get("pb"), Msg: "an unexported field cannot be part of a message"})
			continue
		}
		cb(sf, tag, idx, nil)
	}
}

func joinErrors(errs []error) error { return errors.Join(errs...) }

// fill adds the fields of members to the message of sc, then the synthetic
// oneofs of the proto3 optional fields (after every real oneof, which protodesc
// requires).
func (fb *fileBuilder) fill(sc *scope, members []member) {
	for _, m := range members {
		fb.field(sc, m)
	}
	for _, f := range sc.synth {
		name := "_" + f.GetName()
		for sc.oneofs[name] || sc.names[name] != "" {
			name = "X" + name
		}
		sc.oneofs[name] = true
		f.OneofIndex = ptr(int32(len(sc.desc.OneofDecl)))
		sc.desc.OneofDecl = append(sc.desc.OneofDecl, &descriptorpb.OneofDescriptorProto{Name: ptr(name)})
	}
}

func (sc *scope) where(m member) string { return fmt.Sprintf("%v.%s", sc.goType, m.sf.Name) }

func (fb *fileBuilder) tagErr(sc *scope, m member, format string, args ...any) {
	fb.addErr(&TagError{Type: sc.goType, Field: m.sf.Name, Tag: m.sf.Tag.Get("pb"), Msg: fmt.Sprintf(format, args...)})
}

// add appends a field to the message after checking its number and name.
func (fb *fileBuilder) add(sc *scope, m member, f *descriptorpb.FieldDescriptorProto) bool {
	ok := true
	if prev, dup := sc.numbers[f.GetNumber()]; dup {
		fb.tagErr(sc, m, "field number %d is used by both %s and %s", f.GetNumber(), prev, m.sf.Name)
		ok = false
	}
	if prev, dup := sc.names[f.GetName()]; dup {
		hint := "use the name= option"
		if f.OneofIndex != nil {
			hint = "the names of the members of a union come from their type names; use a different type"
		}
		fb.tagErr(sc, m, "the protobuf field name %q is used by both %s and %s (%s)", f.GetName(), prev, m.sf.Name, hint)
		ok = false
	}
	if !ok {
		return false
	}
	sc.numbers[f.GetNumber()] = m.sf.Name
	sc.names[f.GetName()] = m.sf.Name
	sc.desc.Field = append(sc.desc.Field, f)
	return true
}

// field adds the field(s) of one member.
func (fb *fileBuilder) field(sc *scope, m member) {
	name := protoFieldName(m.sf, m.tag)
	if !isIdent(name) {
		fb.tagErr(sc, m, "%q is not a valid protobuf field name (use the name= option)", name)
		return
	}
	t, ptrd := peel(m.f.Type)
	if t.Kind != schema.KindUnion && len(m.tag.Numbers) != 1 {
		fb.tagErr(sc, m, "several field numbers (a|b) are for a union field (schema.Union2 ... Union8); this field is not one")
		return
	}
	o := &opts{tag: m.tag}
	var added bool
	if t.Kind == schema.KindUnion {
		added = fb.unionField(sc, m, name, t, o)
	} else {
		added = fb.plainField(sc, m, name, t, ptrd, o)
	}
	if !added {
		return
	}
	if m.tag.Zigzag && !o.zigzagUsed {
		fb.tagErr(sc, m, "the zigzag option applies to signed integers; the field is %v", m.sf.Type)
	}
	if m.tag.Fixed && !o.fixedUse {
		fb.tagErr(sc, m, "the fixed option applies to integers; the field is %v", m.sf.Type)
	}
	if m.tag.Oneof != "" && t.Kind != schema.KindUnion {
		fb.tagErr(sc, m, "the oneof= option is for a union field (schema.Union2 ... Union8); this field is not one")
	}
	desc := m.f.Meta.Description
	if desc == nil {
		desc = m.f.Meta.Title
	}
	if desc != nil {
		fb.comment(sc.full+"."+name, *desc)
	}
}

func jsonNameOf(m member, name string) string {
	if m.f != nil && m.f.Name != "" {
		return m.f.Name
	}
	return lowerCamel(name)
}

func fieldProto(name string, number int32, json string, l leaf, repeated bool) *descriptorpb.FieldDescriptorProto {
	f := &descriptorpb.FieldDescriptorProto{
		Name: ptr(name), Number: ptr(number), JsonName: ptr(json), Type: ptr(l.typ),
		Label: ptr(descriptorpb.FieldDescriptorProto_LABEL_OPTIONAL),
	}
	if repeated {
		f.Label = ptr(descriptorpb.FieldDescriptorProto_LABEL_REPEATED)
	}
	if l.name != "" {
		f.TypeName = ptr(l.name)
	}
	return f
}

func (fb *fileBuilder) plainField(sc *scope, m member, name string, t *schema.Type, ptrd bool, o *opts) bool {
	where := sc.where(m)
	number := m.tag.Numbers[0]
	json := jsonNameOf(m, name)
	deprecated := m.f.Meta.Deprecated
	finish := func(f *descriptorpb.FieldDescriptorProto) bool {
		if deprecated {
			f.Options = &descriptorpb.FieldOptions{Deprecated: ptr(true)}
		}
		return fb.add(sc, m, f)
	}
	nested := pascal(name)

	switch {
	case isStructMap(t) || isListValue(t):
		l, ok := fb.leafOf(sc, m, t, o, nested)
		return ok && finish(fieldProto(name, number, json, l, false))

	case t.Kind == schema.KindSlice || t.Kind == schema.KindArray || t.Kind == schema.KindSet:
		if m.f.Meta.Default != nil {
			fb.tagErr(sc, m, "a repeated field cannot have a default (proto3 has no presence for a list; an empty list and a missing one are the same): remove default, or use pb:\"-\"")
			return false
		}
		l, ok := fb.elemLeaf(sc, m, t.Elem, o, nested, "repeated")
		return ok && finish(fieldProto(name, number, json, l, true))

	case t.Kind == schema.KindMap:
		if m.f.Meta.Default != nil {
			fb.tagErr(sc, m, "a map field cannot have a default (proto3 has no presence for a map): remove default, or use pb:\"-\"")
			return false
		}
		return fb.mapField(sc, m, name, t, o, finish)
	}

	l, ok := fb.leafOf(sc, m, t, o, nested)
	if !ok {
		return false
	}
	wrapper := false
	if m.tag.Wrapper {
		w, okw := wrapperOf(l)
		switch {
		case !ptrd:
			fb.tagErr(sc, m, "the wrapper option is for a pointer or an Opt of a scalar (*T, Opt[T]); %s is %v (without a pointer a scalar has no presence to wrap)", where, m.sf.Type)
			return false
		case !okw:
			fb.tagErr(sc, m, "the wrapper option does not apply to %v (google.protobuf wrappers exist for bool, int32, int64, uint32, uint64, float, double, string and bytes; not for sint, fixed, enums or messages)", m.sf.Type)
			return false
		}
		fb.use("google/protobuf/wrappers.proto")
		l = leaf{typ: tMessage, name: ".google.protobuf." + w}
		wrapper = true
	}
	f := fieldProto(name, number, json, l, false)
	if !l.isMessage() && !wrapper && (ptrd || m.f.Meta.Default != nil) {
		f.Proto3Optional = ptr(true)
		sc.synth = append(sc.synth, f)
	}
	return finish(f)
}

func wrapperOf(l leaf) (string, bool) {
	switch l.typ {
	case tBool:
		return "BoolValue", true
	case tInt32:
		return "Int32Value", true
	case tInt64:
		return "Int64Value", true
	case tUint32:
		return "UInt32Value", true
	case tUint64:
		return "UInt64Value", true
	case tFloat:
		return "FloatValue", true
	case tDouble:
		return "DoubleValue", true
	case tString:
		return "StringValue", true
	case tBytes:
		return "BytesValue", true
	}
	return "", false
}

// elemLeaf maps the element of a repeated field or the value of a map. what is
// "repeated" or "map".
func (fb *fileBuilder) elemLeaf(sc *scope, m member, e *schema.Type, o *opts, nested, what string) (leaf, bool) {
	ee, hadPtr := peel(e)
	switch {
	case isStructMap(ee) || isListValue(ee):
	case ee.Kind == schema.KindSlice || ee.Kind == schema.KindArray || ee.Kind == schema.KindSet || ee.Kind == schema.KindMap:
		fb.tagErr(sc, m, "a %s field cannot hold a list or a map directly (protobuf has no nested repeated or map); wrap the %v in a named struct", what, ee.GoType)
		return leaf{}, false
	case ee.Kind == schema.KindUnion:
		fb.tagErr(sc, m, "a %s field cannot hold a union (a oneof cannot be repeated); wrap it in a named struct", what)
		return leaf{}, false
	}
	l, ok := fb.leafOf(sc, m, ee, o, nested)
	if !ok {
		return l, false
	}
	if hadPtr && !l.isMessage() {
		fb.tagErr(sc, m, "the elements of a %s field cannot be pointers or Opt of a scalar (%v): a %s element has no presence; use the plain type", what, e.GoType, what)
		return l, false
	}
	return l, true
}

func (fb *fileBuilder) mapField(sc *scope, m member, name string, t *schema.Type, o *opts, finish func(*descriptorpb.FieldDescriptorProto) bool) bool {
	number := m.tag.Numbers[0]
	kt, _ := peel(t.Key)
	kl, ok := fb.leafOf(sc, m, kt, &opts{}, "")
	if !ok {
		return false
	}
	switch kl.typ {
	case tBool, tInt32, tInt64, tUint32, tUint64, tSint32, tSint64, tFixed32, tFixed64, tSfixed32, tSfixed64, tString:
	default:
		fb.tagErr(sc, m, "a map key must be an integer, bool or string type, not %v", t.Key.GoType)
		return false
	}
	entry := pascal(name) + "Entry"
	if sc.nested[entry] {
		fb.tagErr(sc, m, "the map entry message %s collides with another nested message of %s", entry, sc.full)
		return false
	}
	vl, ok := fb.elemLeaf(sc, m, t.Elem, o, pascal(name)+"Value", "map")
	if !ok {
		return false
	}
	sc.nested[entry] = true
	kf := fieldProto("key", 1, "key", kl, false)
	vf := fieldProto("value", 2, "value", vl, false)
	sc.desc.NestedType = append(sc.desc.NestedType, &descriptorpb.DescriptorProto{
		Name: ptr(entry), Field: []*descriptorpb.FieldDescriptorProto{kf, vf},
		Options: &descriptorpb.MessageOptions{MapEntry: ptr(true)},
	})
	return finish(fieldProto(name, number, jsonNameOf(m, name), leaf{typ: tMessage, name: "." + sc.full + "." + entry}, true))
}

func (fb *fileBuilder) unionField(sc *scope, m member, name string, t *schema.Type, o *opts) bool {
	nums := m.tag.Numbers
	if len(nums) != len(t.Members) {
		fb.tagErr(sc, m, "a union field needs one field number per member (%d), separated by |; the tag has %d", len(t.Members), len(nums))
		return false
	}
	oneof := m.tag.Oneof
	if oneof == "" {
		oneof = name
	}
	if sc.oneofs[oneof] {
		fb.tagErr(sc, m, "the oneof name %q is used twice (use the oneof= option)", oneof)
		return false
	}
	// Check the members first so that nothing is added for a bad union.
	type planned struct {
		name string
		leaf leaf
	}
	var plan []planned
	ok := true
	for i, mt := range t.Members {
		switch {
		case mt.Kind == schema.KindAny:
			fb.tagErr(sc, m, "a union member cannot be any (a oneof member has a concrete type)")
			ok = false
			continue
		case mt.Kind == schema.KindSlice && !isListValue(mt), mt.Kind == schema.KindArray, mt.Kind == schema.KindSet, mt.Kind == schema.KindMap && !isStructMap(mt):
			fb.tagErr(sc, m, "a oneof member cannot be repeated or a map (member %d is %v); wrap it in a named struct", i+1, mt.GoType)
			ok = false
			continue
		case mt.Kind == schema.KindStruct && mt.Name.Name == "":
			fb.tagErr(sc, m, "member %d of the union is an unnamed struct; give the struct a type name", i+1)
			ok = false
			continue
		}
		l, lok := fb.leafOf(sc, m, mt, o, "")
		if !lok {
			ok = false
			continue
		}
		plan = append(plan, planned{name: fb.memberName(mt, l), leaf: l})
	}
	if !ok {
		return false
	}
	idx := int32(len(sc.desc.OneofDecl))
	for i, p := range plan {
		f := fieldProto(p.name, nums[i], lowerCamel(p.name), p.leaf, false)
		f.OneofIndex = ptr(idx)
		if !fb.add(sc, m, f) {
			ok = false
		}
	}
	if !ok {
		return false
	}
	sc.oneofs[oneof] = true
	sc.desc.OneofDecl = append(sc.desc.OneofDecl, &descriptorpb.OneofDescriptorProto{Name: ptr(oneof)})
	return true
}

// memberName is the field name of a union member: the snake_case of the type name
// for a named type, else the protobuf type name and "_value".
func (fb *fileBuilder) memberName(mt *schema.Type, l leaf) string {
	if mt.Name.Name != "" && mt.Name.PkgPath != "" {
		n := goName(mt.Name)
		if mt.Kind == schema.KindStruct {
			if mn, ok := messageName(mt.GoType, mt.Name); ok {
				n = mn
			}
		}
		return reflectx.SnakeCase(n)
	}
	return strings.ToLower(strings.TrimPrefix(l.typ.String(), "TYPE_")) + "_value"
}

// leafOf maps a singular type. nested names the nested message of an unnamed
// struct.
func (fb *fileBuilder) leafOf(sc *scope, m member, t *schema.Type, o *opts, nested string) (leaf, bool) {
	bad := func(format string, args ...any) (leaf, bool) {
		fb.tagErr(sc, m, format, args...)
		return leaf{}, false
	}
	signed := func(bits64 bool) fdt {
		switch {
		case o.tag.Zigzag:
			o.zigzagUsed = true
			if bits64 {
				return tSint64
			}
			return tSint32
		case o.tag.Fixed:
			o.fixedUse = true
			if bits64 {
				return tSfixed64
			}
			return tSfixed32
		}
		if bits64 {
			return tInt64
		}
		return tInt32
	}
	unsigned := func(bits64 bool) fdt {
		if o.tag.Fixed {
			o.fixedUse = true
			if bits64 {
				return tFixed64
			}
			return tFixed32
		}
		if bits64 {
			return tUint64
		}
		return tUint32
	}
	switch t.Kind {
	case schema.KindBool:
		return leaf{typ: tBool}, true
	case schema.KindInt:
		switch t.GoType.Kind() {
		case reflect.Int, reflect.Int64:
			return leaf{typ: signed(true)}, true
		}
		return leaf{typ: signed(false)}, true
	case schema.KindUint:
		switch t.GoType.Kind() {
		case reflect.Uint, reflect.Uint64, reflect.Uintptr:
			if t.GoType.Kind() == reflect.Uintptr {
				return bad("uintptr is not supported")
			}
			return leaf{typ: unsigned(true)}, true
		}
		return leaf{typ: unsigned(false)}, true
	case schema.KindFloat:
		if t.GoType.Kind() == reflect.Float32 {
			return leaf{typ: tFloat}, true
		}
		return leaf{typ: tDouble}, true
	case schema.KindString, schema.KindUUID, schema.KindEmail, schema.KindIP, schema.KindPrefix, schema.KindURL,
		schema.KindText, schema.KindDate, schema.KindTimeOfDay, schema.KindWebURL:
		return leaf{typ: tString}, true
	case schema.KindBytes:
		return leaf{typ: tBytes}, true
	case schema.KindTime:
		return fb.wkt("google/protobuf/timestamp.proto", "Timestamp"), true
	case schema.KindDuration:
		return fb.wkt("google/protobuf/duration.proto", "Duration"), true
	case schema.KindAny:
		return fb.wkt("google/protobuf/struct.proto", "Value"), true
	case schema.KindMap:
		if isStructMap(t) {
			return fb.wkt("google/protobuf/struct.proto", "Struct"), true
		}
	case schema.KindSlice:
		if isListValue(t) {
			return fb.wkt("google/protobuf/struct.proto", "ListValue"), true
		}
	case schema.KindEnum:
		return fb.enumLeaf(sc, m, t)
	case schema.KindStruct:
		if t.Name.Name != "" {
			full := fb.modelMessage(t.GoType, "")
			return leaf{typ: tMessage, name: full}, full != ""
		}
		return fb.nestedMessage(sc, m, t, nested)
	}
	return bad("the type %v (%v) has no protobuf equivalent (see docs/design/grpc.md section 9.5.9)", t.GoType, t.Kind)
}

// nestedMessage makes a message nested in sc for an unnamed struct.
func (fb *fileBuilder) nestedMessage(sc *scope, m member, t *schema.Type, name string) (leaf, bool) {
	if name == "" || !isIdent(name) {
		fb.tagErr(sc, m, "an unnamed struct cannot be used here; give the struct a type name")
		return leaf{}, false
	}
	if sc.nested[name] {
		fb.tagErr(sc, m, "the nested message %s collides with another nested message of %s (use the name= option)", name, sc.full)
		return leaf{}, false
	}
	sc.nested[name] = true
	d := &descriptorpb.DescriptorProto{Name: ptr(name)}
	sc.desc.NestedType = append(sc.desc.NestedType, d)
	full := sc.full + "." + name
	if t.Config.Description != nil {
		fb.comment(full, *t.Config.Description)
	}
	fb.fill(newScope(d, full, t.GoType), fb.modelMembers(t))
	return leaf{typ: tMessage, name: "." + full}, true
}

// enumLeaf maps a schema.Enum type: an integer enum is a protobuf enum, a string
// enum is a string.
func (fb *fileBuilder) enumLeaf(sc *scope, m member, t *schema.Type) (leaf, bool) {
	switch t.Enum.Base {
	case schema.KindString:
		return leaf{typ: tString}, true
	case schema.KindInt, schema.KindUint:
	default:
		fb.tagErr(sc, m, "the enum %v has %v members; only integer and string enums have a protobuf equivalent", t.GoType, t.Enum.Base)
		return leaf{}, false
	}
	if full, ok := fb.enums[t.GoType]; ok {
		if full == "" {
			return leaf{}, false
		}
		return leaf{typ: tEnum, name: full}, true
	}
	name := goName(t.Name)
	if !isIdent(name) {
		fb.tagErr(sc, m, "cannot derive a protobuf enum name for %v", t.GoType)
		return leaf{}, false
	}
	fb.enums[t.GoType] = ""
	if !fb.claim(name, t.GoType.String()) {
		return leaf{}, false
	}
	prefix := upperSnake(name)
	ed := &descriptorpb.EnumDescriptorProto{Name: ptr(name)}
	seenNum := map[int32]string{}
	hasZero := false
	good := true
	for _, v := range t.Enum.Values {
		var n int64
		switch x := v.Value.(type) {
		case int64:
			n = x
		case uint64:
			if x > math.MaxInt32 {
				n = math.MaxInt64
			} else {
				n = int64(x)
			}
		}
		if n < math.MinInt32 || n > math.MaxInt32 {
			fb.tagErr(sc, m, "the enum %v has a member (%v) that does not fit in int32", t.GoType, v.Value)
			good = false
			continue
		}
		label := fmt.Sprint(n)
		if n < 0 {
			label = fmt.Sprint("NEG", -n)
		}
		if s, ok := stringerOf(v.Go); ok {
			if u := upperSnake(s); u != "" {
				label = u
			}
		}
		vn := prefix + "_" + label
		if prev, dup := seenNum[int32(n)]; dup {
			fb.tagErr(sc, m, "the enum %v has two members with the value %d (%s and %s); protobuf needs distinct numbers", t.GoType, n, prev, vn)
			good = false
			continue
		}
		seenNum[int32(n)] = vn
		if !fb.claim(vn, "the enum value "+vn+" of "+t.GoType.String()) {
			good = false
			continue
		}
		val := &descriptorpb.EnumValueDescriptorProto{Name: ptr(vn), Number: ptr(int32(n))}
		if n == 0 {
			hasZero = true
			ed.Value = append([]*descriptorpb.EnumValueDescriptorProto{val}, ed.Value...)
		} else {
			ed.Value = append(ed.Value, val)
		}
	}
	if !hasZero && good {
		fb.tagErr(sc, m, "the enum %v has no member with the value 0; proto3 requires one (add something like %sUnspecified = 0)", t.GoType, t.Name.Name)
		good = false
	}
	if !good {
		return leaf{}, false
	}
	fb.fd.EnumType = append(fb.fd.EnumType, ed)
	full := "." + fb.pkg + "." + name
	fb.enums[t.GoType] = full
	return leaf{typ: tEnum, name: full}, true
}

func stringerOf(v reflect.Value) (string, bool) {
	if !v.IsValid() || !v.CanInterface() {
		return "", false
	}
	if s, ok := v.Interface().(fmt.Stringer); ok {
		return s.String(), true
	}
	p := reflect.New(v.Type())
	p.Elem().Set(v)
	if s, ok := p.Interface().(fmt.Stringer); ok {
		return s.String(), true
	}
	return "", false
}
