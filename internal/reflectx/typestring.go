package reflectx

import (
	"reflect"
	"strconv"
	"strings"
)

// TypeString formats t as reflect.Type.String does, except that a named type
// defined in the framework's implementation packages (core, core/... and
// internal/..., see docs/design/layout.md) is written fastapi.Name: the
// public name of the type under the root package, which re-exports it as an
// alias. Framework messages (Build errors, panics) use it instead of
// reflect.Type.String and %T so that they read the same wherever the type is
// defined. Types of other packages, including a user's package named core,
// keep their reflect spelling.
//
// Pointer, slice, array, map and func types are formatted recursively; other
// unnamed types (struct literals, interfaces, channels) use reflect's spelling.
func TypeString(t reflect.Type) string {
	if t == nil {
		return "<nil>"
	}
	if t.Name() != "" {
		if isFrameworkPkg(t.PkgPath()) {
			return "fastapi." + t.Name()
		}
		return t.String()
	}
	switch t.Kind() {
	case reflect.Pointer:
		return "*" + TypeString(t.Elem())
	case reflect.Slice:
		return "[]" + TypeString(t.Elem())
	case reflect.Array:
		return "[" + strconv.Itoa(t.Len()) + "]" + TypeString(t.Elem())
	case reflect.Map:
		return "map[" + TypeString(t.Key()) + "]" + TypeString(t.Elem())
	case reflect.Func:
		return funcString(t)
	}
	return t.String()
}

func funcString(t reflect.Type) string {
	var b strings.Builder
	b.WriteString("func(")
	for i := range t.NumIn() {
		if i > 0 {
			b.WriteString(", ")
		}
		if t.IsVariadic() && i == t.NumIn()-1 {
			b.WriteString("..." + TypeString(t.In(i).Elem()))
		} else {
			b.WriteString(TypeString(t.In(i)))
		}
	}
	b.WriteByte(')')
	switch n := t.NumOut(); n {
	case 0:
	case 1:
		b.WriteString(" " + TypeString(t.Out(0)))
	default:
		b.WriteString(" (")
		for i := range n {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(TypeString(t.Out(i)))
		}
		b.WriteByte(')')
	}
	return b.String()
}

// isFrameworkPkg reports whether the import path is one of the framework's
// implementation packages: core, core/... or internal/... of this module.
func isFrameworkPkg(path string) bool {
	return path == CorePkg || strings.HasPrefix(path, CorePkg+"/") ||
		strings.HasPrefix(path, RootPkg+"/internal/")
}
