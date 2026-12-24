package schema

import (
	"errors"
	"fmt"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// CompileField compiles one struct field into a *Field: the type node with the
// field's constraint tags applied, the external name, the source, whether it is
// required, and the documentation / default metadata. It is how a parameter
// compiler turns a single input field such as
//
//	ItemID int `path:"item_id" ge:"1"`
//
// into a derived type node (Field.Type, whose Base is the shared int node)
// without compiling the whole input struct as a model. The names and
// required-ness follow docs/design/api.md §4: the source tag name, else
// snake_case (kebab-case for header). A field with no source tag is analysed as
// a member of a body model. A param model (a struct under `query:""`,
// `header:""`, `cookie:""` or `form:""`) gets the node of CompileWith(struct,
// source) and its Required follows the tags.
//
// depends and security fields and injected types are not schema fields and are
// errors. The shared canonical nodes are never modified.
//
// Errors are *CompileError values whose GoType is the field's type.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func CompileField(sf reflect.StructField) (*Field, error) {
	fail := func(err error) (*Field, error) {
		return nil, &CompileError{GoType: sf.Type, Field: sf.Name, Err: err}
	}
	rf, err := reflectx.NewField(sf, reflectx.Options{})
	if err != nil {
		return fail(err)
	}
	src := rf.Source()
	if src == reflectx.SourceDepends || src == reflectx.SourceSecurity {
		return fail(fmt.Errorf("a %v field is not a schema field", src))
	}
	if k := reflectx.DefaultInject(sf.Type); k != reflectx.InjectNone {
		return fail(fmt.Errorf("the injected type %v is not a schema field", sf.Type))
	}
	var typ *Type
	if rf.IsModel {
		st := sf.Type
		if st.Kind() == reflect.Pointer {
			st = st.Elem()
		}
		typ, err = CompileWith(st, src)
	} else {
		// A discriminator tag replaces the marks of the union's members, so their
		// check is left to applyUnionTags below.
		ut := rf.Tags.Union
		typ, err = compileWith(sf.Type, SourceBody, ut.Discriminator == nil)
	}
	if err != nil {
		return nil, err
	}
	meta := rf.Tags.Meta
	if mode, isMode := bytesFormat(meta.Format); isMode && bytesLeaf(typ, map[*Type]bool{}) {
		typ = withBytesMode(typ, mode, mode, map[*Type]bool{})
		meta.Format = nil // the tag stood for the bytes mode: it is not a JSON Schema format
	}
	if cs := rf.Tags.Constraints; hasConstraints(&cs) {
		c := &compiler{}
		d := c.constrain(site{typ: sf.Type, field: sf.Name}, typ, &cs, 0)
		if err := errors.Join(c.errs...); err != nil {
			return nil, err
		}
		typ = d
	}
	if ut := unionTagsOf(&rf.Tags.Union); ut != nil {
		if ut.Discriminator != nil && *ut.Discriminator == "" {
			return fail(errors.New(`the discriminator mark (discriminator:"") belongs to the tag field of a member of a model, not to a parameter`))
		}
		c := &compiler{}
		d := c.applyUnionTags(site{typ: sf.Type, field: sf.Name}, typ, ut, 0)
		if err := errors.Join(c.errs...); err != nil {
			return nil, err
		}
		typ = d
	}
	return &Field{
		Name: rf.Alias, GoName: rf.GoName, Index: rf.Index, Type: typ,
		Required: rf.Required, Meta: meta, JSON: rf.Tags.JSON, Source: src,
	}, nil
}
