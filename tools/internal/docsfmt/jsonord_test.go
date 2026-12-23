package docsfmt

import (
	"strings"
	"testing"
)

func TestJSONKeepsOrderAndNumberSpelling(t *testing.T) {
	t.Parallel()
	in := `{"name":"Foo","price":50.0,"big":12345678901234567890,"exp":1e3,"t":true,"n":null,"list":[1,{"a":"é<>&"}],"empty":{},"e2":[]}`
	v, err := ParseJSON([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if got := CompactJSON(v); got != in {
		t.Errorf("compact:\n%s\nwant\n%s", got, in)
	}
	pretty := FormatJSON(v)
	for _, want := range []string{"{\n    \"name\": \"Foo\",\n    \"price\": 50.0,", "\"big\": 12345678901234567890", "\"exp\": 1e3", "\"empty\": {}", "\"e2\": []", "\"a\": \"é<>&\"", "        1,\n"} {
		if !strings.Contains(pretty, want) {
			t.Errorf("pretty output lacks %q:\n%s", want, pretty)
		}
	}
	if strings.Index(pretty, `"name"`) > strings.Index(pretty, `"price"`) {
		t.Errorf("key order changed")
	}
}

func TestParseJSONErrors(t *testing.T) {
	t.Parallel()
	for _, bad := range []string{"", "{", `{"a":}`, `[1,2`, `{"a":1} x`, `nul`} {
		if _, err := ParseJSON([]byte(bad)); err == nil {
			t.Errorf("ParseJSON(%q) must fail", bad)
		}
	}
	if _, err := ParseJSON([]byte(strings.Repeat("[", 5000) + strings.Repeat("]", 5000))); err == nil {
		t.Errorf("deeply nested JSON must fail")
	}
}

func TestSelectJSON(t *testing.T) {
	t.Parallel()
	doc, _ := ParseJSON([]byte(`{"components":{"schemas":{"Item":{"type":"object","properties":{"tags":{"type":"array"}}}}},"paths":{"/items/{id}":{"get":{"x":[10,20]}},"/v1.0/a":{"k":1}}}`))
	cases := map[string]string{
		"$.components.schemas.Item.properties.tags": `{"type":"array"}`,
		"$.paths./items/{id}.get.x[1]":              `20`,
		"$.paths['/v1.0/a'].k":                      `1`,
		"$":                                         "",
	}
	for p, want := range cases {
		got, err := SelectJSON(doc, p)
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if want != "" && CompactJSON(got) != want {
			t.Errorf("%s = %s, want %s", p, CompactJSON(got), want)
		}
	}
	for _, bad := range []string{"components", "$.nope", "$.components.schemas[0]", "$.paths./items/{id}.get.x[5]", "$.components..a", "$[", "$[x]", "$.components.schemas.Item.type.deeper"} {
		if _, err := SelectJSON(doc, bad); err == nil {
			t.Errorf("SelectJSON(%q) must fail", bad)
		}
	}
}
