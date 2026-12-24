package protogen

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// FieldInfo is one member of a message as the descriptor generator reads it:
// the Go field, its pb tag and its compiled schema field. The codec
// (grpcx/internal/wire) uses it to bind descriptor fields to Go fields by the
// numbers of the pb tag, with the same rules that Build used to make them.
type FieldInfo struct {
	// Field is the Go struct field.
	Field reflect.StructField
	// Tag is its parsed pb tag.
	Tag Tag
	// Schema is the compiled field (type with constraints, required, default).
	// It is nil for the pb:"*" field of an input struct.
	Schema *schema.Field
	// Index is the path for reflect's FieldByIndex from the struct (through
	// embedded structs).
	Index []int
}

// ModelFields lists the members of a message struct that st describes, in
// declaration order: the fields that have a pb number (not pb:"-"). A field
// without a tag, a tag that cannot be parsed or pb:"*" is an error (Build
// reports the same problems).
func ModelFields(st *schema.Type) ([]FieldInfo, error) {
	var out []FieldInfo
	var errs []error
	for _, f := range st.Fields {
		sf := st.GoType.FieldByIndex(f.Index)
		tag, err := ParseTag(st.GoType, sf)
		switch {
		case err != nil:
			errs = append(errs, err)
		case !tag.Present:
			errs = append(errs, &TagError{Type: st.GoType, Field: sf.Name, Msg: `the field has no pb tag; write pb:"N" (the field number) or pb:"-" to leave it out of the message`})
		case tag.Skip:
		case tag.Star:
			errs = append(errs, &TagError{Type: st.GoType, Field: sf.Name, Tag: "*", Msg: `pb:"*" is for the In struct of a method, not for a field of a message`})
		default:
			out = append(out, FieldInfo{Field: sf, Tag: tag, Schema: f, Index: f.Index})
		}
	}
	if len(errs) > 0 {
		return nil, joinErrors(errs)
	}
	return out, nil
}

// InputFields lists the pb fields of an In struct (the request message of a
// unary or server-streaming method) in declaration order, looking inside
// untagged embedded structs, and the pb:"*" field when there is one (then it is
// the only one).
func InputFields(in reflect.Type) (fields []FieldInfo, star *FieldInfo, err error) {
	var errs []error
	walkInput(in, nil, func(sf reflect.StructField, tag Tag, idx []int, werr error) {
		switch {
		case werr != nil:
			errs = append(errs, werr)
		case tag.Skip:
		case tag.Star:
			star = &FieldInfo{Field: sf, Tag: tag, Index: idx}
		default:
			f, cerr := schema.CompileField(sf)
			if cerr != nil {
				errs = append(errs, cerr)
				return
			}
			f.Index = idx
			fields = append(fields, FieldInfo{Field: sf, Tag: tag, Schema: f, Index: idx})
		}
	})
	if len(errs) > 0 {
		return nil, nil, joinErrors(errs)
	}
	if star != nil && len(fields) > 0 {
		return nil, nil, &TagError{Type: in, Field: star.Field.Name, Tag: "*", Msg: `pb:"*" makes the field's type the request message; it cannot be combined with other pb fields`}
	}
	return fields, star, nil
}
