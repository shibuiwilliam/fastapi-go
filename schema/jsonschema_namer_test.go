package schema

import (
	"slices"
	"strings"
	"testing"
)

// The expectations in this file are the measurements of docs/design/schema-naming.md
// appendix A.4 (pydantic 2.14.4) and the corrections F1 to F3 of section 7.

// Page[Optional[int]], Page[set[int]], Page[date], Page[time]: the type arguments
// are spelled the way pydantic's display_as_type spells them (F1).
func TestNamerTypeArgumentDisplay(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		typ        *Type
		key, title string
	}{
		{"Opt", compileT[JsPage[Opt[int]]](t), "JsPage_Union_int__NoneType__", "JsPage[Union[int, NoneType]]"},
		{"Set", compileT[JsPage[Set[int]]](t), "JsPage_set_int__", "JsPage[set[int]]"},
		{"Date", compileT[JsPage[Date]](t), "JsPage_date_", "JsPage[date]"},
		{"TimeOfDay", compileT[JsPage[TimeOfDay]](t), "JsPage_time_", "JsPage[time]"},
		{"Email", compileT[JsPage[Email]](t), "JsPage_EmailStr_", "JsPage[EmailStr]"},
		{"HTTPURL", compileT[JsPage[HTTPURL]](t), "JsPage_HttpUrl_", "JsPage[HttpUrl]"},
		{"AnyURL", compileT[JsPage[AnyURL]](t), "JsPage_AnyUrl_", "JsPage[AnyUrl]"},
		{"tuple", compileT[JsPage[[20]int]](t), "JsPage_tuple_int__________", "JsPage[tuple[int, ...]]"},
		// Optional[Optional[int]] is Optional[int]: one NoneType
		{"ptr ptr", compileT[JsPage[**int]](t), "JsPage_Union_int__NoneType__", "JsPage[Union[int, NoneType]]"},
		{"ptr Opt", compileT[JsPage[*Opt[int]]](t), "JsPage_Union_int__NoneType__", "JsPage[Union[int, NoneType]]"},
		{"Opt ptr", compileT[JsPage[Opt[*int]]](t), "JsPage_Union_int__NoneType__", "JsPage[Union[int, NoneType]]"},
		// Optional[Union[int, str]] is Union[int, str, NoneType]
		{"Opt union", compileT[JsPage[Opt[Union2[int, string]]]](t), "JsPage_Union_int__str__NoneType__", "JsPage[Union[int, str, NoneType]]"},
		{"ptr union", compileT[JsPage[*Union2[int, string]]](t), "JsPage_Union_int__str__NoneType__", "JsPage[Union[int, str, NoneType]]"},
		{"list Opt", compileT[JsPage[[]Opt[Date]]](t), "JsPage_list_Union_date__NoneType___", "JsPage[list[Union[date, NoneType]]]"},
		{"dict Set", compileT[JsPage[map[string]Set[string]]](t), "JsPage_dict_str__set_str___", "JsPage[dict[str, set[str]]]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r := nmOne(t, tt.typ)
			if r.refs[0] != tt.key {
				t.Fatalf("key = %q, want %q (definitions %v)", r.refs[0], tt.key, r.keys)
			}
			if got := r.titles[tt.key]; got != tt.title {
				t.Errorf("title = %q, want %q", got, tt.title)
			}
		})
	}
}

// F2: a type declared in a function reaches the name with reflect's "·N" suffix; the
// title and the short name drop it, the qualified name keeps it (it tells types apart).
func TestNamerLocalTypeArgument(t *testing.T) {
	t.Parallel()
	type Local struct{ A int }
	typ := compileT[JsPage[Local]](t)
	var n DefaultNamer
	if got, want := n.Title(typ), "JsPage[Local]"; got != want {
		t.Errorf("Title = %q, want %q", got, want)
	}
	if got, want := n.ShortName(typ), "JsPage[Local]"; got != want {
		t.Errorf("ShortName = %q, want %q", got, want)
	}
	if q := n.QualifiedName(typ); !strings.Contains(q, "Local·") {
		t.Errorf("QualifiedName = %q, want the reflect suffix kept", q)
	}
	if strings.Contains(n.Title(typ), "·") || strings.Contains(n.ShortName(typ), "·") {
		t.Errorf("the suffix leaked into the title or the short name")
	}
	// nested in other arguments
	nested := compileT[JsPage[[]*Local]](t)
	if got, want := n.Title(nested), "JsPage[list[Union[Local, NoneType]]]"; got != want {
		t.Errorf("nested Title = %q, want %q", got, want)
	}
	r := nmOne(t, typ)
	if r.refs[0] != "JsPage_Local_" {
		t.Errorf("key = %q, want JsPage_Local_", r.refs[0])
	}
	if got := r.titles["JsPage_Local_"]; got != "JsPage[Local]" {
		t.Errorf("title = %q", got)
	}
}

// F3: an unnamed struct as a type argument is "struct" in the title and the short
// name and the literal in the qualified name; a tag that has brackets or commas in it
// must not upset the split of the arguments.
func TestNamerTypeLiteralArgument(t *testing.T) {
	t.Parallel()
	var n DefaultNamer
	t.Run("plain", func(t *testing.T) {
		t.Parallel()
		typ := compileT[JsPage[struct {
			A int `json:"a"`
		}]](t)
		if got, want := n.Title(typ), "JsPage[struct]"; got != want {
			t.Errorf("Title = %q, want %q", got, want)
		}
		if got, want := n.ShortName(typ), "JsPage[struct]"; got != want {
			t.Errorf("ShortName = %q, want %q", got, want)
		}
		if q := n.QualifiedName(typ); !strings.HasPrefix(q, schemaTestPkg+".JsPage[struct {") {
			t.Errorf("QualifiedName = %q, want the literal kept", q)
		}
		if r := nmOne(t, typ); r.refs[0] != "JsPage_struct_" {
			t.Errorf("key = %q, want JsPage_struct_", r.refs[0])
		}
	})
	t.Run("unbalanced tag", func(t *testing.T) {
		t.Parallel()
		typ := compileT[JsPair[struct {
			A int `description:"a,(,{"`
		}, int]](t)
		if got, want := n.Title(typ), "JsPair[struct, int]"; got != want {
			t.Errorf("Title = %q, want %q", got, want)
		}
		if got, want := n.ShortName(typ), "JsPair[struct,int]"; got != want {
			t.Errorf("ShortName = %q, want %q", got, want)
		}
		if q := n.QualifiedName(typ); strings.HasPrefix(q, "JsPair[struct {") || !strings.HasSuffix(q, ",int]") {
			t.Errorf("QualifiedName = %q: the arguments were not split", q)
		}
	})
	t.Run("in a container", func(t *testing.T) {
		t.Parallel()
		typ := compileT[JsPage[[]struct{ A int }]](t)
		if got, want := n.Title(typ), "JsPage[list[struct]]"; got != want {
			t.Errorf("Title = %q, want %q", got, want)
		}
	})
	t.Run("interface", func(t *testing.T) {
		t.Parallel()
		typ := compileT[JsPage[any]](t)
		if got, want := n.Title(typ), "JsPage[Any]"; got != want {
			t.Errorf("Title = %q, want %q", got, want)
		}
	})
}

func TestSplitTypeArgsQuotes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		in   string
		want []string
	}{
		{"a,b", []string{"a", "b"}},
		{`struct { A int "json:\"a,[\"" },int`, []string{`struct { A int "json:\"a,[\"" }`, "int"}},
		{`struct { A int "}" },int`, []string{`struct { A int "}" }`, "int"}},
		{`struct { A int "\\" },int`, []string{`struct { A int "\\" }`, "int"}},
		{`struct { A int "(" }`, []string{`struct { A int "(" }`}},
		{`struct { A int "x }`, nil}, // an unterminated quote
		{"a,[b", nil},
		{"a,,b", nil},
	}
	for _, tt := range tests {
		if got := splitTypeArgs(tt.in); !slices.Equal(got, tt.want) {
			t.Errorf("splitTypeArgs(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
