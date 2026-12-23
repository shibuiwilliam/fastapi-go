package reflectx

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestLexTag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		in      string
		want    []TagPair
		wantErr string
	}{
		{name: "empty", in: "", want: nil},
		{name: "spaces only", in: "   ", want: nil},
		{name: "single", in: `query:"q"`, want: []TagPair{{"query", "q"}}},
		{name: "several", in: `query:"q" max_length:"50" json:"q,omitempty"`,
			want: []TagPair{{"query", "q"}, {"max_length", "50"}, {"json", "q,omitempty"}}},
		{name: "empty value", in: `deprecated:""`, want: []TagPair{{"deprecated", ""}}},
		{name: "escapes", in: `description:"say \"hi\"\n"`, want: []TagPair{{"description", "say \"hi\"\n"}}},
		{name: "leading and extra spaces", in: `  a:"1"   b:"2"  `, want: []TagPair{{"a", "1"}, {"b", "2"}}},
		{name: "dashes and underscores", in: `multiple_of:"2" x-y:"3"`, want: []TagPair{{"multiple_of", "2"}, {"x-y", "3"}}},
		{name: "unquoted value", in: `ge:5`, wantErr: "quoted"},
		{name: "unterminated", in: `query:"q`, wantErr: "unterminated"},
		{name: "missing colon", in: `query "q"`, wantErr: "colon"},
		{name: "empty key", in: `:"q"`, wantErr: "key"},
		{name: "bad escape", in: `a:"\q"`, wantErr: "invalid"},
		{name: "duplicate key", in: `a:"1" a:"2"`, wantErr: "duplicate"},
		{name: "key without value", in: `abc`, wantErr: "colon"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			got, err := LexTag(c.in)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("LexTag(%q) error = %v, want containing %q", c.in, err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("LexTag(%q): %v", c.in, err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("LexTag(%q) = %#v, want %#v", c.in, got, c.want)
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }

func TestParseSourceTag(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		tag     string
		want    SourceTag
		wantErr string
	}{
		{name: "none", tag: `json:"x"`, want: SourceTag{}},
		{name: "path", tag: `path:"item_id" ge:"1"`, want: SourceTag{Source: SourcePath, Name: "item_id"}},
		{name: "query", tag: `query:"q"`, want: SourceTag{Source: SourceQuery, Name: "q"}},
		{name: "query without name", tag: `query:""`, want: SourceTag{Source: SourceQuery}},
		{name: "header", tag: `header:"X-Token"`, want: SourceTag{Source: SourceHeader, Name: "X-Token"}},
		{name: "cookie", tag: `cookie:"session"`, want: SourceTag{Source: SourceCookie, Name: "session"}},
		{name: "form", tag: `form:"username"`, want: SourceTag{Source: SourceForm, Name: "username"}},
		{name: "file", tag: `file:"upload"`, want: SourceTag{Source: SourceFile, Name: "upload"}},
		{name: "file optional", tag: `file:"upload,optional"`, want: SourceTag{Source: SourceFile, Name: "upload", Optional: true}},
		{name: "file optional unnamed", tag: `file:",optional"`, want: SourceTag{Source: SourceFile, Optional: true}},
		{name: "file unknown option", tag: `file:"a,embed"`, wantErr: "unknown option"},
		{name: "file duplicate option", tag: `file:"a,optional,optional"`, wantErr: "duplicate option"},
		{name: "optional on form", tag: `form:"a,optional"`, wantErr: "unknown option"},
		{name: "optional on query", tag: `query:"a,optional"`, wantErr: "unknown option"},
		{name: "body empty", tag: `body:""`, want: SourceTag{Source: SourceBody}},
		{name: "body named", tag: `body:"item"`, want: SourceTag{Source: SourceBody, Name: "item"}},
		{name: "body embed", tag: `body:"item,embed"`, want: SourceTag{Source: SourceBody, Name: "item", Embed: true}},
		{name: "body embed unnamed", tag: `body:",embed"`, want: SourceTag{Source: SourceBody, Embed: true}},
		{name: "depends empty", tag: `depends:""`, want: SourceTag{Source: SourceDepends}},
		{name: "depends nocache", tag: `depends:"nocache"`, want: SourceTag{Source: SourceDepends, Dep: DepOptions{NoCache: true}}},
		{name: "depends all", tag: `depends:"nocache,scope=request,max_concurrency=3"`,
			want: SourceTag{Source: SourceDepends, Dep: DepOptions{NoCache: true, Scope: DepScopeRequest, MaxConcurrency: 3}}},
		{name: "depends lifespan", tag: `depends:"scope=lifespan"`, want: SourceTag{Source: SourceDepends, Dep: DepOptions{Scope: DepScopeLifespan}}},
		{name: "depends function", tag: `depends:"scope=function"`, want: SourceTag{Source: SourceDepends, Dep: DepOptions{Scope: DepScopeFunction}}},
		{name: "depends spaces around options", tag: `depends:"nocache, scope=request"`,
			want: SourceTag{Source: SourceDepends, Dep: DepOptions{NoCache: true, Scope: DepScopeRequest}}},
		{name: "security empty", tag: `security:""`, want: SourceTag{Source: SourceSecurity}},
		{name: "security scopes", tag: `security:"me items:read"`, want: SourceTag{Source: SourceSecurity, Scopes: []string{"me", "items:read"}}},
		{name: "security scopes and options", tag: `security:"me items,nocache"`,
			want: SourceTag{Source: SourceSecurity, Scopes: []string{"me", "items"}, Dep: DepOptions{NoCache: true}}},
		{name: "security options only", tag: `security:",scope=request"`,
			want: SourceTag{Source: SourceSecurity, Dep: DepOptions{Scope: DepScopeRequest}}},
		{name: "security extra spaces", tag: `security:"  me   items "`,
			want: SourceTag{Source: SourceSecurity, Scopes: []string{"me", "items"}}},

		{name: "two sources", tag: `path:"a" query:"a"`, wantErr: "more than one source"},
		{name: "depends and query", tag: `depends:"" query:"x"`, wantErr: "more than one source"},
		{name: "path unknown option", tag: `path:"a,embed"`, wantErr: "unknown option"},
		{name: "query option", tag: `query:"a,forbid"`, wantErr: "unknown option"},
		{name: "body unknown option", tag: `body:"a,xyz"`, wantErr: "unknown option"},
		{name: "body two options", tag: `body:"a,embed,embed"`, wantErr: "duplicate"},
		{name: "depends unknown option", tag: `depends:"cache"`, wantErr: "unknown option"},
		{name: "depends duplicate", tag: `depends:"nocache,nocache"`, wantErr: "duplicate"},
		{name: "depends bad scope", tag: `depends:"scope=global"`, wantErr: "scope"},
		{name: "depends empty scope", tag: `depends:"scope="`, wantErr: "scope"},
		{name: "depends max zero", tag: `depends:"max_concurrency=0"`, wantErr: "max_concurrency"},
		{name: "depends max negative", tag: `depends:"max_concurrency=-1"`, wantErr: "max_concurrency"},
		{name: "depends max nan", tag: `depends:"max_concurrency=x"`, wantErr: "max_concurrency"},
		{name: "depends max missing", tag: `depends:"max_concurrency"`, wantErr: "max_concurrency"},
		{name: "depends scope missing", tag: `depends:"scope"`, wantErr: "scope"},
		{name: "depends duplicate scope", tag: `depends:"scope=request,scope=function"`, wantErr: "duplicate"},
		{name: "depends nocache with value", tag: `depends:"nocache=true"`, wantErr: "nocache"},
		{name: "depends empty option", tag: `depends:"nocache,,scope=request"`, wantErr: "empty option"},
		{name: "security duplicate option", tag: `security:"me,nocache,nocache"`, wantErr: "duplicate"},
		{name: "malformed tag", tag: `query:q`, wantErr: "quoted"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			pairs, err := LexTag(c.tag)
			if err != nil {
				if c.wantErr != "" && strings.Contains(err.Error(), c.wantErr) {
					return
				}
				t.Fatalf("LexTag: %v", err)
			}
			got, err := parseSourceTag(pairs)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func TestParseConstraintsAndMeta(t *testing.T) {
	t.Parallel()
	num := func(raw string, isInt bool, i int64, f float64) *Number {
		return &Number{Raw: raw, IsInt: isInt, Int: i, Float: f}
	}
	tests := []struct {
		name    string
		tag     string
		check   func(t *testing.T, ft FieldTags)
		wantErr string
	}{
		{name: "numeric ints", tag: `gt:"0" le:"100"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Gt, num("0", true, 0, 0))
			eq(t, ft.Constraints.Le, num("100", true, 100, 100))
			eq(t, ft.Constraints.Ge, (*Number)(nil))
		}},
		{name: "numeric floats", tag: `ge:"0.5" lt:"1e3" multiple_of:"0.01"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Ge, num("0.5", false, 0, 0.5))
			eq(t, ft.Constraints.Lt, num("1e3", false, 0, 1000))
			eq(t, ft.Constraints.MultipleOf, num("0.01", false, 0, 0.01))
		}},
		{name: "negative int", tag: `ge:"-5"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Ge, num("-5", true, -5, -5))
		}},
		{name: "number with spaces", tag: `ge:" 5 "`, wantErr: "ge"},
		{name: "number NaN", tag: `ge:"NaN"`, wantErr: "ge"},
		{name: "number Inf", tag: `le:"Inf"`, wantErr: "le"},
		{name: "number empty", tag: `gt:""`, wantErr: "gt"},
		{name: "number text", tag: `lt:"abc"`, wantErr: "lt"},
		{name: "multiple_of zero", tag: `multiple_of:"0"`, wantErr: "multiple_of"},
		{name: "multiple_of negative", tag: `multiple_of:"-2"`, wantErr: "multiple_of"},
		{name: "lengths", tag: `min_length:"1" max_length:"50"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.MinLength, ptr(1))
			eq(t, ft.Constraints.MaxLength, ptr(50))
		}},
		{name: "length zero", tag: `max_length:"0"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.MaxLength, ptr(0))
		}},
		{name: "length negative", tag: `min_length:"-1"`, wantErr: "min_length"},
		{name: "length float", tag: `max_length:"1.5"`, wantErr: "max_length"},
		{name: "pattern", tag: `pattern:"^fixedquery$"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Pattern, ptr("^fixedquery$"))
		}},
		{name: "pattern invalid", tag: `pattern:"("`, wantErr: "pattern"},
		{name: "enum", tag: `enum:"a,b,c"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Enum, []string{"a", "b", "c"})
		}},
		{name: "enum single", tag: `enum:"only"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Enum, []string{"only"})
		}},
		{name: "enum escaped comma", tag: `enum:"a\\,b,c\\\\d"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Enum, []string{"a,b", `c\d`})
		}},
		{name: "enum empty member", tag: `enum:"a,,b"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Constraints.Enum, []string{"a", "", "b"})
		}},
		{name: "enum empty", tag: `enum:""`, wantErr: "enum"},
		{name: "enum bad escape", tag: `enum:"a\\x"`, wantErr: "enum"},
		{name: "enum trailing backslash", tag: `enum:"a\\"`, wantErr: "enum"},
		{name: "format", tag: `format:"password"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Format, ptr("password"))
		}},
		{name: "default scalar", tag: `default:"100"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Default, ptr("100"))
		}},
		{name: "default empty string", tag: `default:""`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Default, ptr(""))
		}},
		{name: "default json", tag: `default:"[1,2]"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Default, ptr("[1,2]"))
		}},
		{name: "title description", tag: `title:"T" description:"D"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Title, ptr("T"))
			eq(t, ft.Meta.Description, ptr("D"))
		}},
		{name: "examples", tag: `examples:"[\"a\",1]"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, string(ft.Meta.Examples), `["a",1]`)
		}},
		{name: "examples not array", tag: `examples:"\"a\""`, wantErr: "examples"},
		{name: "examples bad json", tag: `examples:"[1,"`, wantErr: "examples"},
		{name: "examples empty", tag: `examples:""`, wantErr: "examples"},
		{name: "bools absent", tag: `query:"q"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Deprecated || ft.Meta.Hidden || ft.Meta.Required, false)
		}},
		{name: "bool presence", tag: `deprecated:"" hidden:"" required:""`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Deprecated && ft.Meta.Hidden && ft.Meta.Required, true)
		}},
		{name: "bool true", tag: `deprecated:"true"`, check: func(t *testing.T, ft FieldTags) { eq(t, ft.Meta.Deprecated, true) }},
		{name: "bool false", tag: `deprecated:"false" hidden:"false"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Meta.Deprecated || ft.Meta.Hidden, false)
		}},
		{name: "bool invalid", tag: `deprecated:"yes"`, wantErr: "deprecated"},
		{name: "bool invalid case", tag: `hidden:"TRUE"`, wantErr: "hidden"},
		{name: "required with default", tag: `required:"" default:"x"`, wantErr: "required"},
		{name: "json tag", tag: `json:"item_id,omitempty"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.JSON, JSONTag{Name: "item_id", OmitEmpty: true, Present: true})
		}},
		{name: "json skip", tag: `json:"-"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.JSON, JSONTag{Skip: true, Present: true})
		}},
		{name: "json dash name", tag: `json:"-,"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.JSON, JSONTag{Name: "-", Present: true})
		}},
		{name: "json omitzero string", tag: `json:",omitzero,string"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.JSON, JSONTag{OmitZero: true, String: true, Present: true})
		}},
		{name: "unknown tags ignored", tag: `db:"x" validate:"required" yaml:"y"`, check: func(t *testing.T, ft FieldTags) {
			eq(t, ft.Source.Source, SourceNone)
		}},
		{name: "depends with constraint", tag: `depends:"" ge:"1"`, wantErr: "depends"},
		{name: "security with description", tag: `security:"me" description:"x"`, wantErr: "security"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			ft, err := ParseFieldTags(c.tag)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c.check(t, ft)
		})
	}
}

func eq(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v, want %#v", got, want)
	}
}

func TestParseModelConfig(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		tag     string
		want    ModelConfig
		wantErr string
	}{
		{name: "empty", tag: ``, want: ModelConfig{}},
		{name: "forbid", tag: `extra:"forbid"`, want: ModelConfig{Extra: ExtraForbid}},
		{name: "allow", tag: `extra:"allow"`, want: ModelConfig{Extra: ExtraAllow}},
		{name: "ignore", tag: `extra:"ignore"`, want: ModelConfig{Extra: ExtraIgnore}},
		{name: "all", tag: `extra:"forbid" title:"T" description:"Filters" examples:"[{\"a\":1}]"`,
			want: ModelConfig{Extra: ExtraForbid, Title: ptr("T"), Description: ptr("Filters"), Examples: json.RawMessage(`[{"a":1}]`)}},
		{name: "bad extra", tag: `extra:"deny"`, wantErr: "extra"},
		{name: "empty extra", tag: `extra:""`, wantErr: "extra"},
		{name: "bad examples", tag: `examples:"x"`, wantErr: "examples"},
	}
	for _, c := range tests {
		t.Run(c.name, func(t *testing.T) {
			got, err := ParseModelConfig(c.tag)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("error = %v, want containing %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}

func FuzzLexTag(f *testing.F) {
	for _, s := range []string{``, `a:"b"`, `query:"q" ge:"1"`, `a:"\"`, `a:"\u00e9"`, "a:\"b\x00\"", `:"x"`, `a:"b" a:"c"`, `x y:"z"`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		pairs, err := LexTag(s)
		if err != nil {
			return
		}
		// Whatever LexTag accepts must agree with reflect.StructTag.Lookup
		// for every key it reports.
		for _, p := range pairs {
			if v, ok := reflect.StructTag(s).Lookup(p.Key); !ok || v != p.Value {
				t.Fatalf("LexTag(%q) reported %q=%q but reflect says %q,%v", s, p.Key, p.Value, v, ok)
			}
		}
	})
}

func FuzzParseFieldTags(f *testing.F) {
	for _, s := range []string{
		`query:"q" ge:"1" le:"10"`, `depends:"nocache,scope=request,max_concurrency=2"`, `security:"a b,nocache"`,
		`body:"x,embed" examples:"[1]"`, `enum:"a\\,b,c" pattern:"^a$"`, `deprecated:"" default:"[1,2]"`,
		`json:"a,omitempty,string" extra:"forbid"`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		// Must never panic; errors are fine.
		_, _ = ParseFieldTags(s)
		_, _ = ParseModelConfig(s)
	})
}

func BenchmarkParseFieldTags(b *testing.B) {
	const tag = `query:"q" max_length:"50" min_length:"3" pattern:"^fixedquery$" description:"Query string" default:"x"`
	for b.Loop() {
		if _, err := ParseFieldTags(tag); err != nil {
			b.Fatal(err)
		}
	}
}

func TestUnknownTagTypos(t *testing.T) {
	t.Parallel()
	typos := map[string]string{ // typo -> suggestion
		"maxlength": "max_length", "max_len": "max_length", "maxlen": "max_length",
		"min_len": "min_length", "minlenght": "min_length", "minLength": "min_length",
		"extras": "extra", "gte": "", "lte": "", "descripton": "description", "description_": "description",
		"deprecate": "deprecated", "requried": "required", "defualt": "default",
		"patern": "pattern", "exmaples": "examples", "example": "examples", "hiden": "hidden",
		"qeury": "query", "headr": "header", "cokie": "cookie", "depend": "depends", "multipleof": "multiple_of",
		"jsn": "json",
	}
	for typo, want := range typos {
		for _, parse := range []struct {
			name string
			fn   func(string) error
		}{
			{"field", func(s string) error { _, err := ParseFieldTags(s); return err }},
			{"model", func(s string) error { _, err := ParseModelConfig(s); return err }},
		} {
			err := parse.fn(typo + `:"1"`)
			if err == nil {
				t.Errorf("%s: %q accepted", parse.name, typo)
				continue
			}
			if !strings.Contains(err.Error(), "did you mean") || !strings.Contains(err.Error(), `"`+typo+`"`) {
				t.Errorf("%s: %q: error = %v", parse.name, typo, err)
			}
			if want != "" && !strings.Contains(err.Error(), `"`+want+`"`) {
				t.Errorf("%s: %q: suggestion should be %q: %v", parse.name, typo, want, err)
			}
		}
	}
	// Keys of other libraries and unrelated keys are left alone.
	for _, k := range []string{
		"json", "xml", "yaml", "toml", "db", "bson", "gorm", "validate", "binding", "mapstructure",
		"env", "pb", "arg", "graphql", "metadata", "uri", "name", "type", "tag", "len", "id", "xyz", "comment",
		// our own keys
		"form", "file", "body", "path", "query", "header", "cookie", "depends", "security",
		"gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length", "pattern", "enum", "format",
		"default", "required", "title", "description", "examples", "deprecated", "hidden", "extra",
	} {
		tag := k + `:""`
		switch k {
		case "depends", "security", "gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length", "enum", "examples", "extra", "deprecated", "hidden", "required":
			// these have value rules of their own; the typo check must simply not fire.
			if _, err := ParseFieldTags(tag); err != nil && strings.Contains(err.Error(), "did you mean") {
				t.Errorf("%q flagged as a typo: %v", k, err)
			}
			continue
		}
		if _, err := ParseFieldTags(tag); err != nil && strings.Contains(err.Error(), "did you mean") {
			t.Errorf("%q flagged as a typo: %v", k, err)
		}
	}
}

func TestLevenshtein(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want int
	}{{"", "", 0}, {"a", "", 1}, {"kitten", "sitting", 3}, {"maxlen", "maxlength", 3}, {"abc", "abc", 0}, {"ab", "ba", 2}} {
		if got := levenshtein(c.a, c.b); got != c.want {
			t.Errorf("levenshtein(%q,%q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
