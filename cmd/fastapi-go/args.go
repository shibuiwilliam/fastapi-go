package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// A small option parser in the style of click and of uvicorn's flags: "--name value",
// "--name=value", "--flag/--no-flag" pairs, repeatable options, positional arguments anywhere
// and "--" before the rest, which is passed on unchanged. Short options are "-o" only.

type optKind int

const (
	optString optKind = iota // --name value
	optInt                   // --name 8000
	optBool                  // --name
	optToggle                // --name / --no-name
	optMulti                 // --name a --name b
)

type optDef struct {
	name  string // "port" for --port
	short string // "o" for -o
	kind  optKind
}

// usageError is an error of the command line (exit code 2, as click's).
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

func usagef(format string, args ...any) error { return &usageError{fmt.Sprintf(format, args...)} }

// errHelp is what parse returns for --help.
var errHelp = errors.New("help requested")

// parsed is the result of parse.
type parsed struct {
	strs  map[string]string
	multi map[string][]string
	bools map[string]bool // set flags and toggles: the value
	pos   []string
	rest  []string // after "--"
}

func (p *parsed) str(name, def string) string {
	if v, ok := p.strs[name]; ok {
		return v
	}
	return def
}

// has reports whether a flag, toggle or option was given.
func (p *parsed) has(name string) bool {
	if _, ok := p.bools[name]; ok {
		return true
	}
	if _, ok := p.strs[name]; ok {
		return true
	}
	_, ok := p.multi[name]
	return ok
}

// parse reads args against defs. --help and -h give errHelp.
func parse(defs []optDef, args []string) (*parsed, error) {
	byLong := map[string]optDef{}
	byShort := map[string]optDef{}
	for _, d := range defs {
		byLong["--"+d.name] = d
		if d.kind == optToggle {
			byLong["--no-"+d.name] = d
		}
		if d.short != "" {
			byShort["-"+d.short] = d
		}
	}
	p := &parsed{strs: map[string]string{}, multi: map[string][]string{}, bools: map[string]bool{}}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			p.rest = append(p.rest, args[i+1:]...)
			return p, nil
		case a == "--help" || a == "-h":
			return nil, errHelp
		case a == "-" || !strings.HasPrefix(a, "-"):
			p.pos = append(p.pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(a, "=")
		d, ok := byLong[name]
		if !ok {
			d, ok = byShort[name]
		}
		if !ok {
			return nil, usagef("No such option: %s", name)
		}
		switch d.kind {
		case optBool, optToggle:
			if hasVal {
				return nil, usagef("Option '%s' does not take a value.", name)
			}
			p.bools[d.name] = !strings.HasPrefix(name, "--no-")
			continue
		}
		if !hasVal {
			if i+1 >= len(args) {
				return nil, usagef("Option '%s' requires an argument.", name)
			}
			i++
			val = args[i]
		}
		switch d.kind {
		case optInt:
			if _, err := strconv.Atoi(val); err != nil {
				return nil, usagef("Invalid value for '--%s': %q is not a valid integer.", d.name, val)
			}
			p.strs[d.name] = val
		case optMulti:
			p.multi[d.name] = append(p.multi[d.name], val)
		default:
			p.strs[d.name] = val
		}
	}
	return p, nil
}
