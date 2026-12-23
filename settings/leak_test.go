package settings

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

type creds struct {
	Host     string `default:"h"`
	Password Secret
}

// APIKey is a type of the application that holds a Secret by embedding.
type APIKey struct{ Secret }

type credsChecked struct {
	Password Secret
}

func (c *credsChecked) Validate() error {
	// A careless validator: it puts the value in the message.
	return fmt.Errorf("password %q is too weak", c.Password.Reveal())
}

type credsCustom struct {
	Password Secret
}

func (c *credsCustom) Validate() error {
	return schema.NewCustomError("weak_password", "{pw} is too weak", map[string]any{"pw": c.Password.Reveal()})
}

// assertNoSecret fails if the secret appears anywhere an error can be read from.
func assertNoSecret(t *testing.T, label string, err error, secret string) {
	t.Helper()
	if err == nil {
		t.Errorf("%s: no error", label)
		return
	}
	var ve *schema.ValidationError
	if !errors.As(err, &ve) {
		t.Errorf("%s: error is %T: %v", label, err, err)
		return
	}
	sinks := map[string]string{"Error()": err.Error()}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		sinks["Sprintf("+verb+", err)"] = fmt.Sprintf(verb, err)
		sinks["Sprintf("+verb+", Errors())"] = fmt.Sprintf(verb, ve.Errors())
	}
	b, jerr := json.Marshal(ve.Errors())
	if jerr != nil {
		t.Errorf("%s: json.Marshal: %v", label, jerr)
	}
	sinks["json.Marshal(Errors())"] = string(b)
	for name, text := range sinks {
		if strings.Contains(text, secret) {
			t.Errorf("%s: %s shows the secret:\n%s", label, name, text)
		}
	}
}

func TestStructuralErrorsDoNotRevealSecrets(t *testing.T) {
	t.Parallel()
	const pw = "hunter2"
	type S struct {
		DB     creds
		Many   []creds
		ByName map[string]creds
		Ptr    *creds
		Key    APIKey `min_length:"100"`
	}
	tests := map[string]map[string]string{
		"invalid json":            {"DB": `{"host": "h", "password": hunter2`},
		"not an object":           {"DB": pw},
		"array for object":        {"DB": `["` + pw + `"]`},
		"wrong type of a member":  {"DB": `{"host":"h","password":["` + pw + `"]}`},
		"number as secret":        {"DB": `{"host":"h","password":{"x":"` + pw + `"}}`},
		"missing member":          {"DB": `{"host":"` + pw + `"}`, "KEY": "long-enough"},
		"slice of objects":        {"DB": `{"password":"p"}`, "MANY": `["` + pw + `"]`},
		"slice invalid json":      {"DB": `{"password":"p"}`, "MANY": `[{"password": ` + pw + `}]`},
		"slice not a list":        {"DB": `{"password":"p"}`, "MANY": `{"password":"` + pw + `"}`},
		"slice element type":      {"DB": `{"password":"p"}`, "MANY": `[{"password": {"v": "` + pw + `"}}]`},
		"map invalid":             {"DB": `{"password":"p"}`, "BY_NAME": `{"a": ` + pw + `}`},
		"map element not object":  {"DB": `{"password":"p"}`, "BY_NAME": `{"a": "` + pw + `"}`},
		"map not object":          {"DB": `{"password":"p"}`, "BY_NAME": pw},
		"pointer not object":      {"DB": `{"password":"p"}`, "PTR": pw},
		"constraint on a Secret":  {"DB": `{"password":"p"}`, "KEY": pw},
		"embedded secret type":    {"DB": `{"password":"p"}`, "KEY": pw},
		"secret list wrong shape": {"DB": `{"password":"p"}`, "MANY": `[[` + `"` + pw + `"]]`},
	}
	for name, env := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, opts := range [][]Option{{Environ(env)}, {Environ(env), NestedDelimiter("__")}} {
				_, err := Load[S](opts...)
				assertNoSecret(t, name, err, pw)
			}
		})
	}
}

func TestStructuralErrorsOfTheNestedDelimiter(t *testing.T) {
	t.Parallel()
	type S struct{ DB creds }
	// DB__PASSWORD is fine, but the JSON in DB is wrong and mentions a value.
	_, err := Load[S](NestedDelimiter("__"), Environ(map[string]string{"DB": "hunter2"}))
	assertNoSecret(t, "delimiter", err, "hunter2")
}

func TestValidateErrorOfAStructWithASecretIsHidden(t *testing.T) {
	t.Parallel()
	type S struct {
		C  credsChecked
		CC credsCustom
	}
	_, err := Load[S](Environ(map[string]string{"C": `{"password":"hunter2"}`, "CC": `{"password":"hunter3"}`}))
	assertNoSecret(t, "validate", err, "hunter2")
	assertNoSecret(t, "validate custom", err, "hunter3")
	errs := err.(*schema.ValidationError).Errors()
	if len(errs) != 2 {
		t.Fatalf("errors = %+v", errs)
	}
	// the type of a CustomError is the program's and stays; its text is hidden
	if errs[0].Type != "value_error" || errs[0].Msg != "Value error, "+masked || errs[0].Ctx["error"] != masked {
		t.Errorf("value_error = %+v", errs[0])
	}
	if errs[1].Type != "weak_password" || errs[1].Msg != masked {
		t.Errorf("custom = %+v", errs[1])
	}
}

func TestValidateErrorWithoutASecretIsShown(t *testing.T) {
	t.Parallel()
	// The hiding applies to types that hold a Secret; others keep pydantic's content.
	_, err := Load[validated](Environ(map[string]string{"MIN": "9", "MAX": "3"}))
	if !strings.Contains(err.Error(), "min must not exceed max") {
		t.Fatalf("err = %v", err)
	}
}

func TestContainsSecret(t *testing.T) {
	t.Parallel()
	type cyc struct {
		Next *cyc
		S    []Secret
	}
	type noSecret struct {
		A int
		B []string
		M map[string]*noSecret
	}
	for _, tt := range []struct {
		v    any
		want bool
	}{
		{Secret{}, true}, {&Secret{}, true}, {[]Secret{}, true}, {map[string]Secret{}, true}, {[2]Secret{}, true},
		{APIKey{}, true}, {creds{}, true}, {[]creds{}, true}, {cyc{}, true}, {noSecret{}, false},
		{"", false}, {0, false}, {map[Secret]int{}, true},
	} {
		if got := containsSecret(reflectTypeOf(tt.v)); got != tt.want {
			t.Errorf("containsSecret(%T) = %v, want %v", tt.v, got, tt.want)
		}
	}
}
