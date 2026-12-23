package schema

import "strings"

// maxLabelDepth bounds the nesting memberLabel follows (a recursive type such as
// type L []L never ends otherwise); beyond it the Go type name stands for the node.
const maxLabelDepth = 12

// memberLabel is the loc item that the errors of a union member get (pydantic:
// the validator's get_name(), docs/design/union.md §5.5): int, str, list[int],
// dict[str,int], the model's name, function-after[Validate(), Name] and so on. It
// is computed once, when the decoder is built.
func memberLabel(t *Type, depth int) string { return labelOf(t, depth, true) }

// labelOf is memberLabel; withHook says whether to name the Validate hook (the
// label of what the hook wraps leaves it out).
func labelOf(t *Type, depth int, withHook bool) string {
	if depth > maxLabelDepth {
		return goTypeLabel(t)
	}
	if t.Literal != nil {
		parts := make([]string, len(t.Literal))
		for i, v := range t.Literal {
			parts[i] = pyRepr(v)
		}
		return "literal[" + strings.Join(parts, ",") + "]"
	}
	if withHook && t.Hooks.Validate && t.Kind != KindUnion {
		return "function-after[Validate(), " + labelOf(t, depth+1, false) + "]"
	}
	if t.Hooks.JSONUnmarshal && jsonHookKind(t.Kind) {
		return goTypeLabel(t)
	}
	switch t.Kind {
	case KindBool:
		return "bool"
	case KindInt, KindUint:
		return "int"
	case KindFloat:
		return "float"
	case KindString:
		return "str"
	case KindBytes:
		return "bytes"
	case KindTime:
		return "datetime"
	case KindDuration:
		return "timedelta"
	case KindDate:
		return "date"
	case KindTimeOfDay:
		return "time"
	case KindUUID:
		return "uuid"
	case KindURL, KindWebURL:
		return "function-wrap[wrap_val()]"
	case KindIP, KindPrefix:
		return "function-plain[_validate()]"
	case KindEmail:
		return "function-after[_validate(), str]"
	case KindText:
		return goTypeLabel(t)
	case KindEnum:
		base := "str"
		switch t.Enum.Base {
		case KindInt, KindUint:
			base = "int"
		case KindFloat:
			base = "float"
		}
		return base + "-enum[" + goTypeLabel(t) + "]"
	case KindAny:
		return "any"
	case KindPtr, KindOpt:
		return "nullable[" + memberLabel(t.Elem, depth+1) + "]"
	case KindSlice:
		return "list[" + memberLabel(t.Elem, depth+1) + "]"
	case KindSet:
		return "set[" + memberLabel(t.Elem, depth+1) + "]"
	case KindArray:
		e := memberLabel(t.Elem, depth+1)
		parts := make([]string, t.Len)
		for i := range parts {
			parts[i] = e
		}
		return "tuple[" + strings.Join(parts, ", ") + "]"
	case KindMap:
		return "dict[" + memberLabel(t.Key, depth+1) + "," + memberLabel(t.Elem, depth+1) + "]"
	case KindStruct:
		return goTypeLabel(t)
	case KindUnion:
		parts := make([]string, 0, len(t.Members))
		name := "union"
		if t.Discriminator != nil {
			// a tagged union names the member of every tag
			name = "tagged-union"
			for _, c := range t.Discriminator.Choices {
				parts = append(parts, memberLabel(t.Members[c.Member], depth+1))
			}
		} else {
			for _, m := range t.Members {
				parts = append(parts, memberLabel(m, depth+1))
			}
		}
		return name + "[" + strings.Join(parts, ",") + "]"
	}
	return goTypeLabel(t)
}

// goTypeLabel is the name of the model or custom type: pydantic's cls.__name__
// (Page[Item] for a parametrized generic). An unnamed type is called after its kind.
func goTypeLabel(t *Type) string {
	if t.Name.Name != "" {
		return DefaultNamer{}.Title(t)
	}
	if t.GoType != nil && t.GoType.Name() != "" {
		return t.GoType.Name()
	}
	return t.Kind.String()
}
