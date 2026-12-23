package docsfmt

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Option is one "name[value]" option of an include directive.
type Option struct {
	Name, Value string
}

// Directive is a parsed include directive line:
//
//	{* path region[a,b] hl[2,5:7] title["x.go"] *}
//
// The grammar is docs/design/public-docs.md section 4.1.
type Directive struct {
	Line    int
	Indent  string // leading whitespace of the line (a directive inside a list item)
	Target  string // a repository-relative path, or "@fastapi" / "@matrix"
	Options []Option
	Raw     string // the line without its indentation
}

// Option names. The code options select and decorate a snippet; the golden
// options select a response or a part of an OpenAPI document.
const (
	OptRegion  = "region"
	OptHl      = "hl"
	OptTitle   = "title"
	OptLang    = "lang"
	OptFull    = "full"
	OptCase    = "case"
	OptShow    = "show"
	OptHeaders = "headers"
	OptPath    = "path"
)

var optionNames = map[string]bool{
	OptRegion: true, OptHl: true, OptTitle: true, OptLang: true, OptFull: true,
	OptCase: true, OptShow: true, OptHeaders: true, OptPath: true,
}

// IsDirectiveLine reports whether s looks like an include directive: after
// trimming, it starts with "{*" and ends with "*}".
func IsDirectiveLine(s string) bool {
	t := strings.TrimSpace(s)
	return strings.HasPrefix(t, "{*") && strings.HasSuffix(t, "*}") && len(t) >= 4
}

// ParseDirective parses one directive line. It returns (nil, nil) when the
// line is not a directive (see IsDirectiveLine), and an error when it is one
// but malformed.
func ParseDirective(line string) (*Directive, error) {
	if !IsDirectiveLine(line) {
		return nil, nil
	}
	trimmed := strings.TrimLeft(line, " \t")
	d := &Directive{Indent: line[:len(line)-len(trimmed)]}
	trimmed = strings.TrimRight(trimmed, " \t")
	d.Raw = trimmed
	inner := strings.TrimSpace(trimmed[2 : len(trimmed)-2])
	if !strings.HasPrefix(trimmed, "{* ") || !strings.HasSuffix(trimmed, " *}") {
		return d, fmt.Errorf("a directive is written {* target options *} with a space after {* and before *}")
	}
	if inner == "" {
		return d, fmt.Errorf("directive has no target")
	}
	target, rest, _ := strings.Cut(inner, " ")
	d.Target = target
	if strings.ContainsAny(target, "[]") {
		return d, fmt.Errorf("directive target %q is not a path (options go after a space: name[value])", target)
	}
	seen := map[string]bool{}
	rest = strings.TrimLeft(rest, " ")
	for rest != "" {
		i := 0
		for i < len(rest) && rest[i] >= 'a' && rest[i] <= 'z' {
			i++
		}
		name := rest[:i]
		if name == "" || i >= len(rest) || rest[i] != '[' {
			return d, fmt.Errorf("cannot parse options at %q (an option is name[value])", rest)
		}
		if !optionNames[name] {
			return d, fmt.Errorf("unknown option %q (known: region, hl, title, lang, full, case, show, headers, path)", name)
		}
		if seen[name] {
			return d, fmt.Errorf("option %q is given twice", name)
		}
		seen[name] = true
		body := rest[i+1:]
		var value string
		if name == OptTitle {
			if !strings.HasPrefix(body, `"`) {
				return d, fmt.Errorf(`title is written title["..."]`)
			}
			end := strings.Index(body[1:], `"]`)
			if end < 0 {
				return d, fmt.Errorf(`title[ is not closed with "]`)
			}
			value = body[1 : 1+end]
			rest = body[1+end+2:]
		} else {
			end := strings.IndexByte(body, ']')
			if end < 0 {
				return d, fmt.Errorf("option %s[ is not closed with ]", name)
			}
			value = body[:end]
			rest = body[end+1:]
		}
		d.Options = append(d.Options, Option{Name: name, Value: value})
		if rest != "" && rest[0] != ' ' {
			return d, fmt.Errorf("options are separated by spaces (at %q)", rest)
		}
		rest = strings.TrimLeft(rest, " ")
	}
	return d, nil
}

// Opt returns the value of the named option.
func (d *Directive) Opt(name string) (string, bool) {
	for _, o := range d.Options {
		if o.Name == name {
			return o.Value, true
		}
	}
	return "", false
}

// IsBuiltin reports whether the target is "@fastapi" or "@matrix".
func (d *Directive) IsBuiltin() bool { return strings.HasPrefix(d.Target, "@") }

// List splits a comma-separated option value ("a,b") and trims the items.
func List(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	parts := strings.Split(v, ",")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	return parts
}

// ParseHl parses a value such as "2,5:7" into the sorted, de-duplicated line
// numbers 2, 5, 6, 7. Numbers are 1-based; a range "a:b" is inclusive.
func ParseHl(v string) ([]int, error) {
	var nums []int
	seen := map[int]bool{}
	items := List(v)
	if len(items) == 0 {
		return nil, fmt.Errorf("hl[] is empty")
	}
	for _, it := range items {
		lo, hi := it, it
		if a, b, ok := strings.Cut(it, ":"); ok {
			lo, hi = a, b
		}
		l, err1 := strconv.Atoi(lo)
		h, err2 := strconv.Atoi(hi)
		if err1 != nil || err2 != nil || l < 1 || h < l {
			return nil, fmt.Errorf("hl item %q is not a line number (1-based) or a range a:b", it)
		}
		if h-l > 10000 {
			return nil, fmt.Errorf("hl range %q is too large", it)
		}
		for n := l; n <= h; n++ {
			if !seen[n] {
				seen[n] = true
				nums = append(nums, n)
			}
		}
	}
	slices.Sort(nums)
	return nums, nil
}
