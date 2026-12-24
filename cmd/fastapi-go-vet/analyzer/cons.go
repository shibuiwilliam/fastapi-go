package analyzer

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
)

// itemsPrefix turns a constraint tag into the same constraint on the elements of
// a slice, an array or a map (`items_gt:"0"`).
const itemsPrefix = "items_"

// itemKeys are the constraint tags that may follow itemsPrefix.
var itemKeys = []string{"gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length", "pattern", "enum"}

// number is a numeric constraint value.
type number struct {
	raw   string
	isInt bool
	f     float64
}

func parseNumber(key, s string) (*number, error) {
	if _, err := strconv.ParseInt(s, 10, 64); err == nil {
		f, _ := strconv.ParseFloat(s, 64)
		return &number{raw: s, isInt: true, f: f}, nil
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil, fmt.Errorf("%s: %q is not a finite number", key, s)
	}
	return &number{raw: s, f: f}, nil
}

func parseLength(key, s string) (*int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return nil, fmt.Errorf("%s: %q is not a non-negative integer", key, s)
	}
	return &n, nil
}

// cons holds the constraint tags of one level (the value, or its elements).
type cons struct {
	gt, ge, lt, le, multipleOf *number
	minLen, maxLen             *int
	pattern                    *string
	enum                       []string
	hasEnum                    bool
	// order lists the tags that parsed, in the order of the checks.
	order []string
}

func (c *cons) empty() bool { return len(c.order) == 0 }

// number returns the numeric bound of the tag name.
func (c *cons) number(name string) *number {
	switch name {
	case "gt":
		return c.gt
	case "ge":
		return c.ge
	case "lt":
		return c.lt
	case "le":
		return c.le
	case "multiple_of":
		return c.multipleOf
	}
	return nil
}

// set parses the constraint tag name (gt, ge, ... enum) with value into c. key
// is the key as written (items_gt), for the messages. It reports false when name
// is not a constraint tag.
func (c *cons) set(key, name, value string) (ok bool, err error) {
	ok = true
	switch name {
	case "gt":
		c.gt, err = parseNumber(key, value)
	case "ge":
		c.ge, err = parseNumber(key, value)
	case "lt":
		c.lt, err = parseNumber(key, value)
	case "le":
		c.le, err = parseNumber(key, value)
	case "multiple_of":
		c.multipleOf, err = parseNumber(key, value)
		if err == nil && c.multipleOf.f <= 0 {
			err = fmt.Errorf("%s: %q must be greater than 0", key, value)
			c.multipleOf = nil
		}
	case "min_length":
		c.minLen, err = parseLength(key, value)
	case "max_length":
		c.maxLen, err = parseLength(key, value)
	case "pattern":
		if _, cerr := regexp.Compile(value); cerr != nil {
			err = fmt.Errorf("%s: invalid regular expression %q: %w", key, value, cerr)
		} else {
			c.pattern = &value
		}
	case "enum":
		c.enum, err = parseEnum(value)
		if err != nil && key != name {
			err = fmt.Errorf("%s: %w", key, err)
		}
		c.hasEnum = err == nil
	default:
		return false, nil
	}
	if err == nil {
		c.order = append(c.order, name)
	}
	return ok, err
}

// parseEnum splits an `enum:"a,b"` value; "\," and "\\" escape a comma and a
// backslash.
func parseEnum(v string) ([]string, error) {
	if v == "" {
		return nil, fmt.Errorf("enum: no members")
	}
	var out []string
	var cur strings.Builder
	for i := 0; i < len(v); i++ {
		switch c := v[i]; c {
		case '\\':
			if i+1 >= len(v) || (v[i+1] != ',' && v[i+1] != '\\') {
				return nil, fmt.Errorf("enum: invalid escape in %q (only \\, and \\\\ are allowed)", v)
			}
			i++
			cur.WriteByte(v[i])
		case ',':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, cur.String()), nil
}

// fieldTags is what the analyzer reads of the tags of one field.
type fieldTags struct {
	source sourceTag
	own    cons
	items  *cons
	// hasDefault, required and the other booleans of the metadata.
	hasDefault bool
	required   bool
	// firstConstraint is the first constraint / default / documentation key, or "".
	firstConstraint string
}

// constraintKeys are the tags that are meaningful on a parameter or body field,
// and therefore rejected on a depends / security field.
var constraintKeys = toSet("gt", "ge", "lt", "le", "multiple_of", "min_length", "max_length",
	"pattern", "enum", "format", "default", "required", "title", "description", "examples",
	"deprecated", "hidden", "discriminator", "union_mode")

// parseFieldTags reads the constraint and metadata tags of a field and returns the
// mistakes in their values (internal/reflectx.ParseFieldTags).
func parseFieldTags(pairs []tagPair, source sourceTag) (ft fieldTags, errs []string) {
	ft.source = source
	for _, p := range pairs {
		if (constraintKeys[p.key] || strings.HasPrefix(p.key, itemsPrefix)) && ft.firstConstraint == "" {
			ft.firstConstraint = p.key
		}
		if strings.HasPrefix(p.key, itemsPrefix) {
			name := strings.TrimPrefix(p.key, itemsPrefix)
			if strings.HasPrefix(name, itemsPrefix) {
				errs = append(errs, fmt.Sprintf("%s: only one level of items_ exists (the constraints of the elements of the elements are not supported: give the inner type a named type with a Validate method)", p.key))
				continue
			}
			if ft.items == nil {
				ft.items = &cons{}
			}
			ok, err := ft.items.set(p.key, name, p.value)
			if !ok {
				errs = append(errs, fmt.Sprintf("unknown tag %q: the tags that may follow %q are %s", p.key, itemsPrefix, strings.Join(itemKeys, ", ")))
			} else if err != nil {
				errs = append(errs, err.Error())
			}
			continue
		}
		if ok, err := ft.own.set(p.key, p.key, p.value); ok {
			if err != nil {
				errs = append(errs, err.Error())
			}
			continue
		}
		var err error
		switch p.key {
		case "default":
			ft.hasDefault = true
		case "examples":
			b := []byte(p.value)
			if !json.Valid(b) || !bytes.HasPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte("[")) {
				err = fmt.Errorf("examples: %q is not a JSON array", p.value)
			}
		case "deprecated", "hidden":
			_, err = parseBool(p.key, p.value)
		case "required":
			ft.required, err = parseBool(p.key, p.value)
		case "union_mode":
			switch p.value {
			case "smart", "left_to_right":
			default:
				err = fmt.Errorf("union_mode: %q must be %q or %q", p.value, "smart", "left_to_right")
			}
		}
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	if ft.required && ft.hasDefault {
		errs = append(errs, "required and default cannot be combined")
	}
	if s := source.key; (s == "depends" || s == "security") && ft.firstConstraint != "" {
		errs = append(errs, fmt.Sprintf("tag %q is not allowed on a %s field", ft.firstConstraint, s))
	}
	return ft, errs
}

// parseBool implements the boolean tag rule of docs/design/api.md section 4.2: ""
// and "true" are true, "false" is false, anything else is an error.
func parseBool(key, v string) (bool, error) {
	switch v {
	case "", "true":
		return true, nil
	case "false":
		return false, nil
	}
	return false, fmt.Errorf("%s: %q is not a boolean (use \"\", \"true\" or \"false\")", key, v)
}

// modelConfigErrors checks the tags of a blank field, the model configuration of
// docs/design/api.md section 4.3.
func modelConfigErrors(pairs []tagPair) (errs []string) {
	for _, p := range pairs {
		switch p.key {
		case "extra":
			switch p.value {
			case "forbid", "allow", "ignore":
			default:
				errs = append(errs, fmt.Sprintf("extra: %q must be forbid, allow or ignore", p.value))
			}
		case "examples":
			b := []byte(p.value)
			if !json.Valid(b) || !bytes.HasPrefix(bytes.TrimLeft(b, " \t\r\n"), []byte("[")) {
				errs = append(errs, fmt.Sprintf("examples: %q is not a JSON array", p.value))
			}
		case "val_json_bytes", "ser_json_bytes":
			switch p.value {
			case "utf8", "base64", "hex":
			default:
				errs = append(errs, fmt.Sprintf("%s: %q must be utf8, base64 or hex", p.key, p.value))
			}
		}
	}
	return errs
}

// applicability reports the constraints of c that do not suit a value of shape s
// (the allowed pairings of schema.checkConstraints, which follow pydantic's
// constraint_schema_pairings). prefix is "" for the value itself and "items_" for
// the elements. Nothing is reported for an unclassified shape.
func applicability(c *cons, s shape, prefix string) (errs []string) {
	if s.kind == kUnknown {
		return nil
	}
	numeric := s.kind == kInt || s.kind == kUint || s.kind == kFloat
	inequality := numeric || s.kind == kTime || s.kind == kDuration
	multiple := numeric || s.kind == kDuration
	text := s.kind == kString
	minLen := text || s.kind == kBytes || s.kind == kSlice || s.kind == kMap
	bad := func(tag string) {
		errs = append(errs, fmt.Sprintf("%s%s does not apply to %s", prefix, tag, s.name))
	}
	if c.hasEnum {
		switch s.kind {
		case kString, kInt, kUint, kFloat, kBool:
		default:
			bad("enum")
		}
		for _, tag := range c.order {
			if tag != "enum" {
				errs = append(errs, fmt.Sprintf("tag %q cannot be combined with %q", prefix+"enum", prefix+tag))
				break
			}
		}
		errs = append(errs, enumMemberErrors(c.enum, s, prefix)...)
		return errs
	}
	for _, tag := range c.order {
		switch tag {
		case "gt", "ge", "lt", "le":
			if !inequality {
				bad(tag)
			}
		case "multiple_of":
			if !multiple {
				bad(tag)
			}
		case "min_length", "max_length":
			if !minLen {
				bad(tag)
			}
		case "pattern":
			if !text {
				bad(tag)
			}
		}
	}
	if s.kind == kInt || s.kind == kUint {
		for _, tag := range []string{"gt", "ge", "lt", "le", "multiple_of"} {
			if n := c.number(tag); n != nil && !isIntegral(n) {
				errs = append(errs, fmt.Sprintf("tag %q: %s is not an integer (pydantic: '%s' must be coercible to an integer)", prefix+tag, n.raw, tag))
			}
		}
	}
	if c.minLen != nil && c.maxLen != nil && *c.minLen > *c.maxLen {
		errs = append(errs, fmt.Sprintf("%smin_length (%d) is greater than %smax_length (%d)", prefix, *c.minLen, prefix, *c.maxLen))
	}
	return errs
}

// isIntegral reports whether the bound reads as an integer (an integer of any
// size, or a float with no fractional part).
func isIntegral(n *number) bool {
	if n.isInt {
		return true
	}
	if _, ok := new(big.Int).SetString(n.raw, 10); ok {
		return true
	}
	return n.f == math.Trunc(n.f)
}

// enumMemberErrors checks that each member of an enum tag reads as a value of the
// type (schema.parseLiteral) and that there are no duplicates.
func enumMemberErrors(members []string, s shape, prefix string) (errs []string) {
	seen := map[any]bool{}
	for _, m := range members {
		var v any
		var err error
		switch s.kind {
		case kString:
			v = m
		case kInt:
			v, err = strconv.ParseInt(m, 10, s.bits)
		case kUint:
			v, err = strconv.ParseUint(m, 10, s.bits)
		case kFloat:
			var f float64
			f, err = strconv.ParseFloat(m, s.bits)
			if err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
				err = fmt.Errorf("not a finite number")
			}
			v = f
		case kBool:
			switch m {
			case "true":
				v = true
			case "false":
				v = false
			default:
				err = fmt.Errorf("not a bool")
			}
		default:
			return errs
		}
		if err != nil {
			errs = append(errs, fmt.Sprintf("tag %q: member %q is not valid for %s: %v", prefix+"enum", m, s.name, err))
			continue
		}
		if seen[v] {
			errs = append(errs, fmt.Sprintf("tag %q: duplicate member %q", prefix+"enum", m))
		}
		seen[v] = true
	}
	return errs
}
