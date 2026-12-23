package settings

import (
	"errors"
	"strings"
	"testing"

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
	// the default is converted at Load time once (the Validate of the value runs
	// there), but the definition check itself did not run user code.
	if calls > 1 {
		t.Errorf("Validate ran %d times", calls)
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
	s, err = Load[S](CaseSensitive(), NestedDelimiter("__"), Environ(map[string]string{"DB__host": "h", "DB__password": "p"}))
	if err != nil || s.DB.Host != "h" || s.DB.Password.Reveal() != "p" {
		t.Fatalf("sensitive exact: %+v, %v", s, err)
	}
	_, err = Load[S](CaseSensitive(), NestedDelimiter("__"), Environ(map[string]string{"DB__HOST": "h", "DB__PASSWORD": "p"}))
	errs := validation(t, err)
	if len(errs) != 1 || errs[0].Type != "missing" || locString(errs[0].Loc) != "DB.password" {
		t.Fatalf("sensitive upper-case members: %+v", errs)
	}
	// the same for the members of a JSON value
	_, err = Load[S](CaseSensitive(), Environ(map[string]string{"DB": `{"HOST":"h","Password":"p"}`}))
	if errs := validation(t, err); len(errs) != 1 || locString(errs[0].Loc) != "DB.password" {
		t.Fatalf("sensitive JSON: %+v", errs)
	}
	s, err = Load[S](Environ(map[string]string{"DB": `{"HOST":"h","Password":"p"}`}))
	if err != nil || s.DB.Host != "h" {
		t.Fatalf("insensitive JSON: %+v, %v", s, err)
	}
	// a case-sensitive prefix does not match another spelling either
	_, err = Load[S](CaseSensitive(), NestedDelimiter("__"), Environ(map[string]string{"db__host": "h", "DB__password": "p"}))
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
