package settings

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// A mistake in the declaration fails Load the same way whatever the environment
// holds: it is never reported as a validation error, and it is found before the
// values are looked at.
func TestDefinitionErrorsFailFast(t *testing.T) {
	t.Parallel()
	type badDefault struct {
		N int `default:"abc"`
	}
	type badNestedDefault struct {
		In struct {
			Port int `default:"x"`
		}
	}
	type emptyEnvName struct {
		A string `env:","`
	}
	type spacesEnvName struct {
		A string `env:" , "`
	}
	type optOfList struct {
		O schema.Opt[[]string]
	}
	type arrayOfStructs struct {
		A [2]struct{ X int }
	}
	type badMapDefault struct {
		M map[string]int `default:"[1]"`
	}
	type badSliceDefault struct {
		S []int `default:"1,x"`
	}
	type nestedOpt struct {
		In struct{ O schema.Opt[map[string]string] }
	}
	envs := []map[string]string{nil, {"N": "1", "A": "a", "O": `["a"]`, "S": "1,2", "M": "{}", "IN": `{"port": 1}`}, {"N": "bad"}}
	check := func(name string, load func(env map[string]string) error, want string) {
		t.Helper()
		for _, env := range envs {
			err := load(env)
			var ve *schema.ValidationError
			if err == nil || errors.As(err, &ve) || !strings.Contains(err.Error(), want) {
				t.Errorf("%s with env %v: err = %v, want a definition error containing %q", name, env, err, want)
			}
		}
	}
	check("bad default", func(e map[string]string) error { _, err := Load[badDefault](Environ(e)); return err }, `invalid default "abc"`)
	check("bad nested default", func(e map[string]string) error { _, err := Load[badNestedDefault](Environ(e)); return err }, `invalid default "x"`)
	check("empty env tag", func(e map[string]string) error { _, err := Load[emptyEnvName](Environ(e)); return err }, "no variable name")
	check("blank env tag", func(e map[string]string) error { _, err := Load[spacesEnvName](Environ(e)); return err }, "no variable name")
	check("opt of a list", func(e map[string]string) error { _, err := Load[optOfList](Environ(e)); return err }, "Opt of a composite")
	check("array of structs", func(e map[string]string) error { _, err := Load[arrayOfStructs](Environ(e)); return err }, "array of a composite")
	check("bad map default", func(e map[string]string) error { _, err := Load[badMapDefault](Environ(e)); return err }, "invalid default")
	check("bad slice default", func(e map[string]string) error { _, err := Load[badSliceDefault](Environ(e)); return err }, "invalid default")
	check("opt in a nested struct", func(e map[string]string) error { _, err := Load[nestedOpt](Environ(e)); return err }, "Opt of a composite")
	// the error names the field
	_, err := Load[badDefault](Environ(nil))
	if !strings.Contains(err.Error(), "badDefault.N") {
		t.Errorf("err = %v", err)
	}
	// and the answer is the same on the second call (cached)
	if _, err2 := Load[badDefault](Environ(nil)); err2 == nil || err2.Error() != err.Error() {
		t.Errorf("second call: %v", err2)
	}
}

func TestDefinitionCheckDoesNotCallValidate(t *testing.T) {
	t.Parallel()
	type S struct {
		V countedValidate `default:"1"`
	}
	calls = 0
	if _, err := Load[S](Environ(nil)); err != nil {
		t.Fatal(err)
	}
	// Validate is not called for a default (pydantic: validate_default=False),
	// and checking the definition runs no user code either.
	if calls != 0 {
		t.Errorf("Validate ran %d times", calls)
	}
	calls = 0
	if _, err := Load[S](Environ(map[string]string{"V": "x"})); err != nil || calls != 1 {
		t.Errorf("Validate for a value from the environment: calls = %d, err = %v", calls, err)
	}
}

var calls int

type countedValidate int

func (c *countedValidate) UnmarshalText(b []byte) error { *c = 1; return nil }
func (c *countedValidate) Validate() error              { calls++; return nil }

func TestCaseSensitiveNestedMembers(t *testing.T) {
	t.Parallel()
	type S struct{ DB creds }
	// insensitive: the member spelling does not matter
	s, err := Load[S](NestedDelimiter("__"), Environ(map[string]string{"DB__HOST": "h", "DB__Password": "p"}))
	if err != nil || s.DB.Host != "h" || s.DB.Password.Reveal() != "p" {
		t.Fatalf("insensitive: %+v, %v", s, err)
	}
	// sensitive: members are the snake_case field names, exactly
	s, err = Load[S](CaseSensitive(true), NestedDelimiter("__"), Environ(map[string]string{"DB__host": "h", "DB__password": "p"}))
	if err != nil || s.DB.Host != "h" || s.DB.Password.Reveal() != "p" {
		t.Fatalf("sensitive exact: %+v, %v", s, err)
	}
	_, err = Load[S](CaseSensitive(true), NestedDelimiter("__"), Environ(map[string]string{"DB__HOST": "h", "DB__PASSWORD": "p"}))
	errs := validation(t, err)
	if len(errs) != 1 || errs[0].Type != "missing" || locString(errs[0].Loc) != "DB.password" {
		t.Fatalf("sensitive upper-case members: %+v", errs)
	}
	// the same for the members of a JSON value
	_, err = Load[S](CaseSensitive(true), Environ(map[string]string{"DB": `{"HOST":"h","Password":"p"}`}))
	if errs := validation(t, err); len(errs) != 1 || locString(errs[0].Loc) != "DB.password" {
		t.Fatalf("sensitive JSON: %+v", errs)
	}
	s, err = Load[S](Environ(map[string]string{"DB": `{"HOST":"h","Password":"p"}`}))
	if err != nil || s.DB.Host != "h" {
		t.Fatalf("insensitive JSON: %+v, %v", s, err)
	}
	// a case-sensitive prefix does not match another spelling either
	_, err = Load[S](CaseSensitive(true), NestedDelimiter("__"), Environ(map[string]string{"db__host": "h", "DB__password": "p"}))
	if err != nil {
		t.Fatalf("db__host is not DB__host, but host has a default: %v", err)
	}
}

func TestJSONTagDashFieldIsNotRead(t *testing.T) {
	t.Parallel()
	type S struct {
		A      string `default:"a"`
		Hidden string `json:"-" default:"h"`
	}
	s, err := Load[S](Environ(map[string]string{"A": "x", "HIDDEN": "y"}))
	if err != nil || s.A != "x" || s.Hidden != "" {
		t.Fatalf("got %+v, %v", s, err)
	}
}

func TestDefaultsAreNotChecked(t *testing.T) {
	t.Parallel()
	type Inner struct {
		N int `ge:"5" default:"1"`
	}
	type S struct {
		List  []int           `min_length:"2" default:"1"`
		Map   map[string]int  `min_length:"1" default:"{}"`
		Pat   string          `pattern:"^x$" default:"y"`
		Dur   time.Duration   `ge:"60" default:"PT1S"`
		Opt   schema.Opt[int] `ge:"5" default:"1"`
		Ptr   *int            `le:"0" default:"3"`
		In    Inner           `default:"{}"`
		Valid validated       `default:"{\"min\": 9, \"max\": 1}"`
		Slice []Inner         `min_length:"2" default:"[{}]"`
	}
	s, err := Load[S](Environ(nil))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.List) != 1 || len(s.Map) != 0 || s.Pat != "y" || s.Dur != time.Second || s.In.N != 1 || *s.Ptr != 3 || s.Valid.Min != 9 || len(s.Slice) != 1 {
		t.Fatalf("got %+v", s)
	}
	if v, _ := s.Opt.Get(); v != 1 {
		t.Fatalf("Opt = %+v", s.Opt)
	}
	// the same values from the environment are checked
	for name, env := range map[string]map[string]string{
		"list": {"LIST": "1"}, "map": {"MAP": "{}"}, "pattern": {"PAT": "y"}, "duration": {"DUR": "PT1S"},
		"opt": {"OPT": "1"}, "ptr": {"PTR": "3"}, "nested": {"IN": `{"n": 1}`}, "validate": {"VALID": `{"min": 9, "max": 1}`},
		"slice of structs": {"SLICE": `[{}]`},
	} {
		if _, err := Load[S](Environ(env)); err == nil {
			t.Errorf("%s: a violating value from the environment must fail", name)
		}
	}
}

func TestLoadTimeAndDurationConstraints(t *testing.T) {
	t.Parallel()
	type S struct {
		D time.Duration `ge:"60" lt:"3600" default:"PT1M"`
		T time.Time     `gt:"1577836800" default:"2020-01-02T00:00:00Z"` // 2020-01-01T00:00:00Z
	}
	if _, err := Load[S](Environ(map[string]string{"D": "PT59S", "T": "2020-01-01T00:00:01Z"})); err == nil {
		t.Fatal("PT59S must fail ge:60")
	}
	_, err := Load[S](Environ(map[string]string{"D": "PT1H", "T": "2020-01-01T00:00:00Z"}))
	errs := validation(t, err)
	if len(errs) != 2 || errs[0].Type != "less_than" || errs[1].Type != "greater_than" || errs[1].Msg != "Input should be greater than 2020-01-01T00:00:00Z" {
		t.Fatalf("errors = %+v", errs)
	}
	if _, err := Load[S](Environ(map[string]string{"D": "PT1M", "T": "2020-01-01T00:00:01Z"})); err != nil {
		t.Fatal(err)
	}
}
