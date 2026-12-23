package reflectx

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseFieldTagsItems(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		tag     string
		check   func(t *testing.T, ft FieldTags)
		wantErr string
	}{
		{name: "number bounds", tag: `items_gt:"0" items_le:"10.5"`, check: func(t *testing.T, ft FieldTags) {
			it := ft.Constraints.Items
			if it == nil || it.Gt == nil || it.Gt.Int != 0 || !it.Gt.IsInt || it.Le == nil || it.Le.Float != 10.5 {
				t.Fatalf("Items = %+v", it)
			}
			if ft.Constraints.Gt != nil || ft.Constraints.Le != nil {
				t.Errorf("the list's own constraints were set: %+v", ft.Constraints)
			}
		}},
		{name: "ge lt multiple_of", tag: `items_ge:"1" items_lt:"5" items_multiple_of:"2"`, check: func(t *testing.T, ft FieldTags) {
			it := ft.Constraints.Items
			if it == nil || it.Ge == nil || it.Lt == nil || it.MultipleOf == nil || it.MultipleOf.Int != 2 {
				t.Fatalf("Items = %+v", it)
			}
		}},
		{name: "lengths and pattern", tag: `items_min_length:"3" items_max_length:"8" items_pattern:"^[a-z]+$"`, check: func(t *testing.T, ft FieldTags) {
			it := ft.Constraints.Items
			if it == nil || *it.MinLength != 3 || *it.MaxLength != 8 || *it.Pattern != "^[a-z]+$" {
				t.Fatalf("Items = %+v", it)
			}
		}},
		{name: "enum", tag: `items_enum:"a,b\\,c"`, check: func(t *testing.T, ft FieldTags) {
			it := ft.Constraints.Items
			if it == nil || !reflect.DeepEqual(it.Enum, []string{"a", "b,c"}) {
				t.Fatalf("Items = %+v", it)
			}
		}},
		{name: "own and items", tag: `min_length:"1" max_length:"3" items_ge:"1"`, check: func(t *testing.T, ft FieldTags) {
			c := ft.Constraints
			if *c.MinLength != 1 || *c.MaxLength != 3 || c.Items == nil || c.Items.Ge == nil || c.Items.MinLength != nil {
				t.Fatalf("constraints = %+v", c)
			}
			if ft.FirstConstraintTag != "min_length" {
				t.Errorf("FirstConstraintTag = %q", ft.FirstConstraintTag)
			}
		}},
		{name: "only items", tag: `items_ge:"1"`, check: func(t *testing.T, ft FieldTags) {
			if ft.FirstConstraintTag != "items_ge" {
				t.Errorf("FirstConstraintTag = %q, want items_ge", ft.FirstConstraintTag)
			}
		}},
		{name: "no items", tag: `ge:"1"`, check: func(t *testing.T, ft FieldTags) {
			if ft.Constraints.Items != nil {
				t.Errorf("Items = %+v, want nil", ft.Constraints.Items)
			}
		}},
		{name: "with a source tag", tag: `query:"q" items_gt:"0"`, check: func(t *testing.T, ft FieldTags) {
			if ft.Source.Source != SourceQuery || ft.Constraints.Items == nil {
				t.Fatalf("ft = %+v", ft)
			}
		}},
		{name: "two levels", tag: `items_items_gt:"0"`, wantErr: "one level"},
		{name: "two levels with another", tag: `items_ge:"1" items_items_min_length:"2"`, wantErr: "one level"},
		{name: "unknown item key", tag: `items_format:"x"`, wantErr: "items_format"},
		{name: "default is not an item key", tag: `items_default:"1"`, wantErr: "items_default"},
		{name: "discriminator is not an item key", tag: `items_discriminator:"kind"`, wantErr: "items_discriminator"},
		{name: "bad number", tag: `items_gt:"x"`, wantErr: "items_gt"},
		{name: "bad length", tag: `items_min_length:"-1"`, wantErr: "items_min_length"},
		{name: "bad multiple_of", tag: `items_multiple_of:"0"`, wantErr: "items_multiple_of"},
		{name: "bad pattern", tag: `items_pattern:"("`, wantErr: "items_pattern"},
		{name: "empty enum", tag: `items_enum:""`, wantErr: "items_enum"},
		{name: "item_ typo", tag: `item_gt:"0"`, wantErr: `"items_gt"`},
		{name: "items without suffix", tag: `items:"0"`, wantErr: "items"},
		{name: "on a depends field", tag: `depends:"" items_gt:"0"`, wantErr: "items_gt"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ft, err := ParseFieldTags(c.tag)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("ParseFieldTags(%q) error = %v, want containing %q", c.tag, err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseFieldTags(%q): %v", c.tag, err)
			}
			c.check(t, ft)
		})
	}
}
