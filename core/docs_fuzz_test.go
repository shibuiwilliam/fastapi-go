package core

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// FuzzDocsJSON: whatever JSON a Swagger UI parameter holds, the block that is written into
// the <script> element has no "<", ">" or "&" (so it can neither close the element nor open
// a comment), no raw line terminator, only printable ASCII, and it reads back as the same
// value.
func FuzzDocsJSON(f *testing.F) {
	for _, s := range []string{
		`"</script><script>alert(1)</script>"`, `{"a":[1,2.5,null,true]}`, `"  "`, `1e400`,
		`"<!--"`, `{"<":"&"}`, `"😀"`, `[[[[[]]]]]`, `-0.0`, `123456789012345678901234567890`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		dec := json.NewDecoder(strings.NewReader(in))
		dec.UseNumber()
		var v any
		if err := dec.Decode(&v); err != nil {
			t.Skip()
		}
		block, err := swaggerParametersBlock(map[string]any{"k": v})
		if err != nil {
			// A number that float64 cannot hold, or too deep: reported, not written.
			return
		}
		for _, r := range block {
			if r > 0x7e || (r < 0x20 && r != '\n') || r == '<' || r == '>' || r == '&' {
				t.Fatalf("the block has %q: %s", r, block)
			}
		}
		html, err := SwaggerUIHTML(SwaggerUIConfig{Title: "t", Parameters: map[string]any{"k": v}, InitOAuth: map[string]any{"k": v}})
		if err != nil {
			t.Fatalf("SwaggerUIHTML: %v", err)
		}
		if n := strings.Count(html.Content, "</script"); n != 2 {
			t.Fatalf("%d closing script tags: %s", n, html.Content)
		}
		if n := strings.Count(html.Content, "<!--"); n != 1 { // the template's own comment
			t.Fatalf("%d comments: %s", n, html.Content)
		}
		// Read the member back: `"k": <value>,\n` is the last line of the block.
		lines := strings.Split(strings.TrimSuffix(block, ",\n"), "\n")
		last := lines[len(lines)-1]
		var gotK struct {
			K any `json:"k"`
		}
		d2 := json.NewDecoder(strings.NewReader("{" + last + "}"))
		d2.UseNumber()
		if err := d2.Decode(&gotK); err != nil {
			// Python-style NaN and Infinity are JavaScript, not JSON: only 1e400 gives them.
			if strings.Contains(last, "Infinity") || strings.Contains(last, "NaN") {
				return
			}
			t.Fatalf("the member does not read back: %v\n%s", err, last)
		}
		if !jsonSame(gotK.K, v) {
			t.Fatalf("read back %#v, want %#v", gotK.K, v)
		}
	})
}

// jsonSame compares two decoded values, with numbers by value (1 and 1.0 are the same).
func jsonSame(a, b any) bool {
	an, aok := a.(json.Number)
	bn, bok := b.(json.Number)
	if aok && bok {
		af, e1 := an.Float64()
		bf, e2 := bn.Float64()
		if e1 != nil || e2 != nil { // out of range for float64 (1e400): the text must be the same
			return an == bn
		}
		return af == bf
	}
	return reflect.DeepEqual(a, b) || deepNumbers(a, b)
}

func deepNumbers(a, b any) bool {
	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !jsonSame(x[i], y[i]) {
				return false
			}
		}
		return true
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for k, v := range x {
			if !jsonSame(v, y[k]) {
				return false
			}
		}
		return true
	}
	return false
}

// FuzzDocsEscapes: a title and a URL never add an element to the page.
func FuzzDocsEscapes(f *testing.F) {
	for _, s := range []string{"</title><script>", "'; alert(1); '", "\"><img src=x>", "\u2028", "&amp;"} {
		f.Add(s, s)
	}
	f.Fuzz(func(t *testing.T, title, url string) {
		sw, err := SwaggerUIHTML(SwaggerUIConfig{OpenAPIURL: url, Title: title, OAuth2RedirectURL: url, SwaggerJSURL: url, SwaggerCSSURL: url, SwaggerFaviconURL: url})
		if err != nil {
			t.Fatal(err)
		}
		rd := ReDocHTML(ReDocConfig{OpenAPIURL: url, Title: title, ReDocJSURL: url, ReDocFaviconURL: url})
		for name, html := range map[string]string{"swagger": sw.Content, "redoc": rd.Content} {
			if n := strings.Count(html, "<script"); n != strings.Count(html, "</script>") || n > 2 {
				t.Fatalf("%s: %d <script, %d </script>:\n%s", name, n, strings.Count(html, "</script>"), html)
			}
			if strings.Count(html, "<title>") != 1 || strings.Count(html, "</title>") != 1 {
				t.Fatalf("%s: the title was broken:\n%s", name, html)
			}
			if strings.Contains(html, "<img") {
				t.Fatalf("%s: injected markup:\n%s", name, html)
			}
		}
	})
}
