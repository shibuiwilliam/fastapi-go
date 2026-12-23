package schema

import (
	"math"
	"reflect"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// This file is the decoder of the union types (P1-19, docs/design/union.md §5): a
// port of pydantic-core's UnionValidator (smart and left_to_right) and
// TaggedUnionValidator (a discriminated union), working on the exactness and the
// fields-set count that the other decoders record in decState.

// unionDecoder is the compiled form of a KindUnion node.
type unionDecoder struct {
	members     []*decoder
	labels      []string // the loc item of each member's errors (pydantic: get_name())
	leftToRight bool
	disc        *discPlan // non-nil: a tagged union
}

// discPlan is the compiled Discriminator: the lookup of a tag value and the pieces of
// the errors that name the discriminator and the tags.
type discPlan struct {
	name     string
	repr     string // pydantic: discriminator_repr, 'pet_type'
	tagsRepr string // pydantic: tags_repr, 'cat', 'dog' or 1, 2, 3
	strs     map[string]int
	ints     map[int64]int
}

// buildUnion fills out, the decoder of the union node t.
func (d *decoder) buildUnion(s *Session[decoder], t *Type) error {
	u := &unionDecoder{
		members:     make([]*decoder, len(t.Members)),
		labels:      make([]string, len(t.Members)),
		leftToRight: t.UnionMode == UnionLeftToRight,
	}
	for i, m := range t.Members {
		md, err := s.Build(m)
		if err != nil {
			return err
		}
		u.members[i] = md
		u.labels[i] = memberLabel(m, 0)
	}
	if dsc := t.Discriminator; dsc != nil {
		p := &discPlan{
			name:     dsc.Name,
			repr:     pyStrRepr(dsc.Name),
			strs:     map[string]int{},
			ints:     map[int64]int{},
			tagsRepr: "",
		}
		parts := make([]string, len(dsc.Choices))
		for i, c := range dsc.Choices {
			switch v := c.Value.(type) {
			case string:
				p.strs[v] = c.Member
			case int64:
				p.ints[v] = c.Member
			}
			parts[i] = pyRepr(c.Value)
		}
		p.tagsRepr = strings.Join(parts, ", ")
		u.disc = p
	}
	d.union = u
	return nil
}

// decodeUnion validates in against the members of the union and stores the winner.
func (d *decoder) decodeUnion(st *decState, dst reflect.Value, in any) {
	u := d.union
	// A member input function (DecodeUnionMembers) belongs to the first union only: it is
	// taken here, so that the unions inside the members see none.
	mi := st.memberInput
	st.memberInput = nil
	switch {
	case u.disc != nil:
		u.decodeTagged(st, dst, in, mi)
	case u.leftToRight:
		u.decodeLeftToRight(st, dst, in, mi)
	default:
		u.decodeSmart(st, dst, in, mi)
	}
}

// memberIn is the input that member i validates: the input of the union, or what the
// member input function makes of it.
func memberIn(mi func(member int, in any) any, i int, in any) any {
	if mi == nil {
		return in
	}
	return mi(i, in)
}

// setUnion stores the value v of member i (0-based) in the union dst.
func setUnion(dst reflect.Value, i int, v reflect.Value) {
	if dst.CanAddr() {
		dst.Addr().Interface().(unionSetter).unionSet(i+1, v.Interface())
		return
	}
	p := reflect.New(dst.Type())
	p.Interface().(unionSetter).unionSet(i+1, v.Interface())
	dst.Set(p.Elem())
}

// decodeSmart is UnionValidator::validate_smart: every member is tried on a fresh
// value, an exact match that sets no fields wins at once, and otherwise the member
// that set the most fields (then the most exact one; the first of equals) wins.
func (u *unionDecoder) decodeSmart(st *decState, dst reflect.Value, in any, mi func(int, any) any) {
	oldExact, oldFS, oldHas := st.exact, st.fieldsSet, st.hasFields
	before := len(st.errs)
	best := -1
	var bestExact exactness
	var bestFS int
	var bestHas bool
	var bestVal reflect.Value
	for i, m := range u.members {
		st.exact, st.fieldsSet, st.hasFields = exExact, 0, false
		tmp := reflect.New(m.t.GoType).Elem()
		n := len(st.errs)
		st.push(u.labels[i])
		m.decode(st, tmp, memberIn(mi, i, in))
		st.pop()
		if len(st.errs) > n { // this member failed
			if best >= 0 {
				// pydantic records the errors only while nothing has succeeded
				st.errs = st.errs[:n]
			}
			continue
		}
		if st.exact == exExact && !st.hasFields {
			// an exact match that carries no fields-set count cannot be beaten
			st.errs = st.errs[:before]
			st.exact, st.fieldsSet, st.hasFields = oldExact, oldFS, oldHas
			setUnion(dst, i, tmp)
			return
		}
		better := best < 0
		if !better {
			if bestHas && st.hasFields && bestFS != st.fieldsSet {
				better = bestFS < st.fieldsSet
			} else {
				better = st.exact < bestExact // a smaller value is a more exact match
			}
		}
		if better {
			best, bestExact, bestFS, bestHas, bestVal = i, st.exact, st.fieldsSet, st.hasFields, tmp
		}
	}
	st.exact, st.fieldsSet, st.hasFields = oldExact, oldFS, oldHas
	if best < 0 {
		return // every member failed: their labelled errors are in st.errs, in member order
	}
	st.errs = st.errs[:before]
	st.floor(bestExact)
	if bestHas {
		st.addFieldsSet(bestFS)
	}
	setUnion(dst, best, bestVal)
}

// decodeLeftToRight is UnionValidator::validate_left_to_right: the first member that
// accepts the input wins. The exactness and the fields-set count are not reset
// between members (a failed member's floor stays), as in pydantic.
func (u *unionDecoder) decodeLeftToRight(st *decState, dst reflect.Value, in any, mi func(int, any) any) {
	before := len(st.errs)
	for i, m := range u.members {
		tmp := reflect.New(m.t.GoType).Elem()
		n := len(st.errs)
		st.push(u.labels[i])
		m.decode(st, tmp, memberIn(mi, i, in))
		st.pop()
		if len(st.errs) == n {
			st.errs = st.errs[:before]
			setUnion(dst, i, tmp)
			return
		}
	}
}

// decodeTagged is TaggedUnionValidator: the tag found in the input picks the member.
func (u *unionDecoder) decodeTagged(st *decState, dst reflect.Value, in any, mi func(int, any) any) {
	p := u.disc
	dv, ok := dictOf(in)
	if !ok {
		// from_attributes=True: a tagged union given anything but a dict is
		// model_attributes_type, never model_type (decision D-025)
		st.add("model_attributes_type", in)
		return
	}
	raw, ok := dv.get(p.name)
	if !ok {
		st.add("union_tag_not_found", in, "discriminator", p.repr)
		return
	}
	raw = canon(raw)
	i, ok := p.lookup(raw)
	if !ok {
		st.add("union_tag_invalid", in, "discriminator", p.repr, "tag", pyStrInput(raw), "expected_tags", p.tagsRepr)
		return
	}
	m := u.members[i]
	tmp := reflect.New(m.t.GoType).Elem()
	n := len(st.errs)
	switch x := raw.(type) {
	case string:
		st.push(x)
	case int64:
		st.pushIdx(int(x))
	default:
		st.push(pyRepr(raw))
	}
	m.decode(st, tmp, memberIn(mi, i, in))
	st.pop()
	if len(st.errs) == n {
		setUnion(dst, i, tmp)
	}
}

// lookup finds the member of a tag value with the rules of LiteralLookup::validate: a
// str tag matches only a str choice; an int tag matches an int choice, and so do
// the values Python considers equal to it (a bool, a whole float).
func (p *discPlan) lookup(raw any) (int, bool) {
	var i int
	var ok bool
	switch x := raw.(type) {
	case string:
		i, ok = p.strs[x]
	case int64:
		i, ok = p.ints[x]
	case bool:
		i, ok = p.ints[btoi(x)]
	case float64:
		if x == math.Trunc(x) && x > -(1<<63) && x < 1<<63 {
			i, ok = p.ints[int64(x)]
		}
	}
	return i, ok
}

// pyStrInput is Python's str() of an input value: pyStr, with the objects of a
// parsed body written in input order, as a Python dict is.
func pyStrInput(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return pyReprInput(v)
}

// pyReprInput is Python's repr() of an input value (see pyRepr), keeping the order of
// the keys of a *jsonx.Object.
func pyReprInput(v any) string {
	switch x := v.(type) {
	case *jsonx.Object:
		var b strings.Builder
		b.WriteByte('{')
		first := true
		for k, e := range x.All() {
			if !first {
				b.WriteString(", ")
			}
			first = false
			b.WriteString(pyStrRepr(k))
			b.WriteString(": ")
			b.WriteString(pyReprInput(e))
		}
		b.WriteByte('}')
		return b.String()
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = pyReprInput(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
	return pyRepr(v)
}
