package uvicorn

import (
	"os"
	"strings"
)

// loadEnvFile loads a dotenv file into the environment the way python-dotenv's
// load_dotenv(override=False) does, which is what uvicorn's --env-file calls:
// variables that are already set are kept. It reports whether the file
// existed; a missing file is not an error (load_dotenv returns False).
func loadEnvFile(path string, env envAccess) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	applyEnvFile(string(data), env)
	return true, nil
}

// applyEnvFile parses dotenv text and sets the variables that are not set yet.
//
// Supported, as in python-dotenv: "KEY=value" with an optional "export "
// prefix, "#" comments (a "#" in an unquoted value starts a comment only after
// blanks), single quotes (only \\ and \' are escapes), double quotes (the
// escapes \\ \' \" \a \b \f \n \r \t \v, and values that span lines),
// "${NAME}" and "${NAME:-default}" expansion (the environment first, then
// earlier lines of the file), and a bare "KEY" that sets nothing. A line that
// cannot be parsed is skipped.
func applyEnvFile(text string, env envAccess) {
	fileVars := map[string]string{}
	lookup := func(name string) (string, bool) {
		if v, ok := env.lookup(name); ok {
			return v, true
		}
		v, ok := fileVars[name]
		return v, ok
	}
	type binding struct{ key, value string }
	var bindings []binding

	p := &envParser{s: text}
	for {
		key, value, hasValue, ok, eof := p.next()
		if eof {
			break
		}
		if !ok || !hasValue {
			continue
		}
		value = expandVariables(value, lookup)
		fileVars[key] = value
		bindings = append(bindings, binding{key, value})
	}
	// The last binding of a key wins within the file; the environment wins over
	// the file.
	last := map[string]string{}
	var order []string
	for _, b := range bindings {
		if _, seen := last[b.key]; !seen {
			order = append(order, b.key)
		}
		last[b.key] = b.value
	}
	for _, k := range order {
		if _, set := env.lookup(k); !set {
			env.set(k, last[k])
		}
	}
}

type envParser struct {
	s   string
	pos int
}

func isBlank(c byte) bool { return c == ' ' || c == '\t' || c == '\f' || c == '\v' }

func (p *envParser) skipBlanks() {
	for p.pos < len(p.s) && isBlank(p.s[p.pos]) {
		p.pos++
	}
}

func (p *envParser) skipLine() {
	for p.pos < len(p.s) && p.s[p.pos] != '\n' && p.s[p.pos] != '\r' {
		p.pos++
	}
	p.eol()
}

// eol consumes one line terminator.
func (p *envParser) eol() {
	if p.pos < len(p.s) && p.s[p.pos] == '\r' {
		p.pos++
	}
	if p.pos < len(p.s) && p.s[p.pos] == '\n' {
		p.pos++
	}
}

// next parses one statement. ok is false for a line that cannot be parsed
// (already skipped), hasValue is false for a bare key.
func (p *envParser) next() (key, value string, hasValue, ok, eof bool) {
	for {
		p.skipBlanks()
		if p.pos >= len(p.s) {
			return "", "", false, false, true
		}
		switch p.s[p.pos] {
		case '\n', '\r':
			p.eol()
			continue
		case '#':
			p.skipLine()
			continue
		}
		break
	}
	start := p.pos
	if strings.HasPrefix(p.s[p.pos:], "export") && p.pos+6 < len(p.s) && isBlank(p.s[p.pos+6]) {
		p.pos += 6
		p.skipBlanks()
		if p.pos >= len(p.s) {
			return "", "", false, false, true
		}
	}
	// The key: quoted, or up to "=", "#" or a blank.
	switch c := p.s[p.pos]; c {
	case '\'', '"':
		end := strings.IndexByte(p.s[p.pos+1:], c)
		if end < 0 {
			p.pos = start
			p.skipLine()
			return "", "", false, false, false
		}
		key = p.s[p.pos+1 : p.pos+1+end]
		p.pos += end + 2
	default:
		k := p.pos
		for p.pos < len(p.s) && !isBlank(p.s[p.pos]) && p.s[p.pos] != '=' && p.s[p.pos] != '#' &&
			p.s[p.pos] != '\n' && p.s[p.pos] != '\r' {
			p.pos++
		}
		key = p.s[k:p.pos]
	}
	if key == "" {
		p.pos = start
		p.skipLine()
		return "", "", false, false, false
	}
	p.skipBlanks()
	if p.pos >= len(p.s) || p.s[p.pos] != '=' {
		// A bare key (or garbage after it): nothing to set.
		p.skipLine()
		return key, "", false, true, false
	}
	p.pos++ // '='
	p.skipBlanks()
	if p.pos < len(p.s) && (p.s[p.pos] == '\'' || p.s[p.pos] == '"') {
		q := p.s[p.pos]
		if v, end, good := scanQuoted(p.s, p.pos, q); good {
			p.pos = end
			p.skipLine() // a comment, or anything else on the line, is ignored
			return key, v, true, true, false
		}
		// An unterminated quote is read as an unquoted value, as python-dotenv does.
	}
	k := p.pos
	for p.pos < len(p.s) && p.s[p.pos] != '\n' && p.s[p.pos] != '\r' {
		p.pos++
	}
	raw := p.s[k:p.pos]
	p.eol()
	return key, stripComment(raw), true, true, false
}

// stripComment removes an inline comment (blanks followed by "#") and trailing
// blanks from an unquoted value.
func stripComment(v string) string {
	for i := 0; i < len(v); i++ {
		if v[i] == '#' && i > 0 && isBlank(v[i-1]) {
			v = v[:i]
			break
		}
	}
	return strings.TrimRight(v, " \t\f\v")
}

// scanQuoted reads a quoted value that starts at s[i] (the opening quote) and
// returns the unescaped text and the index after the closing quote.
func scanQuoted(s string, i int, q byte) (string, int, bool) {
	var b strings.Builder
	for j := i + 1; j < len(s); j++ {
		c := s[j]
		switch {
		case c == '\\' && j+1 < len(s):
			n := s[j+1]
			if q == '\'' {
				if n == '\\' || n == '\'' {
					b.WriteByte(n)
					j++
					continue
				}
			} else if r, ok := doubleQuoteEscape(n); ok {
				b.WriteByte(r)
				j++
				continue
			}
			b.WriteByte(c)
		case c == q:
			return b.String(), j + 1, true
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, false
}

func doubleQuoteEscape(n byte) (byte, bool) {
	switch n {
	case '\\', '\'', '"':
		return n, true
	case 'a':
		return '\a', true
	case 'b':
		return '\b', true
	case 'f':
		return '\f', true
	case 'n':
		return '\n', true
	case 'r':
		return '\r', true
	case 't':
		return '\t', true
	case 'v':
		return '\v', true
	}
	return 0, false
}

// expandVariables replaces ${NAME} and ${NAME:-default} (python-dotenv's
// interpolation). A name that is not set expands to its default, or to "".
func expandVariables(v string, lookup func(string) (string, bool)) string {
	if !strings.Contains(v, "${") {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		if v[i] == '$' && i+1 < len(v) && v[i+1] == '{' {
			if end := strings.IndexByte(v[i+2:], '}'); end >= 0 {
				body := v[i+2 : i+2+end]
				name, def, hasDef := strings.Cut(body, ":-")
				if !strings.Contains(name, ":") {
					if val, ok := lookup(name); ok {
						b.WriteString(val)
					} else if hasDef {
						b.WriteString(def)
					}
					i += end + 3
					continue
				}
			}
		}
		b.WriteByte(v[i])
		i++
	}
	return b.String()
}
