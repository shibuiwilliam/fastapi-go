package params

import (
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Read-only accessors for the OpenAPI generator (core/openapi*.go, P4-02). The
// generator needs what the binder compiled for a parameter (its type node, whether it
// is required, its metadata) without being able to change it.

// FileKind is the Go type of a file parameter, as the OpenAPI generator sees it.
type FileKind uint8

// File kinds.
const (
	// FileNone: not a file parameter.
	FileNone FileKind = iota
	// FileUpload is *UploadFile.
	FileUpload
	// FileUploads is []*UploadFile.
	FileUploads
	// FileBytes is []byte.
	FileBytes
	// FileBytesList is [][]byte.
	FileBytesList
)

// TypeNode returns the compiled type node of the parameter with its constraint tags
// applied (for a param model, the node of the model struct). It is nil for a file
// parameter of UploadFile type.
func (p *Param) TypeNode() *schema.Type { return p.typ }

// IsRequired reports whether the parameter is required (FastAPI:
// field_info.is_required()).
func (p *Param) IsRequired() bool { return p.required }

// Metadata returns the default, title, description, examples, format and
// deprecated / hidden flags of the parameter.
func (p *Param) Metadata() reflectx.Meta { return p.meta }

// GoFieldName returns the name of the Go field.
func (p *Param) GoFieldName() string { return p.goName }

// GoFieldType returns the declared Go type of the field.
func (p *Param) GoFieldType() reflect.Type { return p.goType }

// Parent returns the param model that this parameter is a member of, or nil.
func (p *Param) Parent() *Param { return p.parent }

// IsModel reports whether the parameter is a param model (a struct that stands for
// a group of query, header, cookie or form parameters).
func (p *Param) IsModel() bool { return p.Model != nil }

// ModelIsPointer reports whether a param model parameter is declared as a pointer
// (FastAPI: Model | None).
func (p *Param) ModelIsPointer() bool { return p.Model != nil && p.Model.ptr }

// Embeds reports the `embed` option of a body tag.
func (p *Param) Embeds() bool { return p.embed }

// InSchema reports whether the parameter is documented (FastAPI:
// include_in_schema).
func (p *Param) InSchema() bool { return p.inSchema() }

// FileKind returns the kind of a file parameter, FileNone for any other.
func (p *Param) FileKind() FileKind {
	switch p.file {
	case fileUpload:
		return FileUpload
	case fileUploads:
		return FileUploads
	case fileBytes:
		return FileBytes
	case fileBytesList:
		return FileBytesList
	}
	return FileNone
}

// IsModelUnion reports whether a param model is a union of models (a form field of type
// Union2[A, B] with an empty name; FastAPI: Form() on A | B).
func (p *Param) IsModelUnion() bool { return p.Model != nil && len(p.Model.branches) > 0 }

// ModelTypes returns the struct nodes of the models of a param model: the model itself,
// or each member of a union of models. It is nil for a parameter that is not a model.
func (p *Param) ModelTypes() []*schema.Type {
	switch {
	case p.Model == nil:
		return nil
	case len(p.Model.branches) == 0:
		return []*schema.Type{p.Model.typ}
	}
	out := make([]*schema.Type, len(p.Model.branches))
	for i, b := range p.Model.branches {
		out[i] = b.typ
	}
	return out
}
