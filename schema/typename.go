package schema

import (
	"strings"
)

// parseTypeName splits the name reflect reports for a defined type
// ("Page[github.com/x/m.Item]") into the base name and its type arguments. A
// name that does not parse as an instantiation is returned as a plain name.
func parseTypeName(pkgPath, name string) TypeName {
	plain := TypeName{PkgPath: pkgPath, Name: name}
	i := strings.IndexByte(name, '[')
	if i <= 0 || !strings.HasSuffix(name, "]") {
		return plain
	}
	args := splitTypeArgs(name[i+1 : len(name)-1])
	if len(args) == 0 {
		return plain
	}
	out := TypeName{PkgPath: pkgPath, Name: name[:i], Args: make([]TypeName, len(args))}
	for k, a := range args {
		out.Args[k] = parseTypeExpr(a)
	}
	return out
}

// parseTypeExpr parses one type argument as printed by reflect.
func parseTypeExpr(s string) TypeName {
	switch {
	case strings.HasPrefix(s, "*"):
		return TypeName{Name: "*", Args: []TypeName{parseTypeExpr(s[1:])}}
	case strings.HasPrefix(s, "[]"):
		return TypeName{Name: "[]", Args: []TypeName{parseTypeExpr(s[2:])}}
	case strings.HasPrefix(s, "["):
		if j := strings.IndexByte(s, ']'); j > 1 && allDigits(s[1:j]) {
			return TypeName{Name: s[:j+1], Args: []TypeName{parseTypeExpr(s[j+1:])}}
		}
	case strings.HasPrefix(s, "map["):
		if k := matchingBracket(s, 3); k > 0 {
			return TypeName{Name: "map", Args: []TypeName{parseTypeExpr(s[4:k]), parseTypeExpr(s[k+1:])}}
		}
	case isLiteralTypeKeyword(s):
		return TypeName{Name: s}
	}
	base := s
	var args []string
	if i := strings.IndexByte(s, '['); i > 0 && strings.HasSuffix(s, "]") {
		if a := splitTypeArgs(s[i+1 : len(s)-1]); len(a) > 0 {
			base, args = s[:i], a
		}
	}
	pkg, name := splitQualified(base)
	out := TypeName{PkgPath: pkg, Name: name}
	for _, a := range args {
		out.Args = append(out.Args, parseTypeExpr(a))
	}
	return out
}

// splitQualified splits "github.com/x/m.Item" into the package path and the
// name. The linker escapes dots in the last path element as %2e, so the first
// dot after the last slash separates the package from the name. A name without
// a dot is a predeclared type.
func splitQualified(s string) (pkg, name string) {
	slash := strings.LastIndexByte(s, '/')
	dot := strings.IndexByte(s[slash+1:], '.')
	if dot < 0 {
		return "", s
	}
	dot += slash + 1
	return strings.ReplaceAll(s[:dot], "%2e", "."), s[dot+1:]
}

// matchingBracket returns the index of the ']' that closes the '[' at open, or
// -1.
func matchingBracket(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func isLiteralTypeKeyword(s string) bool {
	for _, kw := range [...]string{"func", "struct", "interface", "chan", "<-chan"} {
		if strings.HasPrefix(s, kw) {
			rest := s[len(kw):]
			if rest == "" || rest[0] == ' ' || rest[0] == '(' || rest[0] == '{' {
				return true
			}
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isArrayName(s string) bool {
	return len(s) > 2 && s[0] == '[' && s[len(s)-1] == ']' && allDigits(s[1:len(s)-1])
}

// splitTypeArgs splits "a,[]b,map[c]d" at the commas that are not nested in
// brackets, parentheses or braces. The text of a quoted string (the tag of a field
// in a struct literal) is skipped: its brackets and commas do not count. It returns
// nil when the brackets do not balance, a quote is not closed or an argument is
// empty.
func splitTypeArgs(s string) []string {
	var args []string
	depth, start := 0, 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			i++
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' {
					i++
				}
				i++
			}
			if i >= len(s) {
				return nil
			}
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			depth--
			if depth < 0 {
				return nil
			}
		case ',':
			if depth == 0 {
				args = append(args, s[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 {
		return nil
	}
	args = append(args, s[start:])
	for _, a := range args {
		if a == "" {
			return nil
		}
	}
	return args
}
