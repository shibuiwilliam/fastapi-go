package schema

import (
	"strings"
	"testing"
)

type setDefaults struct {
	Tags  Set[string]  `json:"tags" default:"[]"`
	Some  Set[int]     `json:"some" default:"[3,1,2]"`
	Ptr   *Set[string] `json:"ptr" default:"[\"x\"]"`
	Plain []string     `json:"plain" default:"[]"`
}

// The default tag of a Set member is a JSON array like that of a slice: the JSON
// Schema shows it (pydantic: set[str] = set() has "default": []) and
// exclude_defaults compares with it.
func TestSetDefaultTag(t *testing.T) {
	t.Parallel()
	got := schemaText(t, compileT[setDefaults](t), ModeValidation)
	for _, want := range []string{
		`"tags":{"default":[],"items":{"type":"string"},"title":"Tags","type":"array","uniqueItems":true}`,
		`"some":{"default":[1,2,3],"items":{"type":"integer"},"title":"Some","type":"array","uniqueItems":true}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("schema lacks %s\n%s", want, got)
		}
	}
	if !strings.Contains(got, `"default":["x"]`) {
		t.Errorf("a pointer to a set has no default: %s", got)
	}
	if got := mustDump(t, setDefaults{Tags: Set[string]{}, Some: NewSet(1, 2, 3), Plain: []string{}}, ExcludeDefaults(true)); got != `{"ptr":null}` {
		t.Errorf("exclude_defaults: %s", got)
	}
}
