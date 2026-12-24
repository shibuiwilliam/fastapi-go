package exec

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// inspect formats a value for an error message (graphql-js inspect;
// docs/design/graphql.md 8.9). The value is shown as compact JSON, cut the way
// graphql-js cuts it so that an error cannot be larger than the input that caused
// it by much: a string is cut at inspectMaxString bytes, a list or an object shows
// its first inspectMaxItems items, containers nested deeper than inspectMaxDepth are
// "[Array]" and "[Object]", and the whole text stops growing at inspectBudget
// bytes. The error of a variable repeats the value once for each error (up to 50),
// so without these limits a megabyte of input is a fifty-megabyte response.
const (
	inspectMaxString = 100
	inspectMaxItems  = 10
	inspectMaxDepth  = 2
	inspectBudget    = 512
)

func inspect(v any) string {
	var b strings.Builder
	inspectValue(&b, v, 0)
	return b.String()
}

// clip cuts a string that a message quotes (a name that the client chose).
func clip(s string) string {
	if len(s) <= inspectMaxString {
		return s
	}
	return cutUTF8(s, inspectMaxString) + "..."
}

// cutUTF8 returns the longest prefix of s of at most n bytes that ends on a rune
// boundary.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func inspectValue(b *strings.Builder, v any, depth int) {
	if b.Len() >= inspectBudget {
		b.WriteString("...")
		return
	}
	switch x := v.(type) {
	case string:
		if len(x) > inspectMaxString {
			q := jsonx.AppendString(nil, cutUTF8(x, inspectMaxString))
			b.Write(q[:len(q)-1])
			b.WriteString(`..."`)
			return
		}
		b.Write(jsonx.AppendString(nil, x))
	case []any:
		if depth > inspectMaxDepth {
			b.WriteString("[Array]")
			return
		}
		b.WriteByte('[')
		for i, item := range x {
			if i >= inspectMaxItems || b.Len() >= inspectBudget {
				fmt.Fprintf(b, ",... %d more items", len(x)-i)
				break
			}
			if i > 0 {
				b.WriteByte(',')
			}
			inspectValue(b, item, depth+1)
		}
		b.WriteByte(']')
	case *jsonx.Object:
		if x == nil {
			b.WriteString("null")
			return
		}
		if depth > inspectMaxDepth {
			b.WriteString("[Object]")
			return
		}
		inspectEntries(b, x.Len(), depth, func(yield func(string, any) bool) {
			for k, v := range x.All() {
				if !yield(k, v) {
					return
				}
			}
		})
	case map[string]any:
		if depth > inspectMaxDepth {
			b.WriteString("[Object]")
			return
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		inspectEntries(b, len(x), depth, func(yield func(string, any) bool) {
			for _, k := range keys {
				if !yield(k, x[k]) {
					return
				}
			}
		})
	default:
		s, err := jsonx.Marshal(v)
		var out string
		if err != nil {
			out = fmt.Sprint(v)
		} else {
			out = string(s)
		}
		if len(out) > inspectBudget {
			out = cutUTF8(out, inspectBudget) + "..."
		}
		b.WriteString(out)
	}
}

func inspectEntries(b *strings.Builder, n, depth int, each func(yield func(string, any) bool)) {
	b.WriteByte('{')
	i := 0
	each(func(k string, v any) bool {
		if i >= inspectMaxItems || b.Len() >= inspectBudget {
			fmt.Fprintf(b, ",... %d more properties", n-i)
			return false
		}
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jsonx.AppendString(nil, clip(k)))
		b.WriteByte(':')
		inspectValue(b, v, depth+1)
		i++
		return true
	})
	b.WriteByte('}')
}
