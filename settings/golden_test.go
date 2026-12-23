package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// settings_golden.json is what real pydantic 2.14.4 and Starlette do; see
// testdata/gen_golden.py (regenerating must give the same bytes).
type goldenFile struct {
	Constraints []goldenCase `json:"constraints"`
	JSON        []goldenCase `json:"json"`
	Dotenv      []struct {
		Input  string            `json:"input"`
		Values map[string]string `json:"values"`
	} `json:"dotenv"`
}

type goldenCase struct {
	Go     string            `json:"go"`
	Tags   map[string]string `json:"tags"`
	Input  json.RawMessage   `json:"input"`
	OK     bool              `json:"ok"`
	Errors []struct {
		Type string          `json:"type"`
		Msg  string          `json:"msg"`
		Ctx  json.RawMessage `json:"ctx"`
	} `json:"errors"`
}

func loadGolden(t *testing.T) *goldenFile {
	t.Helper()
	b, err := os.ReadFile("testdata/settings_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g goldenFile
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return &g
}

var goldenTypes = map[string]reflect.Type{
	"int": reflect.TypeFor[int64](), "float64": reflect.TypeFor[float64](), "string": reflect.TypeFor[string](),
	"[]int": reflect.TypeFor[[]int64](), "[]string": reflect.TypeFor[[]string](), "[]float64": reflect.TypeFor[[]float64](),
	"[]bool": reflect.TypeFor[[]bool](), "bool": reflect.TypeFor[bool](),
	"map[string]int": reflect.TypeFor[map[string]int64](), "map[string]string": reflect.TypeFor[map[string]string](),
	"time.Duration": reflect.TypeFor[time.Duration](), "time.Time": reflect.TypeFor[time.Time](),
}

// ctxEqual compares the ctx of a Go error with the one pydantic produced
// (decoded with UseNumber), keeping the difference between an integer and a float
// bound: ge=1 and ge=1.0 are different in pydantic's JSON.
func ctxEqual(got map[string]any, want map[string]json.Number, wantOther map[string]any) bool {
	if len(got) != len(want)+len(wantOther) {
		return false
	}
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			return false
		}
		isFloat := strings.ContainsAny(string(w), ".eE")
		switch v := g.(type) {
		case int:
			if isFloat || strconv.Itoa(v) != string(w) {
				return false
			}
		case int64:
			if isFloat || strconv.FormatInt(v, 10) != string(w) {
				return false
			}
		case float64:
			f, err := w.Float64()
			if !isFloat || err != nil || f != v {
				return false
			}
		default:
			return false
		}
	}
	for k, w := range wantOther {
		if !reflect.DeepEqual(got[k], w) {
			return false
		}
	}
	return true
}

// splitCtx separates the numbers of a decoded ctx from the other values.
func splitCtx(t *testing.T, raw json.RawMessage) (map[string]json.Number, map[string]any) {
	t.Helper()
	nums := map[string]json.Number{}
	other := map[string]any{}
	if len(raw) == 0 || string(raw) == "null" {
		return nums, other
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	for k, v := range m {
		if n, ok := v.(json.Number); ok {
			nums[k] = n
		} else {
			other[k] = v
		}
	}
	return nums, other
}

// replay loads the single field V of type typ with the given tags from env and
// compares with the golden outcome.
func replay(t *testing.T, c *goldenCase, tag string, env string) {
	t.Helper()
	gt, ok := goldenTypes[c.Go]
	if !ok {
		t.Fatalf("unknown type %q", c.Go)
	}
	st := reflect.StructOf([]reflect.StructField{{Name: "V", Type: gt, Tag: reflect.StructTag(tag)}})
	_, err := loadType(st, []Option{Environ(map[string]string{"V": env})})
	label := fmt.Sprintf("%s %s input %s", c.Go, tag, c.Input)
	if c.OK {
		if err != nil {
			t.Errorf("%s: unexpected error: %v", label, err)
		}
		return
	}
	ve, isVE := err.(*schema.ValidationError)
	if !isVE {
		t.Errorf("%s: want errors %v, got %v", label, c.Errors, err)
		return
	}
	got := ve.Errors()
	if len(got) != len(c.Errors) {
		t.Errorf("%s: got %d errors %+v, want %+v", label, len(got), got, c.Errors)
		return
	}
	for i, w := range c.Errors {
		g := got[i]
		nums, other := splitCtx(t, w.Ctx)
		if g.Type != w.Type || g.Msg != w.Msg || !ctxEqual(g.Ctx, nums, other) {
			t.Errorf("%s: error %d = {%s %q %#v}, want {%s %q %s}", label, i, g.Type, g.Msg, g.Ctx, w.Type, w.Msg, w.Ctx)
		}
	}
}

// tagString writes struct tags in a stable order.
func tagString(tags map[string]string) string {
	var parts []string
	for _, k := range []string{"multiple_of", "le", "lt", "ge", "gt", "min_length", "max_length", "pattern"} {
		if v, ok := tags[k]; ok {
			parts = append(parts, fmt.Sprintf("%s:%q", k, v))
		}
	}
	return strings.Join(parts, " ")
}

func TestGoldenConstraints(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	if len(g.Constraints) < 900 {
		t.Fatalf("only %d cases", len(g.Constraints))
	}
	for i := range g.Constraints {
		c := &g.Constraints[i]
		// a string input is the text of the variable; a list or a dict is its JSON
		env := string(c.Input)
		if len(c.Input) > 0 && c.Input[0] == '"' {
			if err := json.Unmarshal(c.Input, &env); err != nil {
				t.Fatal(err)
			}
		}
		replay(t, c, tagString(c.Tags), env)
	}
}

// JSON scalars inside lists and maps: pydantic-settings parses the variable as
// JSON and validates the value in Python mode.
func TestGoldenJSONElements(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	if len(g.JSON) < 140 {
		t.Fatalf("only %d cases", len(g.JSON))
	}
	for i := range g.JSON {
		c := &g.JSON[i]
		var text string
		if err := json.Unmarshal(c.Input, &text); err != nil {
			t.Fatal(err)
		}
		replay(t, c, "", text)
	}
}

// The text of a .env file is parsed as Starlette's Config._read_file does
// (the inputs where Load deliberately differs are not in the golden).
func TestGoldenDotenv(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	if len(g.Dotenv) < 400 {
		t.Fatalf("only %d cases", len(g.Dotenv))
	}
	for _, c := range g.Dotenv {
		got := ParseDotenv([]byte(c.Input))
		if !maps.Equal(got, c.Values) {
			t.Errorf("ParseDotenv(%q) = %q, want %q", c.Input, got, c.Values)
		}
	}
}
