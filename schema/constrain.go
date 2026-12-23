package schema

import (
	"fmt"
	"math"
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
)

func hasConstraints(cs *reflectx.Constraints) bool {
	return cs.Gt != nil || cs.Ge != nil || cs.Lt != nil || cs.Le != nil || cs.MultipleOf != nil ||
		cs.MinLength != nil || cs.MaxLength != nil || cs.Pattern != nil || cs.Enum != nil
}

// maxWrapperDepth bounds the walk through pointer / Opt wrappers; a pointer
// type that refers to itself (type P *P) would otherwise never reach a value.
const maxWrapperDepth = 16

// constrain returns a copy of the canonical node t with the field's constraint
// tags applied, or nil after recording an error. Constraints apply to the value
// type behind pointers and Opt (pydantic: Optional[Annotated[T, Field(...)]]),
// so the wrappers are copied around a constrained copy of the element. The
// canonical nodes are never modified: they are shared between all fields of
// that type.
func (c *compiler) constrain(s site, t *Type, cs *reflectx.Constraints, depth int) *Type {
	if depth > maxWrapperDepth {
		c.errorf(s, "type %v is a pointer chain too deep to apply constraints to", t.GoType)
		return nil
	}
	if t.Kind == KindPtr || t.Kind == KindOpt {
		inner := c.constrain(s, t.Elem, cs, depth+1)
		if inner == nil {
			return nil
		}
		d := t.derive()
		d.Elem = inner
		return d
	}
	if err := checkConstraints(t, cs); err != nil {
		c.errorf(s, "%v", err)
		return nil
	}
	d := t.derive()
	d.Constraints = cs
	// Compile the checks now: a bound that does not suit the type (a fraction on an
	// integer, a pattern that does not compile) is a definition error, found with the
	// rest of them when the type is compiled, not on the first request.
	plan, err := buildPlan(d)
	if err != nil {
		c.errorf(s, "%v", err)
		return nil
	}
	d.cons = plan
	if cs.Enum != nil {
		lit, err := parseLiteral(t, cs.Enum)
		if err != nil {
			c.errorf(s, "%v", err)
			return nil
		}
		d.Literal = lit
	}
	return d
}

// checkConstraints reports a constraint tag that does not apply to the kind of
// t. The allowed pairings follow pydantic's constraint_schema_pairings
// (_internal/_known_annotated_metadata.py): numbers take every numeric
// constraint; datetimes take gt/ge/lt/le; timedeltas take the numeric ones;
// strings take length and pattern; bytes, lists and dicts take length; URLs take
// max_length. pydantic raises the same mistake as "Unable to apply constraint
// ... to schema of type ..." when the TypeAdapter is built. Here the constraint
// is held on the node together with its compiled check (constraint.go).
//
// Numeric constraints on a slice or map are an error at compile time; pydantic
// accepts them when building and fails with a TypeError on each request.
func checkConstraints(t *Type, cs *reflectx.Constraints) error {
	numeric := t.Kind == KindInt || t.Kind == KindUint || t.Kind == KindFloat
	inequality := numeric || t.Kind == KindTime || t.Kind == KindDuration
	multiple := numeric || t.Kind == KindDuration
	text := t.Kind == KindString || t.Kind == KindText
	minLen := text || t.Kind == KindBytes || t.Kind == KindSlice || t.Kind == KindMap
	maxLen := minLen || t.Kind == KindURL

	if t.Kind == KindUnion {
		return fmt.Errorf("constraint tags cannot be applied to the union %v: put them on the member types (a named type with Validate, or a struct field)", t.GoType)
	}
	bad := func(tag string) error {
		return fmt.Errorf("constraint tag %q does not apply to %v (%v)", tag, t.GoType, t.Kind)
	}
	if cs.Enum != nil {
		switch t.Kind {
		case KindString, KindInt, KindUint, KindFloat, KindBool:
		case KindEnum:
			return fmt.Errorf("tag \"enum\" cannot be used on %v: it already implements Enum", t.GoType)
		default:
			return bad("enum")
		}
		for _, other := range []struct {
			tag string
			set bool
		}{
			{"gt", cs.Gt != nil}, {"ge", cs.Ge != nil}, {"lt", cs.Lt != nil}, {"le", cs.Le != nil},
			{"multiple_of", cs.MultipleOf != nil}, {"min_length", cs.MinLength != nil},
			{"max_length", cs.MaxLength != nil}, {"pattern", cs.Pattern != nil},
		} {
			if other.set {
				return fmt.Errorf("tag \"enum\" cannot be combined with %q", other.tag)
			}
		}
		return nil
	}
	for _, in := range []struct {
		tag string
		set bool
	}{
		{"gt", cs.Gt != nil}, {"ge", cs.Ge != nil}, {"lt", cs.Lt != nil}, {"le", cs.Le != nil},
	} {
		if in.set && !inequality {
			return bad(in.tag)
		}
	}
	if cs.MultipleOf != nil && !multiple {
		return bad("multiple_of")
	}
	if cs.MinLength != nil && !minLen {
		return bad("min_length")
	}
	if cs.MaxLength != nil && !maxLen {
		return bad("max_length")
	}
	if cs.Pattern != nil && !text {
		return bad("pattern")
	}
	if cs.MinLength != nil && cs.MaxLength != nil && *cs.MinLength > *cs.MaxLength {
		return fmt.Errorf("min_length (%d) is greater than max_length (%d)", *cs.MinLength, *cs.MaxLength)
	}
	return nil
}

// parseLiteral converts the members of an `enum:"a,b"` tag to the field's type:
// pydantic's Literal["a", "b"] / Literal[1, 2].
func parseLiteral(t *Type, members []string) ([]any, error) {
	out := make([]any, 0, len(members))
	seen := map[any]bool{}
	for _, m := range members {
		var v any
		var err error
		switch t.Kind {
		case KindString:
			v = m
		case KindInt:
			v, err = strconv.ParseInt(m, 10, t.Bits)
		case KindUint:
			v, err = strconv.ParseUint(m, 10, t.Bits)
		case KindFloat:
			var f float64
			f, err = strconv.ParseFloat(m, t.Bits)
			if err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
				err = fmt.Errorf("not a finite number")
			}
			v = f
		case KindBool:
			switch m {
			case "true":
				v = true
			case "false":
				v = false
			default:
				err = fmt.Errorf("not a bool")
			}
		}
		if err != nil {
			return nil, fmt.Errorf("tag \"enum\": member %q is not valid for %v: %v", m, t.GoType, err)
		}
		if seen[v] {
			return nil, fmt.Errorf("tag \"enum\": duplicate member %q", m)
		}
		seen[v] = true
		out = append(out, v)
	}
	return out, nil
}
