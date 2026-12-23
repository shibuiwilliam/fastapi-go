package openapi

import (
	"fmt"
	"testing"
)

// benchDocument builds a document of the size of a mid-sized API: 100 paths
// with a typed operation each, 50 component schemas.
func benchDocument() *Document {
	paths := NewMap[any](100)
	for i := range 100 {
		op := &Operation{
			Tags:        []string{"items"},
			Summary:     "Read Item",
			OperationID: fmt.Sprintf("read_item_%d_items__item_id__get", i),
			Parameters: []*Parameter{{
				Name: "item_id", In: InPath,
				ParameterBase: ParameterBase{Required: Ptr(true), Schema: &Schema{Type: Type("integer"), Minimum: Ptr(1.0), Title: Ptr("Item Id")}},
			}},
			Responses: NewMap[any](2).
				Set("200", &Response{Description: "Successful Response", Content: NewMap[*MediaType](1).
					Set("application/json", &MediaType{Schema: &Schema{Ref: "#/components/schemas/Item"}})}).
				Set("422", &Response{Description: "Validation Error", Content: NewMap[*MediaType](1).
					Set("application/json", &MediaType{Schema: &Schema{Ref: "#/components/schemas/HTTPValidationError"}})}),
		}
		paths.Set(fmt.Sprintf("/items/%d/{item_id}", i), &PathItem{Get: op})
	}
	schemas := NewMap[*Schema](50)
	for i := range 50 {
		schemas.Set(fmt.Sprintf("Model%02d", i), &Schema{
			Type: Type("object"), Title: Ptr(fmt.Sprintf("Model%02d", i)),
			Properties: NewMap[*Schema](3).
				Set("name", &Schema{Type: Type("string"), MaxLength: Ptr(50), Title: Ptr("Name")}).
				Set("price", &Schema{Type: Type("number"), ExclusiveMinimum: Ptr(0.0), Title: Ptr("Price")}).
				Set("tags", &Schema{Type: Type("array"), Items: &Schema{Type: Type("string")}, Default: []any{}}),
			Required: []string{"name", "price"},
		})
	}
	return &Document{
		OpenAPI:    "3.1.0",
		Info:       &Info{Title: "Bench", Version: "1"},
		Paths:      paths,
		Components: &Components{Schemas: schemas},
	}
}

func BenchmarkDocumentAppendJSON(b *testing.B) {
	doc := benchDocument()
	buf, err := doc.AppendJSON(nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(buf)))
	for b.Loop() {
		buf, err = doc.AppendJSON(buf[:0])
		if err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDocumentUnmarshal(b *testing.B) {
	doc := benchDocument()
	data, err := doc.AppendJSON(nil)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		var d Document
		if err := d.UnmarshalJSON(data); err != nil {
			b.Fatal(err)
		}
	}
}
