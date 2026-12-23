package reflectx

import (
	"reflect"
	"strings"
	"testing"
)

// Stand-ins for schema.Union2 / schema.Union3 (reflectx cannot import schema).
type (
	Union2[A, B any]    struct{ v A }
	Union3[A, B, C any] struct{ v A }
	Union9[A any]       struct{ v A }
	Unionx[A any]       struct{ v A }
	UnionPlain          struct{}
)

func TestIsUnionType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		typ  reflect.Type
		pkg  string
		want bool
	}{
		{"Union2", reflect.TypeFor[Union2[int, string]](), thisPkg, true},
		{"Union3", reflect.TypeFor[Union3[int, string, bool]](), thisPkg, true},
		{"pointer", reflect.TypeFor[*Union2[int, string]](), thisPkg, false},
		{"other package", reflect.TypeFor[Union2[int, string]](), "other/pkg", false},
		{"Union9 does not exist", reflect.TypeFor[Union9[int]](), thisPkg, false},
		{"Union without a count", reflect.TypeFor[Unionx[int]](), thisPkg, false},
		{"not generic", reflect.TypeFor[UnionPlain](), thisPkg, false},
		{"int", reflect.TypeFor[int](), thisPkg, false},
		{"Opt", reflect.TypeFor[Opt[int]](), thisPkg, false},
	} {
		if got := isUnionType(tc.typ, tc.pkg); got != tc.want {
			t.Errorf("%s: isUnionType = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestParseUnionTags(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		tag     string
		disc    *string
		mode    string
		wantErr string
	}{
		{name: "none", tag: `json:"x"`},
		{name: "name", tag: `discriminator:"pet_type"`, disc: ptr("pet_type")},
		{name: "mark", tag: `discriminator:""`, disc: ptr("")},
		{name: "smart again", tag: `discriminator:"-"`, disc: ptr("-")},
		{name: "left_to_right", tag: `union_mode:"left_to_right"`, mode: "left_to_right"},
		{name: "smart", tag: `union_mode:"smart"`, mode: "smart"},
		{name: "unknown mode", tag: `union_mode:"right_to_left"`, wantErr: "union_mode"},
		{name: "empty mode", tag: `union_mode:""`, wantErr: "union_mode"},
		{name: "with a source tag", tag: `body:"" discriminator:"kind"`, disc: ptr("kind")},
		{name: "name and mode", tag: `discriminator:"kind" union_mode:"smart"`, disc: ptr("kind"), mode: "smart"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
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
			eq(t, ft.Union.Discriminator, c.disc)
			if ft.Union.Mode != c.mode {
				t.Errorf("Mode = %q, want %q", ft.Union.Mode, c.mode)
			}
		})
	}
}

func TestUnionTagsAreKnownKeys(t *testing.T) {
	t.Parallel()
	// A misspelling must be reported, not ignored.
	for _, tag := range []string{`discriminater:"x"`, `discriminators:"x"`, `unionmode:"smart"`, `union_mod:"smart"`} {
		if _, err := ParseFieldTags(tag); err == nil || !strings.Contains(err.Error(), "did you mean") {
			t.Errorf("ParseFieldTags(%q) error = %v, want a typo suggestion", tag, err)
		}
	}
	// ... and the keys are not allowed on depends / security fields.
	for _, tag := range []string{`depends:"" discriminator:"x"`, `security:"" union_mode:"smart"`} {
		if _, err := ParseFieldTags(tag); err == nil || !strings.Contains(err.Error(), "not allowed") {
			t.Errorf("ParseFieldTags(%q) error = %v, want not allowed", tag, err)
		}
	}
}

func TestUnionTagWithoutSourceIsAnErrorInAnInput(t *testing.T) {
	t.Parallel()
	type in struct {
		P Union2[int, string] `discriminator:"x"`
	}
	_, err := BuildPlan(reflect.TypeFor[in](), testOpts)
	if err == nil || !strings.Contains(err.Error(), `"discriminator"`) {
		t.Fatalf("BuildPlan error = %v, want the no-source-tag error", err)
	}
}

var unionOpts = Options{
	Inject:  testOpts.Inject,
	IsOpt:   testOpts.IsOpt,
	IsUnion: func(t reflect.Type) bool { return isUnionType(t, thisPkg) },
}

func TestUnionIsNotAParamModel(t *testing.T) {
	t.Parallel()
	type in struct {
		Q Union2[int, string]  `query:"q"`
		P *Union2[int, string] `query:"p"`
		M Union2[int, string]  `query:""`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), unionOpts)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Q", "P", "M"} {
		if f := fieldByName(t, p, name); f.IsModel {
			t.Errorf("%s is treated as a param model", name)
		}
	}
	if f := fieldByName(t, p, "M"); f.Alias != "m" {
		t.Errorf("M alias = %q, want the derived name m", f.Alias)
	}
	// Without the hook the union is a struct and so a param model (documents why the hook exists).
	type only struct {
		M Union2[int, string] `query:""`
	}
	p, err = BuildPlan(reflect.TypeFor[only](), testOpts)
	if err != nil {
		t.Fatal(err)
	}
	if !fieldByName(t, p, "M").IsModel {
		t.Error("expected the default options to see a struct")
	}
}

func TestUnionRequired(t *testing.T) {
	t.Parallel()
	type in struct {
		A Union2[int, string]  `query:"a"`
		B Union2[int, string]  `query:"b" default:"1"`
		C *Union2[int, string] `query:"c"`
	}
	p, err := BuildPlan(reflect.TypeFor[in](), unionOpts)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"A": true, "B": false, "C": false} {
		if got := fieldByName(t, p, name).Required; got != want {
			t.Errorf("%s Required = %v, want %v", name, got, want)
		}
	}
}

func TestEmbeddedUnionIsNotFlattened(t *testing.T) {
	t.Parallel()
	type m struct {
		Union2[int, string]
		X int `json:"x"`
	}
	mp, err := ModelOf(reflect.TypeFor[m](), SourceNone, unionOpts)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range mp.Fields {
		names = append(names, f.GoName)
	}
	if !reflect.DeepEqual(names, []string{"Union2", "X"}) {
		t.Errorf("model fields = %v, want the embedded union kept as a member", names)
	}
}
