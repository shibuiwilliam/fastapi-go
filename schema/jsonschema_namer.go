package schema

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

// Namer decides how the JSON Schema generator names a model or an enum: its title
// and the strings its $defs key is made of. The naming rules are decision P1-14,
// written down in docs/design/schema-naming.md; DefaultNamer implements them and this
// interface is where an application changes them.
//
// The generator builds the candidates for the key of a definition from the two
// names, as pydantic's get_defs_ref does, normalising them (every character
// outside [a-zA-Z0-9.-_] becomes "_", then "." becomes "__"):
//
//	ShortName                 Item
//	ShortName-Input/-Output   Item-Input
//	QualifiedName             main__Item        (the types with this name are told apart below)
//	QualifiedName-Input/...   main__Item-Input
//	QualifiedName__N          main__Item__1     (N: the order the types with this name were met)
//	QualifiedName-Input__N    main__Item-Input__1
//
// and takes the first candidate that stands for one schema only. A short name that
// two different models share is therefore dropped for both of them.
type Namer interface {
	// Title is the title of the model (pydantic: cls.__name__; "Page[Item]" for a
	// generic model). A Config title tag wins over it.
	Title(t *Type) string
	// ShortName is the first candidate of the definition key: the name without the
	// package, with the type arguments of a generic type joined by "," ("Page[Item]").
	ShortName(t *Type) string
	// QualifiedName is the name with the package ("pkg.Page[Item]"). Distinct types
	// must give distinct strings, or the generator tells them apart by the order it
	// meets them.
	QualifiedName(t *Type) string
}

// DefaultNamer is the naming of decision P1-14 (docs/design/schema-naming.md):
// pydantic's rules with Go types in place of Python classes.
//
//   - A model or enum is its Go type name: Item. Its title is the same.
//   - An instantiated generic is named like a parametrized pydantic model:
//     Page[Item] (title) and Page_Item_ (key), Pair[str, Item] and Pair_str_Item_.
//     The type arguments are shown the Python way, so that a schema ported from
//     FastAPI keeps its names: string is str, the integer types int, float32 and
//     float64 float, []T list[T], map[K]V dict[K, V], *T and Opt[T]
//     Union[T, NoneType], Set[T] set[T], time.Time datetime, time.Duration
//     timedelta, Date date, TimeOfDay time. A type declared in a function loses
//     the "·N" suffix reflect gives it and an unnamed struct is "struct" (the
//     qualified name keeps both, which tell such types apart).
//   - Types with the same name in different packages are qualified with the import
//     path: github.com/x/a.Item is github__com_x_a__Item. Package maps the path to
//     something shorter if the application wants that. The type arguments of a
//     generic type are qualified too (Page[github.com/x/a.Item]), so Page[a.Item]
//     and Page[b.Item] have different qualified names and their numbering does not
//     depend on the order they are met (pydantic leaves the arguments unqualified
//     and numbers such types in that order).
type DefaultNamer struct {
	// Package maps an import path to the package part of a qualified name. The
	// default is the path itself.
	Package func(pkgPath string) string
}

// Title implements Namer.
func (n DefaultNamer) Title(t *Type) string { return n.format(t.Name, false, ", ") }

// ShortName implements Namer.
func (n DefaultNamer) ShortName(t *Type) string { return n.format(t.Name, false, ",") }

// QualifiedName implements Namer.
func (n DefaultNamer) QualifiedName(t *Type) string { return n.format(t.Name, true, ",") }

func (n DefaultNamer) format(tn TypeName, qualify bool, sep string) string {
	base := tn.Name
	var pkg func(string) string
	if !qualify {
		base = trimLocalSuffix(base)
	}
	if qualify {
		pkg = func(p string) string {
			if n.Package != nil {
				return n.Package(p)
			}
			return p
		}
		if tn.PkgPath != "" {
			base = pkg(tn.PkgPath) + "." + base
		}
	}
	if len(tn.Args) == 0 {
		return base
	}
	args := make([]string, len(tn.Args))
	for i, a := range tn.Args {
		args[i] = displayTypeName(a, pkg)
	}
	return base + "[" + strings.Join(args, sep) + "]"
}

// builtinDisplay holds the Python names of the Go types that stand for a Python
// builtin or a pydantic type, by package path and name.
var builtinDisplay = map[[2]string]string{
	{"time", "Time"}:                "datetime",
	{"time", "Duration"}:            "timedelta",
	{"net/netip", "Addr"}:           "IPvAnyAddress",
	{"net/netip", "Prefix"}:         "IPvAnyNetwork",
	{"net/url", "URL"}:              "AnyUrl",
	{uuidPkgPath(), "UUID"}:         "UUID",
	{schemaPkgPath, "Date"}:         "date",
	{schemaPkgPath, "TimeOfDay"}:    "time",
	{schemaPkgPath, "Email"}:        "EmailStr",
	{schemaPkgPath, "HTTPURL"}:      "HttpUrl",
	{schemaPkgPath, "AnyURL"}:       "AnyUrl",
	{"", "string"}:                  "str",
	{"", "bool"}:                    "bool",
	{"", "float32"}:                 "float",
	{"", "float64"}:                 "float",
	{"", "int"}:                     "int",
	{"", "int8"}:                    "int",
	{"", "int16"}:                   "int",
	{"", "int32"}:                   "int",
	{"", "int64"}:                   "int",
	{"", "uint"}:                    "int",
	{"", "uint8"}:                   "int",
	{"", "uint16"}:                  "int",
	{"", "uint32"}:                  "int",
	{"", "uint64"}:                  "int",
	{"", "interface {}"}:            "Any",
	{"", "any"}:                     "Any",
	{"encoding/json", "RawMessage"}: "Any",
}

func uuidPkgPath() string { return typeUUID.PkgPath() }

// displayTypeName is pydantic's display_as_type for a type argument. With pkg set
// (a qualified name) the name of a defined type carries its package
// (pkg(import path) + "."), which makes the qualified names of Page[a.Item] and
// Page[b.Item] differ, and a type declared in a function keeps the "·N" reflect
// gives it, which tells two such types apart; the types that stand for a Python
// builtin keep their Python name. Without pkg (a title or a short name) the "·N" is
// dropped and a type literal such as an unnamed struct is shown as its keyword
// ("struct"), as in the labels of a union (docs/design/schema-naming.md 3.4, F1 to F3).
func displayTypeName(tn TypeName, pkg func(string) string) string {
	if tn.PkgPath == "" {
		switch {
		case tn.Name == "*" && len(tn.Args) == 1:
			return displayUnion(unionMembers(tn, pkg))
		case tn.Name == "[]" && len(tn.Args) == 1:
			if e := tn.Args[0]; e.PkgPath == "" && e.Name == "uint8" {
				return "bytes"
			}
			return "list[" + displayTypeName(tn.Args[0], pkg) + "]"
		case tn.Name == "map" && len(tn.Args) == 2:
			return "dict[" + displayTypeName(tn.Args[0], pkg) + ", " + displayTypeName(tn.Args[1], pkg) + "]"
		case isArrayName(tn.Name) && len(tn.Args) == 1:
			n, _ := strconv.Atoi(tn.Name[1 : len(tn.Name)-1])
			e := displayTypeName(tn.Args[0], pkg)
			if n == 0 || n > 16 {
				return "tuple[" + e + ", ...]"
			}
			parts := make([]string, n)
			for i := range parts {
				parts[i] = e
			}
			return "tuple[" + strings.Join(parts, ", ") + "]"
		}
	}
	if isUnionName(tn) || isOptName(tn) {
		return displayUnion(unionMembers(tn, pkg))
	}
	if tn.PkgPath == schemaPkgPath && tn.Name == "Set" && len(tn.Args) == 1 {
		return "set[" + displayTypeName(tn.Args[0], pkg) + "]"
	}
	if s, ok := builtinDisplay[[2]string{tn.PkgPath, tn.Name}]; ok {
		return s
	}
	name := tn.Name
	if pkg == nil {
		if tn.PkgPath == "" {
			if kw := typeLiteralKeyword(name); kw != "" {
				return kw
			}
		}
		name = trimLocalSuffix(name)
	} else if tn.PkgPath != "" {
		name = pkg(tn.PkgPath) + "." + name
	}
	if len(tn.Args) == 0 {
		return name
	}
	args := make([]string, len(tn.Args))
	for i, a := range tn.Args {
		args[i] = displayTypeName(a, pkg)
	}
	return name + "[" + strings.Join(args, ", ") + "]"
}

// unionMembers is the members of the Union that typing builds for tn (a pointer, an
// Opt or a UnionN), flattened the way typing does: Optional[Optional[int]] is
// Optional[int] and Optional[Union[int, str]] is Union[int, str, NoneType]. The
// NoneType of an optional comes after the members of what it wraps, and a repeated
// member is kept once.
func unionMembers(tn TypeName, pkg func(string) string) []string {
	var out []string
	add := func(s string) {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	switch {
	case tn.PkgPath == "" && tn.Name == "*" && len(tn.Args) == 1, isOptName(tn):
		for _, m := range unionMembers(tn.Args[0], pkg) {
			add(m)
		}
		add("NoneType")
	case isUnionName(tn):
		for _, a := range tn.Args {
			for _, m := range unionMembers(a, pkg) {
				add(m)
			}
		}
	default:
		add(displayTypeName(tn, pkg))
	}
	return out
}

// displayUnion writes the members as typing's Union (a lone member is that type).
func displayUnion(members []string) string {
	if len(members) == 1 {
		return members[0]
	}
	return "Union[" + strings.Join(members, ", ") + "]"
}

// isOptName reports whether tn names schema.Opt[T] (pydantic: Optional[T]).
func isOptName(tn TypeName) bool {
	return tn.PkgPath == schemaPkgPath && tn.Name == "Opt" && len(tn.Args) == 1
}

// trimLocalSuffix drops the "·N" reflect appends to the name of a type declared in a
// function when it spells the name as a type argument ("local·12"). N depends on the
// place of the declaration, so it has no business in a title or a name.
func trimLocalSuffix(s string) string {
	i := strings.LastIndex(s, "·")
	if i < 0 || !allDigits(s[i+len("·"):]) {
		return s
	}
	return s[:i]
}

// typeLiteralKeyword is the keyword a type literal ("struct { A int }",
// "func(int)", "<-chan int") starts with, or "" if s is not one.
func typeLiteralKeyword(s string) string {
	if !isLiteralTypeKeyword(s) {
		return ""
	}
	for _, kw := range [...]string{"struct", "interface", "func", "chan", "<-chan"} {
		if strings.HasPrefix(s, kw) {
			return strings.TrimPrefix(kw, "<-")
		}
	}
	return ""
}

// isUnionName reports whether tn names schema.Union2 ... Union8 (pydantic: Union[...]).
func isUnionName(tn TypeName) bool {
	n := tn.Name
	return tn.PkgPath == schemaPkgPath && len(tn.Args) >= 2 && len(n) == len("Union2") &&
		strings.HasPrefix(n, "Union") && n[5] >= '2' && n[5] <= '8'
}

// displayArgs is the type arguments written by display_as_type, joined by ", ".
func displayArgs(args []TypeName, pkg func(string) string) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = displayTypeName(a, pkg)
	}
	return strings.Join(parts, ", ")
}

// normalizeDefName is pydantic's normalize_name: characters outside
// [a-zA-Z0-9.-_] become "_", then "." becomes "__".
func normalizeDefName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '.':
			b.WriteString("__")
		case r == '-' || r == '_' || (r < unicode.MaxASCII && (r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9')):
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// titleFromFieldName is pydantic's get_title_from_name: name.title().replace("_", " ").strip().
// (FastAPI's own title for a parameter does not strip: reflectx.TitleFromName.)
func titleFromFieldName(name string) string {
	return strings.TrimSpace(strings.ReplaceAll(reflectx.Title(name), "_", " "))
}
