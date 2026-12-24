package settings

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

func TestSplitCommaSeparated(t *testing.T) {
	t.Parallel()
	// Starlette's CommaSeparatedStrings (shlex, "," as the separator).
	tests := []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"a", []string{"a"}},
		{"a,b,c", []string{"a", "b", "c"}},
		{" a , b ", []string{"a", "b"}},
		{"a,,b,", []string{"a", "b"}},
		{`"a,b",c`, []string{"a,b", "c"}},
		{`'a, b' , "c"`, []string{"a, b", "c"}},
		{`'',a`, []string{"", "a"}},
		{`it's,b`, []string{"it's", "b"}}, // an unterminated quote is literal
		{`a"b,c"d,e`, []string{"ab,cd", "e"}},
		{`a\b,c`, []string{`a\b`, "c"}},
	}
	for _, tt := range tests {
		got := splitCommaSeparated(tt.in)
		if len(got) == 0 && len(tt.want) == 0 {
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("splitCommaSeparated(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	// a quote that never closes is taken literally
	if got := splitCommaSeparated(`a,"b`); !reflect.DeepEqual(got, []string{"a", `"b`}) {
		t.Errorf("unterminated: %q", got)
	}
}

func TestLoadJSONScalarsAndNull(t *testing.T) {
	t.Parallel()
	type Inner struct {
		N     int      `default:"0"`
		F     float64  `default:"0"`
		B     bool     `default:"false"`
		S     *string  `default:""`
		Tags  []string `default:""`
		Extra any      `default:"" required:"false"`
	}
	type S struct{ In Inner }
	s, err := Load[S](Environ(map[string]string{"IN": `{"n": 3, "f": 1.5, "b": true, "s": null, "tags": ["a", "2", "true"], "extra": {"x": 1}}`}))
	if err != nil {
		t.Fatal(err)
	}
	if s.In.N != 3 || s.In.F != 1.5 || !s.In.B || s.In.S != nil || !reflect.DeepEqual(s.In.Tags, []string{"a", "2", "true"}) {
		t.Fatalf("got %+v", s.In)
	}
	// null for a value that cannot be null
	_, err = Load[S](Environ(map[string]string{"IN": `{"n": null}`}))
	errs := validation(t, err)
	if len(errs) != 1 || errs[0].Type != "int_type" || !reflect.DeepEqual(errs[0].Loc, schema.Loc{"IN", "n"}) {
		t.Fatalf("errors = %+v", errs)
	}
	// a JSON array where an object is wanted
	_, err = Load[S](Environ(map[string]string{"IN": `[1]`}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "model_type" {
		t.Fatalf("errors = %+v", errs)
	}
	// a composite where a scalar is wanted
	_, err = Load[S](Environ(map[string]string{"IN": `{"n": [1]}`}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "int_type" {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadSliceOfStructsFromJSON(t *testing.T) {
	t.Parallel()
	type Peer struct {
		Host string
		Port int `default:"80"`
	}
	type S struct{ Peers []Peer }
	s, err := Load[S](Environ(map[string]string{"PEERS": `[{"host":"a"},{"host":"b","port":81}]`}))
	if err != nil || !reflect.DeepEqual(s.Peers, []Peer{{"a", 80}, {"b", 81}}) {
		t.Fatalf("got %+v, %v", s, err)
	}
	_, err = Load[S](Environ(map[string]string{"PEERS": `[{"host":"a"},{"port":"x"}]`}))
	errs := validation(t, err)
	if len(errs) != 2 || !reflect.DeepEqual(errs[0].Loc, schema.Loc{"PEERS", 1, "host"}) || !reflect.DeepEqual(errs[1].Loc, schema.Loc{"PEERS", 1, "port"}) {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadMapValues(t *testing.T) {
	t.Parallel()
	type S struct {
		Limits map[string]int
		ByID   map[int]string `default:"{}"`
	}
	s, err := Load[S](Environ(map[string]string{"LIMITS": `{"a": 1, "b": "2"}`, "BY_ID": `{"1": "x"}`}))
	if err != nil || !reflect.DeepEqual(s.Limits, map[string]int{"a": 1, "b": 2}) || s.ByID[1] != "x" {
		t.Fatalf("got %+v, %v", s, err)
	}
	_, err = Load[S](Environ(map[string]string{"LIMITS": `{"z": "q", "a": "w"}`, "BY_ID": `{"k": "x"}`}))
	var locs []string
	for _, e := range validation(t, err) {
		locs = append(locs, locString(e.Loc)+":"+e.Type)
	}
	if want := []string{"LIMITS.a:int_parsing", "LIMITS.z:int_parsing", "BY_ID.k:int_parsing"}; !reflect.DeepEqual(locs, want) {
		t.Fatalf("errors = %v, want %v", locs, want)
	}
	_, err = Load[S](Environ(map[string]string{"LIMITS": `1`}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "dict_type" {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadMapLengthConstraint(t *testing.T) {
	t.Parallel()
	type S struct {
		M map[string]string `min_length:"1" default:"{\"a\":\"b\"}"`
	}
	_, err := Load[S](Environ(map[string]string{"M": "{}"}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "too_short" || errs[0].Ctx["field_type"] != "Dictionary" {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadNumericEdgeCases(t *testing.T) {
	t.Parallel()
	type S struct {
		U8    uint8   `ge:"1" le:"200" default:"1"`
		F     float64 `multiple_of:"0.1" default:"0.1"`
		Neg   int     `ge:"-5" default:"0"`
		UBig  uint    `ge:"-1" default:"0"`
		Float float64 `lt:"1.5" default:"0"`
	}
	ok := func(env map[string]string) bool { _, err := Load[S](Environ(env)); return err == nil }
	if !ok(map[string]string{"U8": "200", "F": "0.3", "NEG": "-5", "UBIG": "0", "FLOAT": "1.4999"}) {
		t.Error("valid values rejected")
	}
	for name, env := range map[string]map[string]string{
		"u8 over":    {"U8": "201"},
		"u8 zero":    {"U8": "0"},
		"multiple":   {"F": "0.25"},
		"int bound":  {"NEG": "-6"},
		"float lt":   {"FLOAT": "1.5"},
		"nan float":  {"FLOAT": "nan"},
		"overflow":   {"U8": "300"},
		"not number": {"F": "x"},
	} {
		if ok(env) {
			t.Errorf("%s: accepted", name)
		}
	}
	// the ctx keeps the type of the bound as written in the tag
	_, err := Load[S](Environ(map[string]string{"FLOAT": "2"}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Ctx["lt"] != 1.5 {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadDurationAndTime(t *testing.T) {
	t.Parallel()
	type S struct {
		D  time.Duration `default:"PT5S"`
		D2 time.Duration `default:"1 day, 02:03:04"`
	}
	s, err := Load[S](Environ(nil))
	if err != nil || s.D != 5*time.Second || s.D2 != 26*time.Hour+3*time.Minute+4*time.Second {
		t.Fatalf("got %+v, %v", s, err)
	}
	_, err = Load[S](Environ(map[string]string{"D": "soon"}))
	if errs := validation(t, err); len(errs) != 1 || errs[0].Type != "time_delta_parsing" {
		t.Fatalf("errors = %+v", errs)
	}
}

func TestLoadInitKeys(t *testing.T) {
	t.Parallel()
	type S struct {
		AdminEmail string
		Token      string `env:"AUTH_TOKEN"`
	}
	s, err := Load[S](Environ(nil), Init(map[string]string{"Admin_Email": "a@example.com", "auth_token": "t"}))
	if err != nil || s.AdminEmail != "a@example.com" || s.Token != "t" {
		t.Fatalf("got %+v, %v", s, err)
	}
	// Init is not subject to the prefix
	s, err = Load[S](Prefix("APP_"), Environ(nil), Init(map[string]string{"admin_email": "a", "auth_token": "t"}))
	if err != nil || s.AdminEmail != "a" {
		t.Fatalf("prefix: got %+v, %v", s, err)
	}
}

func TestLoadOptField(t *testing.T) {
	t.Parallel()
	type S struct {
		N schema.Opt[int]    `ge:"1"`
		M schema.Opt[string] `default:"x"`
	}
	s, err := Load[S](Environ(map[string]string{"N": "5"}))
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := s.N.Get(); !ok || v != 5 {
		t.Errorf("N = %+v", s.N)
	}
	if v, ok := s.M.Get(); !ok || v != "x" {
		t.Errorf("M = %+v", s.M)
	}
	s, err = Load[S](Environ(nil))
	if err != nil || s.N.IsSet() {
		t.Fatalf("unset Opt: %+v, %v", s, err)
	}
	if _, err = Load[S](Environ(map[string]string{"N": "0"})); err == nil {
		t.Error("constraint on the value of an Opt")
	}
}

func TestEnvDoesNotLeakSecretsInDefinitionErrors(t *testing.T) {
	t.Parallel()
	type S struct {
		Key Secret `default:"hunter2" min_length:"100"` // a default is not validated
		N   int    `default:"x"`
	}
	_, err := Load[S](Environ(nil))
	if err == nil || strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("err = %v", err)
	}
}

func TestOnlyDefinedFieldsAreRead(t *testing.T) {
	t.Parallel()
	// Extra variables and .env keys are ignored (pydantic-settings: extra="ignore").
	type S struct{ A string }
	f := writeEnv(t, "A=1\nUNKNOWN=2\n")
	if s, err := Load[S](EnvFile(f), Environ(map[string]string{"OTHER": "x"})); err != nil || s.A != "1" {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func FuzzLoadValues(f *testing.F) {
	for _, s := range []string{"", "1", "true", "a,b", `["a"]`, `{"a":1}`, `[`, `{`, `"`, "null", "1e999", "PT1S", "\x00", "é"} {
		f.Add(s)
	}
	type Inner struct {
		X int `default:"0"`
	}
	type S struct {
		I    int            `default:"0"`
		B    bool           `default:"false"`
		F    float64        `default:"0"`
		Ss   []string       `default:""`
		Is   []int          `default:""`
		M    map[string]int `default:"{}"`
		In   Inner
		P    *Inner
		D    time.Duration `default:"PT0S"`
		Sec  Secret        `default:""`
		Lim  int           `ge:"0" le:"10" default:"1"`
		Name string        `pattern:"^a+$" default:"a"`
	}
	f.Fuzz(func(t *testing.T, v string) {
		env := map[string]string{
			"I": v, "B": v, "F": v, "SS": v, "IS": v, "M": v, "IN": v, "P": v, "D": v, "SEC": v, "LIM": v, "NAME": v,
			"IN__X": v, "P__X": v,
		}
		for _, opts := range [][]Option{{Environ(env)}, {Environ(env), NestedDelimiter("__"), RedactInputs(true)}} {
			s, err := Load[S](opts...)
			if err != nil {
				if v != "" && strings.Contains(err.Error(), "settings:") {
					// definition errors must not come from environment values
					t.Fatalf("definition error for %q: %v", v, err)
				}
				continue
			}
			_ = s
		}
	})
}

func reflectTypeOf(v any) reflect.Type { return reflect.TypeOf(v) }
