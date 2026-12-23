package golden

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// object is a decoded JSON object that remembers key order.
type object struct {
	keys []string
	vals map[string]any
}

// parse decodes one JSON document. Objects become *object, arrays []any,
// numbers json.Number; trailing data is an error.
func parse(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := parseValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("unexpected data after top-level value")
	}
	return v, nil
}

func parseValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return tok, nil // string, json.Number, bool or nil
	}
	switch d {
	case '{':
		o := &object{vals: map[string]any{}}
		for dec.More() {
			kt, err := dec.Token()
			if err != nil {
				return nil, err
			}
			k := kt.(string)
			v, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			if _, dup := o.vals[k]; !dup {
				o.keys = append(o.keys, k)
			}
			o.vals[k] = v
		}
		if _, err := dec.Token(); err != nil { // '}'
			return nil, err
		}
		return o, nil
	case '[':
		arr := []any{}
		for dec.More() {
			v, err := parseValue(dec)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		if _, err := dec.Token(); err != nil { // ']'
			return nil, err
		}
		return arr, nil
	}
	return nil, fmt.Errorf("unexpected delimiter %v", d)
}

// CompareJSON compares two JSON documents semantically (object key order is
// ignored, numbers are compared by value) and returns one message per
// difference. want is the golden document, got the actual one. A nil result
// means they are equal.
func CompareJSON(want, got []byte) []string { return compareJSON(want, got, false, nil) }

// CompareOpenAPI is CompareJSON plus a check that every object has its keys in
// the same order as in want. FastAPI emits OpenAPI keys in a fixed order
// (CLAUDE.md section 10), so a different order is a difference.
func CompareOpenAPI(want, got []byte) []string { return compareJSON(want, got, true, nil) }

// CompareOrderedExcept is CompareOpenAPI, except that the key order of the
// objects at (or below) the paths in unordered is not compared. A path is
// written like the paths in the messages, with "[*]" for any array index:
// "$.detail[*].input".
func CompareOrderedExcept(want, got []byte, unordered []string) []string {
	return compareJSON(want, got, true, unordered)
}

// indexRE matches an array index in a path of a message.
var indexRE = regexp.MustCompile(`\[\d+\]`)

// orderIgnored reports whether the key order of the object at path is not
// compared because of one of the patterns.
func orderIgnored(path string, patterns []string) bool {
	if len(patterns) == 0 {
		return false
	}
	norm := indexRE.ReplaceAllString(path, "[*]")
	for _, p := range patterns {
		if norm == p || strings.HasPrefix(norm, p+".") || strings.HasPrefix(norm, p+"[") {
			return true
		}
	}
	return false
}

func compareJSON(want, got []byte, ordered bool, unordered []string) []string {
	w, err := parse(want)
	if err != nil {
		return []string{"want: invalid JSON: " + err.Error()}
	}
	g, err := parse(got)
	if err != nil {
		return []string{"got: invalid JSON: " + err.Error()}
	}
	var diffs []string
	diffValue("$", w, g, ordered, unordered, &diffs)
	return diffs
}

func diffValue(path string, w, g any, ordered bool, unordered []string, out *[]string) {
	add := func(format string, args ...any) { *out = append(*out, path+": "+fmt.Sprintf(format, args...)) }
	switch wv := w.(type) {
	case *object:
		gv, ok := g.(*object)
		if !ok {
			add("want %s, got %s", short(w), short(g))
			return
		}
		sameKeys := len(wv.keys) == len(gv.keys)
		for _, k := range wv.keys {
			cp := path + "." + k
			child, present := gv.vals[k]
			if !present {
				sameKeys = false
				*out = append(*out, cp+": missing in got (want "+short(wv.vals[k])+")")
				continue
			}
			diffValue(cp, wv.vals[k], child, ordered, unordered, out)
		}
		for _, k := range gv.keys {
			if _, present := wv.vals[k]; !present {
				sameKeys = false
				*out = append(*out, path+"."+k+": unexpected in got ("+short(gv.vals[k])+")")
			}
		}
		if ordered && sameKeys && !slices.Equal(wv.keys, gv.keys) && !orderIgnored(path, unordered) {
			add("key order: want %v, got %v", wv.keys, gv.keys)
		}
	case []any:
		gv, ok := g.([]any)
		if !ok {
			add("want %s, got %s", short(w), short(g))
			return
		}
		if len(wv) != len(gv) {
			add("array length: want %d, got %d", len(wv), len(gv))
		}
		for i := 0; i < min(len(wv), len(gv)); i++ {
			diffValue(path+"["+strconv.Itoa(i)+"]", wv[i], gv[i], ordered, unordered, out)
		}
	case json.Number:
		gv, ok := g.(json.Number)
		if !ok || !numEqual(wv, gv) {
			add("want %s, got %s", short(w), short(g))
		}
	default: // string, bool, nil
		if w != g {
			add("want %s, got %s", short(w), short(g))
		}
	}
}

func numEqual(a, b json.Number) bool {
	if a == b {
		return true
	}
	ra, ok1 := new(big.Rat).SetString(string(a))
	rb, ok2 := new(big.Rat).SetString(string(b))
	return ok1 && ok2 && ra.Cmp(rb) == 0
}

// short renders a decoded value for a diff message.
func short(v any) string {
	var s string
	switch t := v.(type) {
	case *object:
		s = "object{" + strings.Join(t.keys, ",") + "}"
	case []any:
		s = "array[" + strconv.Itoa(len(t)) + "]"
	case json.Number:
		s = string(t)
	default:
		b, _ := json.Marshal(v)
		s = string(b)
	}
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}

// sortedKeys returns the keys of m in ascending order.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
