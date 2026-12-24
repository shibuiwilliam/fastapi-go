package grpcx

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"google.golang.org/grpc/metadata"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The metadata tag (docs/design/grpc.md §9.4): a field of an In struct that is read from the
// metadata of the call. It is bound by grpcx itself, before the dependencies run, with the
// rules of a header parameter (api.md §4.2: required unless it has a default or is a pointer;
// the constraint tags apply; the errors are those of pydantic) and the location
// ("metadata", key).

// mdKeyRE is a legal key of the metadata tag: what grpc-go accepts in a key, in lower case.
var mdKeyRE = regexp.MustCompile(`^[0-9a-z_.-]+$`)

// mdField is one field that is read from the metadata.
type mdField struct {
	goName   string
	key      string
	index    []int
	typ      *schema.Type
	list     bool // []T other than []byte: all the values
	required bool
	def      *string // the text of the default tag
	loc      schema.Loc
}

// mdPlan is the compiled metadata fields of one In struct.
type mdPlan struct{ fields []mdField }

// compileMetadata finds the fields with a metadata tag in the In struct (looking inside the
// embedded structs that have no tag, as the parameter compiler does) and checks them. It
// returns nil when there are none. Every problem is returned (errors.Join), for Build.
func compileMetadata(in reflect.Type) (*mdPlan, error) {
	for in.Kind() == reflect.Pointer {
		in = in.Elem()
	}
	if in.Kind() != reflect.Struct {
		return nil, nil
	}
	var p mdPlan
	var errs []error
	seen := map[string]string{}
	var walk func(t reflect.Type, prefix []int, visiting map[reflect.Type]bool)
	walk = func(t reflect.Type, prefix []int, visiting map[reflect.Type]bool) {
		if visiting[t] {
			return
		}
		visiting[t] = true
		defer delete(visiting, t)
		for i := range t.NumField() {
			sf := t.Field(i)
			idx := append(append([]int(nil), prefix...), i)
			key, ok := sf.Tag.Lookup("metadata")
			if !ok {
				if sf.Anonymous && sf.Tag == "" {
					et := sf.Type
					if et.Kind() == reflect.Pointer {
						et = et.Elem()
					}
					if et.Kind() == reflect.Struct && (sf.IsExported() || sf.Type.Kind() != reflect.Pointer) {
						walk(et, idx, visiting)
					}
				}
				continue
			}
			f, err := compileMetadataField(in, sf, key, idx)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if prev, dup := seen[f.key]; dup {
				errs = append(errs, fmt.Errorf("%v.%s: metadata key %q is already read by field %s", in, sf.Name, f.key, prev))
				continue
			}
			seen[f.key] = sf.Name
			p.fields = append(p.fields, f)
		}
	}
	walk(in, nil, map[reflect.Type]bool{})
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if len(p.fields) == 0 {
		return nil, nil
	}
	return &p, nil
}

func compileMetadataField(in reflect.Type, sf reflect.StructField, key string, idx []int) (mdField, error) {
	where := fmt.Sprintf("%v.%s (metadata:%q)", in, sf.Name, key)
	fail := func(format string, args ...any) (mdField, error) {
		return mdField{}, fmt.Errorf("%s: %s", where, fmt.Sprintf(format, args...))
	}
	if !sf.IsExported() {
		return fail("a metadata field must be exported")
	}
	if key == "" {
		return fail("the metadata tag needs the key of the metadata to read")
	}
	if key != ":authority" {
		if !mdKeyRE.MatchString(key) {
			return fail("the key must be lower case ASCII letters, digits, '-', '_' and '.' (or :authority)")
		}
		if strings.HasPrefix(key, "grpc-") {
			return fail("keys that start with \"grpc-\" are reserved by gRPC")
		}
	}
	if v, has := sf.Tag.Lookup("pb"); has && v != "-" {
		return fail("a field is either part of the request message (pb) or read from the metadata, not both")
	}
	ft, err := reflectx.ParseFieldTags(string(sf.Tag))
	if err != nil {
		return fail("%v", err)
	}
	if src := ft.Source.Source; src != reflectx.SourceNone {
		return fail("the metadata tag cannot be combined with a %s tag (use header to read the same value in REST and gRPC)", src)
	}
	if reflectx.DefaultInject(sf.Type) != reflectx.InjectNone {
		return fail("the injected type %v cannot be read from the metadata", sf.Type)
	}
	et := sf.Type
	for et.Kind() == reflect.Pointer {
		et = et.Elem()
	}
	switch et.Kind() {
	case reflect.Map, reflect.Interface, reflect.Chan, reflect.Func:
		return fail("the type %v cannot be read from the metadata (use a string, a number, a slice of them or []byte)", sf.Type)
	}
	f, err := schema.CompileField(sf)
	if err != nil {
		return fail("%v", err)
	}
	var def *string
	if f.Meta.Default != nil {
		def = f.Meta.Default
	}
	return mdField{
		goName:   sf.Name,
		key:      key,
		index:    idx,
		typ:      f.Type,
		list:     f.Type.Kind == schema.KindSlice || f.Type.Kind == schema.KindArray,
		required: f.Required,
		def:      def,
		loc:      schema.Loc{"metadata", key},
	}, nil
}

// bind reads the metadata of the call into the fields of in (a pointer to the In struct) and
// returns the validation errors, in field order.
func (p *mdPlan) bind(ctx context.Context, in reflect.Value) []schema.ErrorDetail {
	md, _ := metadata.FromIncomingContext(ctx)
	root := in.Elem()
	var errs []schema.ErrorDetail
	for i := range p.fields {
		f := &p.fields[i]
		dst, ok := (&reflectx.Field{Index: f.index}).Value(root, true)
		if !ok {
			continue
		}
		vals := md.Get(f.key)
		if len(vals) == 0 {
			switch {
			case f.def != nil:
				if *f.def != "null" {
					_ = f.typ.SetFromStringUnchecked(dst, *f.def)
				}
			case f.required:
				errs = append(errs, schema.ErrorDetail{Type: "missing", Loc: f.loc, Msg: "Field required"})
			}
			continue
		}
		if f.list {
			for _, e := range f.typ.SetFromStrings(dst, vals) {
				e.Loc = append(append(schema.Loc(nil), f.loc...), e.Loc...)
				errs = append(errs, e)
			}
			continue
		}
		if e := f.typ.SetFromString(dst, vals[0]); e != nil {
			e.Loc = f.loc
			errs = append(errs, *e)
		}
	}
	return errs
}
