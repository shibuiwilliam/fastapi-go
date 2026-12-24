package model

import (
	"net/netip"
	"net/url"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// ToCamel is Strawberry's to_camel_case: split at "_", keep the first word,
// capitalise the first letter of the others and lower-case the rest. An empty
// word between two underscores stays an "_".
func ToCamel(s string) string {
	if !strings.Contains(s, "_") {
		return s
	}
	parts := strings.Split(s, "_")
	var b strings.Builder
	b.WriteString(parts[0])
	for _, p := range parts[1:] {
		if p == "" {
			b.WriteByte('_')
			continue
		}
		r, n := utf8.DecodeRuneInString(p)
		b.WriteRune(unicode.ToTitle(r))
		b.WriteString(strings.ToLower(p[n:]))
	}
	return b.String()
}

// ValidName reports whether s is a GraphQL name that a schema may define:
// /^[_A-Za-z][_0-9A-Za-z]*$/ and not starting with "__" (reserved for
// introspection).
func ValidName(s string) bool {
	if s == "" || strings.HasPrefix(s, "__") {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

func qualName(t reflect.Type) string { return t.PkgPath() + "." + t.Name() }

// knownScalars maps the qualified name of a Go type to its GraphQL scalar
// (docs/design/graphql.md §8.3.2). It is read-only after init.
var knownScalars = map[string]string{
	qualName(reflect.TypeFor[time.Time]()):        "DateTime",
	qualName(reflect.TypeFor[time.Duration]()):    "Duration",
	qualName(reflect.TypeFor[schema.Date]()):      "Date",
	qualName(reflect.TypeFor[schema.TimeOfDay]()): "Time",
	qualName(reflect.TypeFor[schema.UUID]()):      "UUID",
	qualName(reflect.TypeFor[netip.Addr]()):       "IPAddress",
	qualName(reflect.TypeFor[netip.Prefix]()):     "IPNetwork",
	qualName(reflect.TypeFor[url.URL]()):          "URL",
	qualName(reflect.TypeFor[schema.HTTPURL]()):   "URL",
	qualName(reflect.TypeFor[schema.AnyURL]()):    "URL",
	qualName(reflect.TypeFor[schema.Email]()):     "String",
	"encoding/json.RawMessage":                    "JSON",
}

var predeclared = map[string]string{
	"bool": "Boolean", "string": "String",
	"int": "Int", "int8": "Int", "int16": "Int", "int32": "Int", "int64": "Int",
	"uint": "Int", "uint8": "Int", "uint16": "Int", "uint32": "Int", "uint64": "Int",
	"byte": "Int", "rune": "Int", "uintptr": "Int",
	"float32": "Float", "float64": "Float",
	"any": "JSON", "interface {}": "JSON",
}

// defName returns the GraphQL name of a named Go type. A generic instance is
// named the Strawberry way (docs/design/schema-naming.md is the JSON Schema
// counterpart): the names of the type arguments first, then the type's own name,
// so Page[Item] is ItemPage, Page[[]Item] is ItemListPage, Page[*Item] is
// ItemOptionalPage and Edge[int] is IntEdge. idType is the Go type of ID. The
// result is empty when t has no name; it may not be a valid name (the caller
// checks).
func defName(t reflect.Type, idType reflect.Type) string {
	n := t.Name()
	if n == "" {
		return ""
	}
	idQual := ""
	if idType != nil {
		idQual = qualName(idType)
	}
	return genericName(n, idQual)
}

// genericName names "Page[pkg.Item,[]pkg.Other]" (a reflect type name).
func genericName(n, idQual string) string {
	i := strings.IndexByte(n, '[')
	if i <= 0 || !strings.HasSuffix(n, "]") {
		return n
	}
	var b strings.Builder
	for _, a := range splitArgs(n[i+1 : len(n)-1]) {
		b.WriteString(argName(a, idQual))
	}
	b.WriteString(n[:i])
	return b.String()
}

// argName names one type argument as reflect prints it.
func argName(s, idQual string) string {
	switch {
	case strings.HasPrefix(s, "*"):
		return argName(s[1:], idQual) + "Optional"
	case strings.HasPrefix(s, "[]"):
		return argName(s[2:], idQual) + "List"
	case strings.HasPrefix(s, "map["):
		return "JSON"
	case strings.HasPrefix(s, "["): // [N]T
		if j := strings.IndexByte(s, ']'); j > 0 {
			return argName(s[j+1:], idQual) + "List"
		}
	}
	if v, ok := predeclared[s]; ok {
		return v
	}
	base := s
	if j := strings.IndexByte(s, '['); j > 0 && strings.HasSuffix(s, "]") {
		base = s[:j]
	}
	qual := base
	_, name := splitQualified(base)
	if v, ok := knownScalars[qual]; ok {
		return v
	}
	if idQual != "" && qual == idQual {
		return "ID"
	}
	if base != s {
		return genericName(name+s[len(base):], idQual)
	}
	return name
}

// splitQualified splits "github.com/x/m.Item" into package path and name. The
// linker writes a dot in the last path element as %2e, so the first dot after
// the last slash separates them.
func splitQualified(s string) (pkg, name string) {
	slash := strings.LastIndexByte(s, '/')
	dot := strings.IndexByte(s[slash+1:], '.')
	if dot < 0 {
		return "", s
	}
	dot += slash + 1
	return strings.ReplaceAll(s[:dot], "%2e", "."), s[dot+1:]
}

// splitArgs splits "a,[]b,map[c]d" at the commas outside brackets.
func splitArgs(s string) []string {
	var out []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	return append(out, strings.TrimSpace(s[start:]))
}
