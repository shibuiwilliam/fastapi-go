package routing

import (
	"errors"
	"math/rand"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// This file holds an independent, regexp-based port of Starlette's
// compile_path. RE2 has no lookahead, so the reference only handles the
// lookahead forms that have an exact RE2 equivalent:
//
//	(?:(?!c)[^/])+  ==  [^/c]+      (c a single character)
//	(?:(?!c).)*     ==  [^\nc]*     (c a single character)
//	[^/] and ""                     (empty literal)
//
// Patterns that need a longer lookahead are reported as unsupported and
// skipped by the comparison.

var (
	refParamRE = regexp.MustCompile(`\{([a-zA-Z_][a-zA-Z0-9_]*)(:[a-zA-Z_][a-zA-Z0-9_]*)?\}`)

	refConvertors = map[string]string{
		"str":   "[^/]+",
		"path":  ".*",
		"int":   "[0-9]+",
		"float": `[0-9]+(\.[0-9]+)?`,
		"uuid":  "[0-9a-fA-F]{8}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{4}-?[0-9a-fA-F]{12}",
	}
)

var errRefUnsupported = errors.New("lookahead longer than one character")

func refCompile(path string) (*regexp.Regexp, error) {
	isHost := !strings.HasPrefix(path, "/")
	var sb strings.Builder
	sb.WriteString(`^`)
	seen := map[string]bool{}
	dup := false
	idx := 0
	prevInSegment, prevWasPath := false, false
	for _, m := range refParamRE.FindAllStringSubmatchIndex(path, -1) {
		name := path[m[2]:m[3]]
		ctype := "str"
		if m[4] >= 0 {
			ctype = path[m[4]+1 : m[5]]
		}
		cre, ok := refConvertors[ctype]
		if !ok {
			return nil, errors.New("unknown convertor " + ctype)
		}
		literal := path[idx:m[0]]
		if strings.Contains(literal, "/") {
			prevInSegment = false
		}
		esc := regexp.QuoteMeta(literal)
		lone := utf8.RuneCountInString(literal) == 1
		if prevInSegment && cre == "[^/]+" {
			switch {
			case literal == "":
				cre = "[^/]"
			case lone:
				cre = "[^/" + esc + "]+"
			default:
				return nil, errRefUnsupported
			}
		} else if prevWasPath && cre == ".*" {
			switch {
			case literal == "":
				cre = ""
			case lone:
				cre = `[^\n` + esc + `]*`
			default:
				return nil, errRefUnsupported
			}
		}
		sb.WriteString(esc)
		sb.WriteString("(?P<" + name + ">" + cre + ")")
		if seen[name] {
			dup = true
		}
		seen[name] = true
		prevInSegment = refConvertors[ctype] == "[^/]+" || refConvertors[ctype] == ".*"
		prevWasPath = refConvertors[ctype] == ".*"
		idx = m[1]
	}
	if dup {
		return nil, errors.New("duplicated param")
	}
	tail := path[idx:]
	if isHost {
		if !strings.HasSuffix(tail, "]") {
			if i := strings.LastIndex(tail, ":"); i >= 0 {
				tail = tail[:i]
			}
		}
	}
	sb.WriteString(regexp.QuoteMeta(tail))
	sb.WriteString(`\z`)
	expr := sb.String()
	if isHost {
		expr = "(?i)" + expr
	}
	return regexp.Compile(expr)
}

func refMatch(re *regexp.Regexp, s string) (map[string]string, bool) {
	m := re.FindStringSubmatch(s)
	if m == nil {
		return nil, false
	}
	out := map[string]string{}
	for i, n := range re.SubexpNames() {
		if n != "" {
			out[n] = m[i]
		}
	}
	return out, true
}

func compareWithRef(t testing.TB, pattern, subject string) {
	t.Helper()
	if !utf8.ValidString(pattern) {
		return // Python str cannot hold it either
	}
	re, rerr := refCompile(pattern)
	p, err := Compile(pattern)
	if errors.Is(rerr, errRefUnsupported) {
		return
	}
	if (rerr != nil) != (err != nil) {
		t.Fatalf("pattern %q: reference err=%v, Compile err=%v", pattern, rerr, err)
	}
	if err != nil {
		return
	}
	if !utf8.ValidString(subject) {
		return // RE2 and Python differ on invalid UTF-8 by definition
	}
	want, wantOK := refMatch(re, subject)
	got, gotOK := matchMap(p, subject)
	if gotOK != wantOK || !eqMap(got, want) {
		t.Fatalf("pattern %q subject %q:\n  got  %v %v\n  want %v %v\n  regex %s", pattern, subject, got, gotOK, want, wantOK, re)
	}
}

func TestMatchAgainstRegexReference(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(42))
	lits := []string{"/", "/a", "-", ".", "/x/", "a", "b", "é", "/a/b", "(", ".-", ""}
	convs := []string{"", ":str", ":path", ":int", ":float", ":uuid"}
	atoms := []string{"a", "b", "-", ".", "/", "0", "1", "12", "é", "\n", "a-b", "1.5", "ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", "ec38df32ceda4cfa9b4a1aeb94ad551a", "X"}
	// Values that fit each convertor, to build subjects that mostly match.
	fills := map[string][]string{
		"":       {"a", "ab", "a-b", "a.b", "é", "x-y-z", "1", "-", "."},
		":str":   {"a", "ab", "a-b", "a.b", "é", "x-y-z", "1", "-", "."},
		":path":  {"", "a", "a/b", "a-b/c", "/", "x/y/z", "a.b"},
		":int":   {"0", "1", "12", "007"},
		":float": {"1", "1.5", "12.25", "0.0"},
		":uuid":  {"ec38df32-ceda-4cfa-9b4a-1aeb94ad551a", "ec38df32ceda4cfa9b4a1aeb94ad551a", "EC38DF32-ceda4cfa-9b4a-1aeb94ad551a"},
	}
	matched := 0
	for i := 0; i < 10000; i++ {
		var pat, sub strings.Builder
		pat.WriteString("/")
		sub.WriteString("/")
		for k, n := 0, 1+rng.Intn(4); k < n; k++ {
			l := lits[rng.Intn(len(lits))]
			c := convs[rng.Intn(len(convs))]
			pat.WriteString(l + "{p" + string(rune('a'+k)) + c + "}")
			sub.WriteString(l + fills[c][rng.Intn(len(fills[c]))])
		}
		l := lits[rng.Intn(len(lits))]
		pat.WriteString(l)
		sub.WriteString(l)
		subject := sub.String()
		switch rng.Intn(4) {
		case 0: // mutate: insert a random atom somewhere
			at := rng.Intn(len(subject) + 1)
			for at > 0 && at < len(subject) && subject[at]&0xC0 == 0x80 {
				at++
			}
			subject = subject[:at] + atoms[rng.Intn(len(atoms))] + subject[at:]
		case 1: // random subject
			var r strings.Builder
			r.WriteString("/")
			for k, n := 0, rng.Intn(9); k < n; k++ {
				r.WriteString(atoms[rng.Intn(len(atoms))])
			}
			subject = r.String()
		}
		if re, err := refCompile(pat.String()); err == nil {
			if _, ok := refMatch(re, subject); ok {
				matched++
			}
		}
		compareWithRef(t, pat.String(), subject)
	}
	if matched < 1000 {
		t.Errorf("only %d of 10000 generated cases match; the generator is too weak to be a useful comparison", matched)
	}
}

func TestMatchHostAgainstRegexReference(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(7))
	lits := []string{".", "a", "b", "example.org", ".Example.", "", "-"}
	atoms := []string{"a", "b", ".", "-", "example.org", "ex", "1"}
	for i := 0; i < 5000; i++ {
		pat := ""
		for k, n := 0, 1+rng.Intn(3); k < n; k++ {
			pat += lits[rng.Intn(len(lits))] + "{h" + string(rune('a'+k)) + "}"
		}
		pat += lits[rng.Intn(len(lits))]
		if strings.HasPrefix(pat, "/") {
			continue
		}
		var sub strings.Builder
		for k, n := 0, rng.Intn(8); k < n; k++ {
			sub.WriteString(atoms[rng.Intn(len(atoms))])
		}
		compareWithRef(t, pat, strings.ToLower(sub.String()))
	}
}

func FuzzCompileMatch(f *testing.F) {
	for _, s := range [][2]string{
		{"/users/{username}", "/users/tom"},
		{"/date/{year}-{month}-{day}", "/date/2024-Q1-05-06"},
		{"/files/{page}.{lang}.html", "/files/a.b.en.html"},
		{"/adj/{a}{b}{c}{d}/end", "/adj/abcdef/end"},
		{"/joined/{a:path}{b:path}", "/joined/hello"},
		{"/f/{x:float}/{u:uuid}", "/f/1.5/ec38df32-ceda-4cfa-9b4a-1aeb94ad551a"},
		{"/{id}/{id}", "/a/b"},
		{"/{a:nope}", "/x"},
		{"{sub}.example.org:80", "a.example.org"},
		{"/{", "/{"},
		{"/{a:int}-{b:int}", "/1-2"},
	} {
		f.Add(s[0], s[1])
	}
	f.Fuzz(func(t *testing.T, pattern, subject string) {
		if len(pattern) > 200 || len(subject) > 400 {
			return
		}
		compareWithRef(t, pattern, subject)
		// Table lookups must agree with a plain Match whatever the input.
		if p, err := Compile(pattern); err == nil && !p.IsHost() {
			var b TableBuilder
			if _, err := b.Add(Entry{Pattern: p, Scopes: ScopeHTTP}); err != nil {
				t.Fatal(err)
			}
			tb := b.Build()
			var a, c Params
			idx, m := tb.Lookup(ScopeHTTP, subject, "GET", &a)
			if ok := p.Match(subject, &c); ok != (m == MatchFull) || (ok && (idx != 0 || !eqMap(a.Map(), c.Map()))) {
				t.Fatalf("table %v/%d vs match %v for %q ~ %q", m, idx, ok, pattern, subject)
			}
		}
	})
}
