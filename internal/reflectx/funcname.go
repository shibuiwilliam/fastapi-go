package reflectx

import (
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
)

// FuncInfo describes a Go function value, derived from its runtime symbol
// name. It is how a handler registered without an explicit name gets its
// FastAPI-style endpoint name (Starlette: get_name(endpoint) uses __name__).
type FuncInfo struct {
	// Symbol is the raw runtime symbol, for diagnostics.
	Symbol string
	// Pkg is the import path of the defining package ("main" for commands).
	Pkg string
	// Recv is the receiver type of a method or of the method enclosing a
	// closure ("H" or "*H"); empty for plain functions.
	Recv string
	// Name is the function or method identifier ("readItem"). It is empty for
	// closures, which have no usable name.
	Name string
	// Enclosing is the name of the function a closure is defined in
	// ("init" for package-level variable initialisers). Empty for non-closures.
	Enclosing string
	// Closure reports a function literal (func1, func2, ...) or a compiler
	// generated wrapper such as a range-over-func body.
	Closure bool
	// Method reports a method value (x.M), a method expression (T.M) or a
	// method symbol.
	Method bool
}

// SnakeName returns the snake_case endpoint name ("readItem" -> "read_item"),
// or "" for a closure.
func (f FuncInfo) SnakeName() string {
	if f.Closure {
		return ""
	}
	return SnakeCase(f.Name)
}

// FuncOf inspects fn, which must be a non-nil function value, and returns its
// FuncInfo. Closures are reported with Closure == true and an empty Name;
// callers decide the fallback (require an explicit name, or use a fixed one).
func FuncOf(fn any) (FuncInfo, error) {
	if fn == nil {
		return FuncInfo{}, errors.New("reflectx: nil function")
	}
	v := reflect.ValueOf(fn)
	if v.Kind() != reflect.Func {
		return FuncInfo{}, fmt.Errorf("reflectx: %T is not a function", fn)
	}
	if v.IsNil() {
		return FuncInfo{}, errors.New("reflectx: nil function")
	}
	name := physicalFuncName(v.Pointer())
	if name == "" {
		return FuncInfo{}, fmt.Errorf("reflectx: no runtime symbol for %T", fn)
	}
	return parseFuncSymbol(name), nil
}

// physicalFuncName returns the symbol of the function whose code starts at
// entry. runtime.FuncForPC on a PC that lies inside an inlined body reports the
// innermost inlined function, which would give a handler the name of a leaf it
// merely calls. CallersFrames expands inlining, outermost frame last, and
// that last frame is the physical function. entry+1 is used because the
// frame lookup treats a PC as a return address (pc-1).
func physicalFuncName(entry uintptr) string {
	frames := runtime.CallersFrames([]uintptr{entry + 1})
	name := ""
	for {
		fr, more := frames.Next()
		if fr.Function != "" {
			name = fr.Function
		}
		if !more {
			return name
		}
	}
}

// parseFuncSymbol parses a runtime symbol such as
//
//	main.readItem
//	github.com/x/y.(*H).readItem-fm
//	main.main.func1.2
//	main.glob..func1
//	main.handle[...]
func parseFuncSymbol(sym string) FuncInfo {
	fi := FuncInfo{Symbol: sym}
	s := sym
	if t, ok := strings.CutSuffix(s, "-fm"); ok {
		s, fi.Method = t, true
	}
	if i := strings.LastIndex(s, "-range"); i >= 0 && allDigits(s[i+len("-range"):]) {
		s, fi.Closure = s[:i], true
	}
	s = stripBrackets(s)

	slash := strings.LastIndexByte(s, '/')
	dot := strings.IndexByte(s[slash+1:], '.')
	if dot < 0 {
		fi.Name = s
		return fi
	}
	pkgEnd := slash + 1 + dot
	fi.Pkg = strings.ReplaceAll(s[:pkgEnd], "%2e", ".")
	rest := s[pkgEnd+1:]
	if t, ok := strings.CutPrefix(rest, "glob.."); ok {
		rest = "init." + t
	}

	comps := strings.Split(rest, ".")
	path := comps
	for k, c := range comps {
		if isClosureComponent(c) {
			fi.Closure = true
			path = comps[:k]
			break
		}
	}
	for len(path) > 1 && allDigits(path[len(path)-1]) { // init.0
		path = path[:len(path)-1]
	}
	switch {
	case len(path) > 0 && strings.HasPrefix(path[0], "("):
		fi.Recv = strings.TrimSuffix(strings.TrimPrefix(path[0], "("), ")")
		path = path[1:]
	case len(path) == 2 && !fi.Closure:
		// T.m (value receiver). For closures "A.b.func1" is ambiguous with a
		// closure inlined from b into A, so no receiver is reported.
		fi.Recv = path[0]
		path = path[1:]
	}
	name := ""
	if len(path) > 0 {
		name = path[len(path)-1]
	}
	if fi.Closure {
		fi.Enclosing = name
	} else {
		fi.Name = name
	}
	if fi.Recv != "" && !fi.Closure {
		fi.Method = true
	}
	return fi
}

// isClosureComponent matches the synthetic names the compiler gives to
// function literals and wrappers: func1, gowrap2, deferwrap3, and nested
// numeric suffixes handled by the caller.
func isClosureComponent(c string) bool {
	for _, p := range [...]string{"func", "gowrap", "deferwrap"} {
		if rest, ok := strings.CutPrefix(c, p); ok && rest != "" && allDigits(rest) {
			return true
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

// stripBrackets removes balanced [...] groups (type arguments), which the
// runtime prints as "[...]".
func stripBrackets(s string) string {
	if !strings.Contains(s, "[") {
		return s
	}
	var b strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '[':
			depth++
		case c == ']' && depth > 0:
			depth--
		case depth == 0:
			b.WriteByte(c)
		}
	}
	return b.String()
}
