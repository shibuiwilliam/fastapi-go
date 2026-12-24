package analyzer

import (
	"strings"
	"unicode"
)

// snakeCase converts a Go identifier to snake_case the way the framework derives
// the name of a parameter ("ItemID" -> "item_id", "HTTPServer" -> "http_server",
// "TraceIDs" -> "trace_ids"; internal/reflectx.SnakeCase).
func snakeCase(s string) string {
	if s == "" {
		return ""
	}
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s) + 4)
	for i, r := range rs {
		if unicode.IsUpper(r) && i > 0 {
			prev := rs[i-1]
			boundary := false
			switch {
			case unicode.IsLower(prev) || unicode.IsDigit(prev):
				boundary = true
			case unicode.IsUpper(prev) && i+1 < len(rs) && unicode.IsLower(rs[i+1]):
				// The end of an acronym, except for its plural: a single "s"
				// that ends the word keeps the acronym whole.
				plural := rs[i+1] == 's' && (i+2 == len(rs) || unicode.IsUpper(rs[i+2]) || unicode.IsDigit(rs[i+2]))
				boundary = !plural
			}
			if boundary {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// placeholders returns the names of the {name} and {name:convertor} placeholders of
// a route path, in order, without duplicates.
func placeholders(path string) []string {
	var out []string
	seen := map[string]bool{}
	for {
		i := strings.IndexByte(path, '{')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(path[i:], '}')
		if j < 0 {
			return out
		}
		name, _, _ := strings.Cut(path[i+1:i+j], ":")
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
		path = path[i+j+1:]
	}
}
