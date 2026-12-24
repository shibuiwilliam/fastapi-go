package analyzer

import (
	"go/types"
	"strings"
)

// kind is the class of a field type as the constraint rules see it (a subset of
// schema.Kind).
type kind uint8

const (
	// kUnknown is a type the analyzer cannot classify with certainty: a named
	// type with methods, a type of another library, an interface. Nothing is
	// reported for it.
	kUnknown kind = iota
	kInt
	kUint
	kFloat
	kBool
	kString
	kBytes
	kSlice
	kArray
	kMap
	kStruct
	kTime
	kDuration
)

// shape is a classified type.
type shape struct {
	kind kind
	bits int
	// elem is the element of a slice or array and the value of a map; nil otherwise.
	elem types.Type
	// name is the type as it is written in the messages.
	name string
}

const maxWrapperDepth = 16

// classify returns the shape of t. Pointers and Opt[T] are looked through (the
// constraints apply to the value behind them), and the name keeps the type as
// written.
func (c *checker) classify(t types.Type) shape {
	s := shape{kind: kUnknown, name: c.typeString(t)}
	for depth := 0; depth < maxWrapperDepth; depth++ {
		t = types.Unalias(t)
		switch tt := t.(type) {
		case *types.Pointer:
			t = tt.Elem()
			continue
		case *types.Named:
			if inner, ok := c.optElem(tt); ok {
				t = inner
				continue
			}
			if !c.classifiableNamed(tt) {
				if tt.Obj().Pkg() != nil && tt.Obj().Pkg().Path() == "time" {
					switch tt.Obj().Name() {
					case "Time":
						s.kind = kTime
					case "Duration":
						s.kind = kDuration
					}
				}
				return s
			}
			t = tt.Underlying()
			continue
		}
		break
	}
	switch tt := t.(type) {
	case *types.Basic:
		info := tt.Info()
		switch {
		case info&types.IsBoolean != 0:
			s.kind = kBool
		case info&types.IsString != 0:
			s.kind = kString
		case info&types.IsInteger != 0 && info&types.IsUnsigned != 0:
			s.kind, s.bits = kUint, basicBits(tt.Kind())
		case info&types.IsInteger != 0:
			s.kind, s.bits = kInt, basicBits(tt.Kind())
		case info&types.IsFloat != 0:
			s.kind, s.bits = kFloat, basicBits(tt.Kind())
		}
	case *types.Slice:
		if b, ok := types.Unalias(tt.Elem()).Underlying().(*types.Basic); ok && b.Kind() == types.Uint8 {
			s.kind = kBytes
		} else {
			s.kind, s.elem = kSlice, tt.Elem()
		}
	case *types.Array:
		s.kind, s.elem = kArray, tt.Elem()
	case *types.Map:
		s.kind, s.elem = kMap, tt.Elem()
	case *types.Struct:
		s.kind = kStruct
	}
	return s
}

func basicBits(k types.BasicKind) int {
	switch k {
	case types.Int8, types.Uint8:
		return 8
	case types.Int16, types.Uint16:
		return 16
	case types.Int32, types.Uint32, types.Float32:
		return 32
	}
	return 64
}

// optElem returns T of an Opt[T].
func (c *checker) optElem(n *types.Named) (types.Type, bool) {
	obj := n.Obj()
	if obj.Name() != "Opt" || !c.inFramework(obj.Pkg()) || n.TypeArgs().Len() != 1 {
		return nil, false
	}
	return n.TypeArgs().At(0), true
}

// classifiableNamed reports whether the named type is classified by its
// underlying type. That is the case only when nothing can make the framework
// read it differently: the type has no UnmarshalText (a text type) or EnumValues
// (an enum), and it is not a type of the standard library (time.Time, netip.Addr,
// url.URL, ...) or of the framework (Date, Email, UnionN, ...) that the framework
// treats specially. A type of the package being analyzed is always classified.
func (c *checker) classifiableNamed(n *types.Named) bool {
	obj := n.Obj()
	pkg := obj.Pkg()
	if pkg == nil {
		return false
	}
	if pkg != c.pass.Pkg {
		if p := pkg.Path(); p == c.root || strings.HasPrefix(p, c.root+"/") {
			return false
		}
		first, _, _ := strings.Cut(pkg.Path(), "/")
		if !strings.Contains(first, ".") {
			return false // the standard library
		}
	}
	if n.TypeParams().Len() > 0 && n.TypeArgs().Len() == 0 {
		return false
	}
	ms := types.NewMethodSet(types.NewPointer(n))
	for i := range ms.Len() {
		switch ms.At(i).Obj().Name() {
		case "UnmarshalText", "EnumValues":
			return false
		}
	}
	return true
}

// typeString writes t with package names (not paths) as the qualifier.
func (c *checker) typeString(t types.Type) string {
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

// elemShape classifies the element type of a container shape.
func (c *checker) elemShape(s shape) shape {
	if s.elem == nil {
		return shape{kind: kUnknown}
	}
	return c.classify(s.elem)
}
