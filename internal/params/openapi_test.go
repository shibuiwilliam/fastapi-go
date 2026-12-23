package params

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

type oaModel struct {
	A string `json:"a"`
}

// The accessors that the OpenAPI generator reads (openapi.go).
func TestOpenAPIAccessors(t *testing.T) {
	t.Parallel()
	d := dependantOfT[struct {
		Q  string                     `query:"q" title:"T"`
		M  *oaModel                   `query:""`
		F  *datastructures.UploadFile `file:"f"`
		FB [][]byte                   `file:"fb,optional"`
	}](t)
	e := dependantOfT[struct {
		Body oaModel `body:",embed"`
	}](t)

	q := d.Query[0]
	if !q.IsRequired() || q.TypeNode() == nil || q.GoFieldName() != "Q" || q.Parent() != nil || q.IsModel() || !q.InSchema() {
		t.Errorf("plain query: %+v", q)
	}
	if m := q.Metadata(); m.Title == nil || *m.Title != "T" {
		t.Errorf("metadata: %+v", m)
	}
	model := d.Query[1]
	if !model.IsModel() || !model.ModelIsPointer() || model.IsRequired() {
		t.Errorf("param model: model=%v ptr=%v required=%v", model.IsModel(), model.ModelIsPointer(), model.IsRequired())
	}
	flat := d.Flat().Query
	if len(flat) != 2 || flat[1].Parent() != model {
		t.Errorf("a member must point at its model: %+v", flat)
	}
	f, fb := d.Body[0], d.Body[1]
	if f.FileKind() != FileUpload || fb.FileKind() != FileBytesList || f.TypeNode() != nil || !f.IsRequired() || fb.IsRequired() {
		t.Errorf("files: %v %v", f.FileKind(), fb.FileKind())
	}
	if body := e.Body[0]; !body.Embeds() || body.FileKind() != FileNone {
		t.Errorf("embedded body: %+v", body)
	}
}
