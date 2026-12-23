package docsfmt

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// JSONObject is a decoded JSON object that remembers the order of its keys.
// The documentation shows golden responses as they are: key order and number
// spellings ("50.0") are part of the output (docs/design/public-docs.md
// section 4.4).
type JSONObject struct {
	Keys []string
	Vals map[string]any
}

// Get returns the value of key.
func (o *JSONObject) Get(key string) (any, bool) {
	v, ok := o.Vals[key]
	return v, ok
}

// ParseJSON decodes one JSON document. Objects become *JSONObject, arrays
// []any, numbers json.Number (the original text), strings string, booleans
// bool and null nil. Trailing data is an error.
func ParseJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseJSONValue(dec, 0)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after the top-level JSON value")
	}
	return v, nil
}

const maxJSONDepth = 1000

func parseJSONValue(dec *json.Decoder, depth int) (any, error) {
	if depth > maxJSONDepth {
		return nil, fmt.Errorf("JSON is nested deeper than %d levels", maxJSONDepth)
	}
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return tok, nil
	}
	switch d {
	case '{':
		o := &JSONObject{Vals: map[string]any{}}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k, _ := kt.(string)
			v, err := parseJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			if _, dup := o.Vals[k]; !dup {
				o.Keys = append(o.Keys, k)
			}
			o.Vals[k] = v
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return o, nil
	case '[':
		arr := []any{}
		for dec.More() {
			v, err := parseJSONValue(dec, depth+1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		if _, err := dec.Token(); err != nil {
			return nil, err
		}
		return arr, nil
	}
	return nil, fmt.Errorf("unexpected delimiter %v", d)
}

// FormatJSON renders v with an indent of four spaces, keys in their original
// order, numbers as written and non-ASCII text unescaped.
func FormatJSON(v any) string {
	var b strings.Builder
	writeJSON(&b, v, 0, true)
	return b.String()
}

// CompactJSON renders v on one line without spaces.
func CompactJSON(v any) string {
	var b strings.Builder
	writeJSON(&b, v, 0, false)
	return b.String()
}

func writeJSON(b *strings.Builder, v any, level int, pretty bool) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case json.Number:
		b.WriteString(x.String())
	case string:
		b.WriteString(quoteJSON(x))
	case []any:
		if len(x) == 0 {
			b.WriteString("[]")
			return
		}
		b.WriteByte('[')
		for i, e := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			newline(b, level+1, pretty)
			writeJSON(b, e, level+1, pretty)
		}
		newline(b, level, pretty)
		b.WriteByte(']')
	case *JSONObject:
		if len(x.Keys) == 0 {
			b.WriteString("{}")
			return
		}
		b.WriteByte('{')
		for i, k := range x.Keys {
			if i > 0 {
				b.WriteByte(',')
			}
			newline(b, level+1, pretty)
			b.WriteString(quoteJSON(k))
			b.WriteByte(':')
			if pretty {
				b.WriteByte(' ')
			}
			writeJSON(b, x.Vals[k], level+1, pretty)
		}
		newline(b, level, pretty)
		b.WriteByte('}')
	default:
		fmt.Fprintf(b, "%v", x)
	}
}

func newline(b *strings.Builder, level int, pretty bool) {
	if !pretty {
		return
	}
	b.WriteByte('\n')
	for i := 0; i < level; i++ {
		b.WriteString("    ")
	}
}

func quoteJSON(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		return `""`
	}
	return strings.TrimSuffix(buf.String(), "\n")
}

// PathStep is one step of a JSONPath: a key or an array index.
type PathStep struct {
	Key   string
	Index int
	IsIdx bool
}

// ParseJSONPath parses the subset of JSONPath that known_openapi_diffs uses:
// "$", ".key" and "[n]". As an extension, "['key']" selects a key that contains
// a dot or a bracket. A ".key" extends to the next "." or "[" (so
// "/items/{item_id}" is a valid key).
func ParseJSONPath(p string) ([]PathStep, error) {
	if !strings.HasPrefix(p, "$") {
		return nil, fmt.Errorf("JSONPath %q must start with $", p)
	}
	var steps []PathStep
	rest := p[1:]
	for rest != "" {
		switch rest[0] {
		case '.':
			rest = rest[1:]
			i := strings.IndexAny(rest, ".[")
			if i < 0 {
				i = len(rest)
			}
			if i == 0 {
				return nil, fmt.Errorf("JSONPath %q has an empty key", p)
			}
			steps = append(steps, PathStep{Key: rest[:i]})
			rest = rest[i:]
		case '[':
			end := strings.IndexByte(rest, ']')
			if end < 0 {
				return nil, fmt.Errorf("JSONPath %q has an unclosed [", p)
			}
			inner := rest[1:end]
			if len(inner) >= 2 && inner[0] == '\'' && inner[len(inner)-1] == '\'' {
				steps = append(steps, PathStep{Key: inner[1 : len(inner)-1]})
			} else {
				n := 0
				if inner == "" {
					return nil, fmt.Errorf("JSONPath %q has an empty []", p)
				}
				for _, c := range inner {
					if c < '0' || c > '9' {
						return nil, fmt.Errorf("JSONPath %q: [%s] is not an index", p, inner)
					}
					n = n*10 + int(c-'0')
					if n > 1<<30 {
						return nil, fmt.Errorf("JSONPath %q: index is too large", p)
					}
				}
				steps = append(steps, PathStep{Index: n, IsIdx: true})
			}
			rest = rest[end+1:]
		default:
			return nil, fmt.Errorf("JSONPath %q: unexpected %q", p, rest[:1])
		}
	}
	return steps, nil
}

// SelectJSON returns the part of v at path.
func SelectJSON(v any, path string) (any, error) {
	steps, err := ParseJSONPath(path)
	if err != nil {
		return nil, err
	}
	cur := v
	walked := "$"
	for _, s := range steps {
		if s.IsIdx {
			arr, ok := cur.([]any)
			if !ok {
				return nil, fmt.Errorf("%s is not an array (path %s)", walked, path)
			}
			if s.Index >= len(arr) {
				return nil, fmt.Errorf("%s has %d items; index %d does not exist (path %s)", walked, len(arr), s.Index, path)
			}
			cur = arr[s.Index]
			walked += fmt.Sprintf("[%d]", s.Index)
			continue
		}
		obj, ok := cur.(*JSONObject)
		if !ok {
			return nil, fmt.Errorf("%s is not an object (path %s)", walked, path)
		}
		next, ok := obj.Vals[s.Key]
		if !ok {
			return nil, fmt.Errorf("%s has no key %q (keys: %s) (path %s)", walked, s.Key, strings.Join(firstN(obj.Keys, 8), ", "), path)
		}
		cur = next
		walked += "." + s.Key
	}
	return cur, nil
}

func firstN(ss []string, n int) []string {
	if len(ss) <= n {
		return ss
	}
	return append(append([]string{}, ss[:n]...), "...")
}
