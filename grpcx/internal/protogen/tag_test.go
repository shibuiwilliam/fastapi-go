package protogen

import (
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

func fieldOf(tag string) reflect.StructField {
	return reflect.StructField{Name: "F", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(tag)}
}

func TestParseTag(t *testing.T) {
	cases := []struct {
		tag  string
		want Tag
	}{
		{``, Tag{}},
		{`pb:"1"`, Tag{Present: true, Numbers: []int32{1}}},
		{`pb:"536870911"`, Tag{Present: true, Numbers: []int32{536870911}}},
		{`pb:"18999"`, Tag{Present: true, Numbers: []int32{18999}}},
		{`pb:"20000"`, Tag{Present: true, Numbers: []int32{20000}}},
		{`pb:"7|8"`, Tag{Present: true, Numbers: []int32{7, 8}}},
		{`pb:"3,name=item_id"`, Tag{Present: true, Numbers: []int32{3}, Name: "item_id"}},
		{`pb:"3,zigzag"`, Tag{Present: true, Numbers: []int32{3}, Zigzag: true}},
		{`pb:"3,fixed"`, Tag{Present: true, Numbers: []int32{3}, Fixed: true}},
		{`pb:"3,wrapper"`, Tag{Present: true, Numbers: []int32{3}, Wrapper: true}},
		{`pb:"3|4,oneof=pet,zigzag,name=x"`, Tag{Present: true, Numbers: []int32{3, 4}, Oneof: "pet", Zigzag: true, Name: "x"}},
		{`pb:"*"`, Tag{Present: true, Star: true}},
		{`pb:"-"`, Tag{Present: true, Skip: true}},
		{`pb:" 5 , zigzag "`, Tag{Present: true, Numbers: []int32{5}, Zigzag: true}},
	}
	for _, c := range cases {
		got, err := ParseTag(reflect.TypeFor[struct{}](), fieldOf(c.tag))
		if err != nil {
			t.Errorf("%s: %v", c.tag, err)
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s = %+v, want %+v", c.tag, got, c.want)
		}
	}
}

func TestParseTagErrors(t *testing.T) {
	cases := map[string]string{
		`pb:""`:                "empty",
		`pb:"x"`:               "number",
		`pb:"0"`:               "range",
		`pb:"-3"`:              "range",
		`pb:"536870912"`:       "range",
		`pb:"19000"`:           "reserved",
		`pb:"19500"`:           "reserved",
		`pb:"19999"`:           "reserved",
		`pb:"1.5"`:             "number",
		`pb:"1||2"`:            "number",
		`pb:"1|"`:              "number",
		`pb:"1,"`:              "option",
		`pb:"1,bogus"`:         "bogus",
		`pb:"1,name="`:         "name",
		`pb:"1,name=9x"`:       "identifier",
		`pb:"1,name=a-b"`:      "identifier",
		`pb:"1,oneof=9"`:       "identifier",
		`pb:"1,zigzag=1"`:      "zigzag",
		`pb:"-,zigzag"`:        "option",
		`pb:"*,name=x"`:        "option",
		`pb:"1,zigzag,zigzag"`: "twice",
		`pb:"1,name=a,name=b"`: "twice",
		`pb:"1|1"`:             "duplicate",
		`pb:"1,zigzag,fixed"`:  "zigzag",
	}
	for tag, want := range cases {
		_, err := ParseTag(reflect.TypeFor[struct{}](), fieldOf(tag))
		if err == nil {
			t.Errorf("%s: no error", tag)
			continue
		}
		var te *TagError
		if !errors.As(err, &te) || !te.Syntax {
			t.Errorf("%s: error %v is not a syntax *TagError", tag, err)
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %q does not mention %q", tag, err, want)
		}
	}
}

type syntaxOK struct {
	A int64                   `pb:"1"`
	B []Inner                 `pb:"2"`
	C schema.Union2[Cat, Dog] `pb:"3|4"`
	D map[string]Page[Inner]  `pb:"5"`
}

type syntaxBadNumber struct {
	Inner Inner `pb:"1"`
}

type syntaxBadDeep struct {
	Items []syntaxBadLeaf `pb:"1"`
}

type syntaxBadLeaf struct {
	V int `pb:"19001"`
}

type syntaxBadUnionCount struct {
	Pet schema.Union2[Cat, Dog] `pb:"1"`
}

type syntaxBadUnionNested struct {
	X *syntaxBadUnionCount `pb:"1"`
}

type syntaxNotUnion struct {
	A int `pb:"1|2"`
}

func TestCheckModelSyntax(t *testing.T) {
	for _, ok := range []reflect.Type{reflect.TypeFor[syntaxOK](), reflect.TypeFor[syntaxBadNumber](), reflect.TypeFor[Kitchen](), reflect.TypeFor[Tree]()} {
		if err := CheckModel(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for ty, want := range map[reflect.Type]string{
		reflect.TypeFor[syntaxBadDeep]():        "reserved",
		reflect.TypeFor[syntaxBadUnionCount]():  "member",
		reflect.TypeFor[syntaxBadUnionNested](): "member",
		reflect.TypeFor[syntaxNotUnion]():       "union",
	} {
		err := CheckModel(ty)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v, want %q", ty, err, want)
		}
		var te *TagError
		if err != nil && !errors.As(err, &te) {
			t.Errorf("%v: not a *TagError", ty)
		}
	}
}

func TestCheckInputSyntax(t *testing.T) {
	if err := CheckInput(reflect.TypeFor[GetItemIn]()); err != nil {
		t.Error(err)
	}
	type bad struct {
		ID int64 `path:"id" pb:"0"`
	}
	if err := CheckInput(reflect.TypeFor[bad]()); err == nil {
		t.Error("a bad number in an input struct was accepted")
	}
	type badNested struct {
		Body syntaxBadLeaf `pb:"1"`
	}
	if err := CheckInput(reflect.TypeFor[badNested]()); err == nil {
		t.Error("a bad number reached through an input field was accepted")
	}
}

func FuzzParseTag(f *testing.F) {
	for _, s := range []string{"1", "7|8", "3,zigzag", "-", "*", "1,name=x,oneof=y", "", ",", "1,,", "0", "19000", "1|", "|", "name=x", "1,name==", "99999999999999999999"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		sf := reflect.StructField{Name: "F", Type: reflect.TypeFor[int](), Tag: reflect.StructTag(`pb:` + strconv.Quote(raw))}
		tag, err := ParseTag(reflect.TypeFor[struct{}](), sf)
		if err != nil {
			var te *TagError
			if !errors.As(err, &te) || !te.Syntax {
				t.Fatalf("%q: %v is not a syntax *TagError", raw, err)
			}
			return
		}
		if !tag.Present {
			t.Fatalf("%q: not present", raw)
		}
		seen := map[int32]bool{}
		for _, n := range tag.Numbers {
			if n < 1 || n > MaxFieldNumber || (n >= 19000 && n <= 19999) || seen[n] {
				t.Fatalf("%q: bad number %d accepted", raw, n)
			}
			seen[n] = true
		}
		if (tag.Skip && tag.Star) || (tag.Skip || tag.Star) == (len(tag.Numbers) > 0) {
			t.Fatalf("%q: inconsistent %+v", raw, tag)
		}
	})
}
