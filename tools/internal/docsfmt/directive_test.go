package docsfmt

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseDirective(t *testing.T) {
	t.Parallel()
	d, err := ParseDirective(`  {* examples/body/main.go region[item,tutorial001] hl[3:5] title["routers/items.go"] *}`)
	if err != nil || d == nil {
		t.Fatalf("err = %v, d = %v", err, d)
	}
	if d.Indent != "  " || d.Target != "examples/body/main.go" {
		t.Errorf("indent/target = %q %q", d.Indent, d.Target)
	}
	want := []Option{{"region", "item,tutorial001"}, {"hl", "3:5"}, {"title", "routers/items.go"}}
	if !reflect.DeepEqual(d.Options, want) {
		t.Errorf("options = %v", d.Options)
	}
	if v, ok := d.Opt("hl"); !ok || v != "3:5" {
		t.Errorf("Opt(hl) = %q %v", v, ok)
	}
	d, err = ParseDirective("{* @fastapi *}")
	if err != nil || !d.IsBuiltin() || d.Target != "@fastapi" {
		t.Errorf("builtin: %v %v", d, err)
	}
	// A title may hold spaces, brackets and a "]" that is not followed by a quote.
	d, err = ParseDirective(`{* examples/a/main.go title["a [b] c.go"] *}`)
	if err != nil || d.Options[0].Value != "a [b] c.go" {
		t.Errorf("title: %v %v", d, err)
	}
}

func TestParseDirectiveNotADirective(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"", "text", "{* only start", "x {* a *}", "{%a%}"} {
		d, err := ParseDirective(s)
		if d != nil || err != nil {
			t.Errorf("ParseDirective(%q) = %v, %v; want nil, nil", s, d, err)
		}
	}
}

func TestParseDirectiveErrors(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"{**}":                               "space",
		"{*  *}":                             "no target",
		"{* examples/a.go bogus[1] *}":       "unknown option",
		"{* examples/a.go hl[1 *}":           "not closed",
		"{* examples/a.go hl[1] hl[2] *}":    "twice",
		"{* examples/a.go region *}":         "cannot parse options",
		"{* examples/a.go title[x] *}":       "title",
		`{* examples/a.go title["x] *}`:      "not closed",
		"{* examples/a.go hl[1]region[a] *}": "separated",
		"{* examples/a.go[1] *}":             "not a path",
		"{*examples/a.go*}":                  "space",
		"{* examples/a.go UPPER[1] *}":       "cannot parse options",
		`{* examples/a.go title["x"]junk *}`: "separated",
	}
	for in, want := range cases {
		_, err := ParseDirective(in)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseDirective(%q) error = %v, want it to contain %q", in, err, want)
		}
	}
}

func TestParseHl(t *testing.T) {
	t.Parallel()
	got, err := ParseHl("5:7,2,6")
	if err != nil || !reflect.DeepEqual(got, []int{2, 5, 6, 7}) {
		t.Errorf("ParseHl = %v, %v", got, err)
	}
	for _, bad := range []string{"", "0", "a", "3:2", "1:", "-1", "1,,2"} {
		if _, err := ParseHl(bad); err == nil {
			t.Errorf("ParseHl(%q) must fail", bad)
		}
	}
}
