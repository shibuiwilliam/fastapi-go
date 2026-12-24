package protogen

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Field numbers (https://protobuf.dev/programming-guides/proto3/#assigning).
const (
	// MaxFieldNumber is the largest field number.
	MaxFieldNumber = 536870911
	reservedFirst  = 19000
	reservedLast   = 19999
)

// Tag is a parsed `pb` struct tag (docs/design/grpc.md section 9.5.1).
type Tag struct {
	// Present is true when the field has a pb tag.
	Present bool
	// Skip is `pb:"-"`: the field is not part of the message.
	Skip bool
	// Star is `pb:"*"`: the field's type is the request message (an In only).
	Star bool
	// Numbers are the field numbers: one for a field, one per member for a union
	// (`pb:"7|8"`).
	Numbers []int32
	// Name is the `name=` option (the proto field name); empty for the default.
	Name string
	// Zigzag, Fixed and Wrapper are the options of the same names.
	Zigzag, Fixed, Wrapper bool
	// Oneof is the `oneof=` option; empty for the default.
	Oneof string
}

// TagError is a problem with a pb tag. Syntax errors (the tag cannot be parsed,
// a number is out of range or reserved) are found when a service is registered;
// the others (a missing tag, a duplicate number, an option that does not fit the
// type) are found by Build.
type TagError struct {
	// Type is the struct that has the field.
	Type reflect.Type
	// Field is the Go name of the field.
	Field string
	// Tag is the text of the pb tag; empty when it is missing.
	Tag string
	// Syntax is true for an error in the text of the tag.
	Syntax bool
	// Msg says what is wrong.
	Msg string
}

// Error implements error.
func (e *TagError) Error() string {
	var b strings.Builder
	b.WriteString("grpcx: ")
	if e.Type != nil {
		fmt.Fprintf(&b, "%v", e.Type)
		if e.Field != "" {
			b.WriteByte('.')
		}
	}
	b.WriteString(e.Field)
	b.WriteString(": ")
	b.WriteString(e.Msg)
	if e.Tag != "" {
		fmt.Fprintf(&b, " (pb:%q)", e.Tag)
	}
	return b.String()
}

func syntaxErr(t reflect.Type, sf reflect.StructField, raw, format string, args ...any) error {
	return &TagError{Type: t, Field: sf.Name, Tag: raw, Syntax: true, Msg: fmt.Sprintf(format, args...)}
}

// ParseTag reads the pb tag of sf, a field of struct type t. A field without the
// tag gives the zero Tag (Present false) and no error. The errors are syntax
// errors (*TagError with Syntax true): a number that is not an integer, outside
// 1..536870911 or in the reserved range 19000..19999, an unknown option, an
// option given twice, an invalid identifier, options on "-" or "*".
func ParseTag(t reflect.Type, sf reflect.StructField) (Tag, error) {
	raw, ok := sf.Tag.Lookup("pb")
	if !ok {
		return Tag{}, nil
	}
	tag := Tag{Present: true}
	if strings.TrimSpace(raw) == "" {
		return tag, syntaxErr(t, sf, raw, "the pb tag is empty; write pb:\"N\" (a field number) or pb:\"-\"")
	}
	parts := strings.Split(raw, ",")
	head := strings.TrimSpace(parts[0])
	opts := parts[1:]
	switch head {
	case "-", "*":
		if len(opts) > 0 {
			return tag, syntaxErr(t, sf, raw, "pb:%q takes no option", head)
		}
		tag.Skip, tag.Star = head == "-", head == "*"
		return tag, nil
	}
	for _, n := range strings.Split(head, "|") {
		n = strings.TrimSpace(n)
		v, err := strconv.ParseInt(n, 10, 64)
		switch {
		case err != nil:
			return tag, syntaxErr(t, sf, raw, "%q is not a field number (an integer; several numbers are separated by |)", n)
		case v < 1 || v > MaxFieldNumber:
			return tag, syntaxErr(t, sf, raw, "field number %d is out of range (1 to %d)", v, MaxFieldNumber)
		case v >= reservedFirst && v <= reservedLast:
			return tag, syntaxErr(t, sf, raw, "field number %d is reserved (%d to %d are reserved for the protobuf implementation)", v, reservedFirst, reservedLast)
		}
		for _, have := range tag.Numbers {
			if int64(have) == v {
				return tag, syntaxErr(t, sf, raw, "duplicate field number %d in the tag", v)
			}
		}
		tag.Numbers = append(tag.Numbers, int32(v))
	}
	seen := map[string]bool{}
	for _, o := range opts {
		o = strings.TrimSpace(o)
		name, val, hasVal := strings.Cut(o, "=")
		name = strings.TrimSpace(name)
		if name == "" {
			return tag, syntaxErr(t, sf, raw, "empty option (a stray comma?)")
		}
		if seen[name] {
			return tag, syntaxErr(t, sf, raw, "the option %q is given twice", name)
		}
		seen[name] = true
		switch name {
		case "zigzag", "fixed", "wrapper":
			if hasVal {
				return tag, syntaxErr(t, sf, raw, "the option %s takes no value", name)
			}
			switch name {
			case "zigzag":
				tag.Zigzag = true
			case "fixed":
				tag.Fixed = true
			default:
				tag.Wrapper = true
			}
		case "name", "oneof":
			val = strings.TrimSpace(val)
			if !hasVal || val == "" {
				return tag, syntaxErr(t, sf, raw, "the option %s needs a value (%s=<identifier>)", name, name)
			}
			if !isIdent(val) {
				return tag, syntaxErr(t, sf, raw, "%q is not a valid identifier for the option %s", val, name)
			}
			if name == "name" {
				tag.Name = val
			} else {
				tag.Oneof = val
			}
		default:
			return tag, syntaxErr(t, sf, raw, "unknown option %q (the options are name=, zigzag, fixed, wrapper and oneof=)", name)
		}
	}
	if tag.Zigzag && tag.Fixed {
		return tag, syntaxErr(t, sf, raw, "the options zigzag and fixed exclude each other")
	}
	return tag, nil
}

// isIdent reports whether s is a protobuf identifier: [A-Za-z_][A-Za-z0-9_]*.
func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '_', c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}
	return true
}

// CheckModel reads every pb tag of the struct t and of the types it reaches
// (fields, slices, maps, pointers, Opt and the members of unions) and returns
// the syntax errors, joined, plus a union field whose tag has the wrong number
// of numbers. It does not report a missing tag or anything else that needs the
// whole message: Build does. It is the registration-time check of
// docs/design/grpc.md section 9.3.7. A type that schema.Compile rejects gives
// nil here: Build reports that.
func CheckModel(t reflect.Type) error {
	st, err := schema.Compile(t)
	if err != nil {
		return nil
	}
	c := &checker{seen: map[*schema.Type]bool{}}
	c.walk(st)
	return joinErrors(c.errs)
}

// CheckInput is CheckModel for an In struct: its pb fields are compiled one by
// one (the other fields are the concern of the REST and DI layers).
func CheckInput(in reflect.Type) error {
	c := &checker{seen: map[*schema.Type]bool{}}
	var errs []error
	walkInput(in, nil, func(sf reflect.StructField, tag Tag, idx []int, err error) {
		if err != nil {
			errs = append(errs, err)
			return
		}
		if tag.Skip || tag.Star || !tag.Present {
			return
		}
		f, cerr := schema.CompileField(sf)
		if cerr != nil {
			return // Build reports it
		}
		c.field(in, sf, tag, f.Type)
	})
	c.errs = append(errs, c.errs...)
	return joinErrors(c.errs)
}

type checker struct {
	seen map[*schema.Type]bool
	errs []error
}

func (c *checker) walk(t *schema.Type) {
	for t != nil && (t.Kind == schema.KindPtr || t.Kind == schema.KindOpt) {
		t = t.Elem
	}
	if t == nil || c.seen[t] {
		return
	}
	c.seen[t] = true
	switch t.Kind {
	case schema.KindSlice, schema.KindArray, schema.KindSet:
		c.walk(t.Elem)
	case schema.KindMap:
		c.walk(t.Elem)
	case schema.KindUnion:
		for _, m := range t.Members {
			c.walk(m)
		}
	case schema.KindStruct:
		for _, f := range t.Fields {
			sf := t.GoType.FieldByIndex(f.Index)
			tag, err := ParseTag(t.GoType, sf)
			if err != nil {
				c.errs = append(c.errs, err)
				continue
			}
			c.field(t.GoType, sf, tag, f.Type)
		}
	}
}

// field checks the number count of a union field and walks the type.
func (c *checker) field(owner reflect.Type, sf reflect.StructField, tag Tag, ft *schema.Type) {
	if tag.Present && !tag.Skip && !tag.Star {
		u := ft
		for u != nil && (u.Kind == schema.KindPtr || u.Kind == schema.KindOpt) {
			u = u.Elem
		}
		switch {
		case u != nil && u.Kind == schema.KindUnion && len(tag.Numbers) != len(u.Members):
			c.errs = append(c.errs, &TagError{Type: owner, Field: sf.Name, Tag: sf.Tag.Get("pb"), Syntax: true,
				Msg: fmt.Sprintf("a union field needs one field number per member (%d), separated by |; the tag has %d", len(u.Members), len(tag.Numbers))})
		case (u == nil || u.Kind != schema.KindUnion) && len(tag.Numbers) > 1:
			c.errs = append(c.errs, &TagError{Type: owner, Field: sf.Name, Tag: sf.Tag.Get("pb"), Syntax: true,
				Msg: "several field numbers (a|b) are for a union field (schema.Union2 ... Union8); this field is not one"})
		}
	}
	c.walk(ft)
}
