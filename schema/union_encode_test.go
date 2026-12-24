package schema

import (
	"errors"
	"testing"
)

type ueItem struct {
	Name string  `json:"name"`
	Tag  *string `json:"tag"`
	Qty  int     `json:"qty"`
}

type ueBox struct {
	Content Union2[ueItem, []ueItem] `json:"content"`
	Note    *Union2[int, string]     `json:"note"`
}

func ueBoxOf(items ...ueItem) ueBox {
	var b ueBox
	if len(items) == 1 {
		b.Content.Set1(items[0])
	} else {
		b.Content.Set2(items)
	}
	return b
}

// A union is not a level of the value: include, exclude and exclude_none reach the
// members through it.
func TestUnionEncodeOptionsPassThrough(t *testing.T) {
	t.Parallel()
	one := ueBoxOf(ueItem{Name: "a", Qty: 1})
	many := ueBoxOf(ueItem{Name: "a", Qty: 1}, ueItem{Name: "b", Qty: 2})
	cases := []struct {
		name string
		v    any
		opts []DumpOption
		want string
	}{
		{"plain", one, nil, `{"content":{"name":"a","tag":null,"qty":1},"note":null}`},
		{"exclude_none", one, []DumpOption{ExcludeNone(true)}, `{"content":{"name":"a","qty":1}}`},
		{"exclude through the union", one, []DumpOption{Exclude("content.qty")}, `{"content":{"name":"a","tag":null},"note":null}`},
		{"exclude in a list member", many, []DumpOption{Exclude("content.*.tag", "note")}, `{"content":[{"name":"a","qty":1},{"name":"b","qty":2}]}`},
		{"include through the union", many, []DumpOption{Include("content.0.name")}, `{"content":[{"name":"a"}]}`},
	}
	for _, c := range cases {
		got, err := AppendJSON(nil, c.v, c.opts...)
		if err != nil || string(got) != c.want {
			t.Errorf("%s:\n got %s (%v)\nwant %s", c.name, got, err, c.want)
		}
	}
}

func TestUnionEncodeEncoderAndAny(t *testing.T) {
	t.Parallel()
	enc, err := NewEncoder[Union2[int, ueItem]]()
	if err != nil {
		t.Fatal(err)
	}
	var u Union2[int, ueItem]
	u.Set2(ueItem{Name: "n"})
	got, err := enc.Dump(u)
	if err != nil || string(got) != `{"name":"n","tag":null,"qty":0}` {
		t.Errorf("Encoder = %s, %v", got, err)
	}
	// an any member holding a union: the dynamic encoder picks the union's encoder
	b, err := AppendJSON(nil, map[string]any{"k": u})
	if err != nil || string(b) != `{"k":{"name":"n","tag":null,"qty":0}}` {
		t.Errorf("any holding a union = %s, %v", b, err)
	}
	if _, err := enc.Dump(Union2[int, ueItem]{}); !errors.Is(err, errEmptyUnion) {
		t.Errorf("empty union through an Encoder: %v", err)
	}
}

// exclude_defaults compares a union member with its default, decoded by the
// field's own union decoder: with a discriminator tag the default `{"pet_type":...}`
// picks the member by the tag.
func TestUnionEncodeExcludeDefaults(t *testing.T) {
	t.Parallel()
	type pets struct {
		Pet Union2[ugCat, ugDog] `json:"pet" discriminator:"pet_type" default:"{\"pet_type\":\"cat\",\"meows\":1}"`
		N   int                  `json:"n"`
	}
	var def, other pets
	def.Pet.Set1(ugCat{PetType: "cat", Meows: 1})
	other.Pet.Set2(ugDog{PetType: "dog", Barks: 2})
	got, err := AppendJSON(nil, def, ExcludeDefaults(true))
	if err != nil || string(got) != `{"n":0}` {
		t.Errorf("the default member is %s, %v", got, err)
	}
	got, err = AppendJSON(nil, other, ExcludeDefaults(true))
	if err != nil || string(got) != `{"pet":{"pet_type":"dog","barks":2.0},"n":0}` {
		t.Errorf("another member is %s, %v", got, err)
	}
}
