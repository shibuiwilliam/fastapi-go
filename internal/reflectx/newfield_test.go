package reflectx

import (
	"reflect"
	"testing"
)

func TestNewField(t *testing.T) {
	t.Parallel()
	type in struct {
		ItemID int     `path:"item_id" ge:"1"`
		Q      *string `query:"q" max_length:"50"`
		XToken string  `header:""`
		Member string  `json:"member_name" min_length:"1"`
		Bad    int     `path:"x" default:"1"`
	}
	typ := reflect.TypeFor[in]()
	field := func(name string) reflect.StructField {
		sf, _ := typ.FieldByName(name)
		return sf
	}
	f, err := NewField(field("ItemID"), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if f.Alias != "item_id" || !f.Required || f.Source() != SourcePath || f.Tags.Constraints.Ge == nil || !reflect.DeepEqual(f.Index, []int{0}) {
		t.Errorf("ItemID = %+v", f)
	}
	f, err = NewField(field("Q"), testOpts)
	if err != nil || f.Alias != "q" || f.Required || !f.Ptr {
		t.Errorf("Q = %+v, %v", f, err)
	}
	f, err = NewField(field("XToken"), testOpts)
	if err != nil || f.Alias != "x-token" {
		t.Errorf("XToken = %+v, %v", f, err)
	}
	f, err = NewField(field("Member"), testOpts)
	if err != nil || f.Alias != "member_name" || f.Source() != SourceNone || !f.Required {
		t.Errorf("Member = %+v, %v", f, err)
	}
	if _, err := NewField(field("Bad"), testOpts); err == nil {
		t.Error("a path field with a default must be an error")
	}
}
