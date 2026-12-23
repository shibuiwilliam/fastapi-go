package routing

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// This file replays testdata/starlette/golden.json, which
// testdata/starlette/gen_golden.py recorded by calling the real Starlette
// routing code (compile_path, Route / Mount / Host / WebSocketRoute and the
// Router.app match loop) at the pinned reference commit. There is no -update
// flag: only the Python generator may write the golden file.
//
// ROUTING_GOLDEN=<file> replays an additional corpus (for example one produced
// by `gen_golden.py 20000 7`) after the committed one. ROUTING_GOLDEN_ALL=1
// lists every disagreement instead of the 20 smallest per family.

type sgMeta struct {
	StarletteCommit string `json:"starlette_commit"`
	Python          string `json:"python"`
	IntMaxStrDigits int    `json:"int_max_str_digits"`
	Seed            int64  `json:"seed"`
}

// sgConv is a converted value: ["str"|"int"|"float"|"uuid", text] or
// ["err", "<Type>: <message>"].
type sgConv = []string

type sgRes struct {
	Raw       []string `json:"raw"`
	Conv      []sgConv `json:"conv"`
	Matched   string   `json:"matched"`
	Remaining string   `json:"remaining"`
	Root      string   `json:"root"`
	Err       string   `json:"err"` // an exception raised by matches()
}

type sgValue struct {
	T string `json:"t"`
	V string `json:"v"`
}

type sgURLRes struct {
	OK      *string  `json:"ok"`
	NoMatch bool     `json:"nomatch"`
	Err     string   `json:"err"`
	Rem     []string `json:"rem"`
}

// sgQuery is [scope, path, method, index, kind, raw].
type sgQuery struct {
	Scope, Path, Method string
	Index               int
	Kind                string
	Raw                 []string
}

// The cases are JSON arrays; these decoders give the tuples names.

func (q *sgQuery) UnmarshalJSON(b []byte) error {
	var a [6]json.RawMessage
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	for i, dst := range []any{&q.Scope, &q.Path, &q.Method, &q.Index, &q.Kind, &q.Raw} {
		if err := json.Unmarshal(a[i], dst); err != nil {
			return err
		}
	}
	return nil
}

func unmarshalTuple(b []byte, dsts ...any) error {
	a := make([]json.RawMessage, len(dsts))
	if err := json.Unmarshal(b, &a); err != nil {
		return err
	}
	if len(a) != len(dsts) {
		return fmt.Errorf("want %d elements, got %d", len(dsts), len(a))
	}
	for i, d := range dsts {
		if err := json.Unmarshal(a[i], d); err != nil {
			return err
		}
	}
	return nil
}

type sgMatchCase struct {
	Path string
	Res  *sgRes
}

func (c *sgMatchCase) UnmarshalJSON(b []byte) error { return unmarshalTuple(b, &c.Path, &c.Res) }

type sgMountCase struct {
	Path, Root, RoutePath string
	Res                   *sgRes
}

func (c *sgMountCase) UnmarshalJSON(b []byte) error {
	return unmarshalTuple(b, &c.Path, &c.Root, &c.RoutePath, &c.Res)
}

type sgHostCase struct {
	Header string
	Res    *sgRes
}

func (c *sgHostCase) UnmarshalJSON(b []byte) error { return unmarshalTuple(b, &c.Header, &c.Res) }

type sgURLCase struct {
	Params map[string]sgValue
	Res    sgURLRes
}

func (c *sgURLCase) UnmarshalJSON(b []byte) error { return unmarshalTuple(b, &c.Params, &c.Res) }

type sgFile struct {
	Meta    sgMeta `json:"meta"`
	Compile []struct {
		P    string     `json:"p"`
		Err  string     `json:"err"`
		Fmt  string     `json:"fmt"`
		Conv [][]string `json:"conv"`
	} `json:"compile"`
	Match []struct {
		P     string        `json:"p"`
		Cases []sgMatchCase `json:"cases"`
	} `json:"match"`
	URLPath []struct {
		P     string      `json:"p"`
		Cases []sgURLCase `json:"cases"`
	} `json:"urlpath"`
	Replace []struct {
		P     string      `json:"p"`
		Cases []sgURLCase `json:"cases"`
	} `json:"replace"`
	Mount []struct {
		P     string        `json:"p"`
		Err   string        `json:"err"`
		MPath string        `json:"mpath"`
		Fmt   string        `json:"fmt"`
		Cases []sgMountCase `json:"cases"`
	} `json:"mount"`
	Host []struct {
		P     string       `json:"p"`
		Err   string       `json:"err"`
		Fmt   string       `json:"fmt"`
		Cases []sgHostCase `json:"cases"`
	} `json:"host"`
	Table []struct {
		Routes []struct {
			K string   `json:"k"`
			P string   `json:"p"`
			M []string `json:"m"`
		} `json:"routes"`
		Q []sgQuery `json:"q"`
	} `json:"table"`
}

// sgDiff is one disagreement between Starlette and this package.
type sgDiff struct {
	family  string
	pattern string
	input   string
	want    string // Starlette
	got     string // routing
	kind    string // set when the difference has a registered explanation
}

func (d sgDiff) size() int { return len(d.pattern) + len(d.input) }

// knownDiffs lists the differences from Starlette that are intended or
// unavoidable. Keep it minimal: every entry needs a reason, and an entry only
// excuses the diffs that carry its kind (set where the diff is detected).
var knownDiffs = map[string]string{
	// Python 3.11+ limits int <-> str conversion to sys.int_info
	// default_max_str_digits (4300) digits, so int("9" * 4301) raises
	// ValueError inside Route.matches (an unhandled error: a 500). Go
	// integers are not bounded this way: IntegerConvertor.Convert returns a
	// *big.Int. The limit is a property of the Python interpreter, not of
	// Starlette's routing, and failing a request with a 500 for a long
	// number is not something to copy.
	"int-digit-limit": "Python's int() refuses more than 4300 digits (interpreter limit); Go returns a *big.Int",
	// The ValueError texts of int() / float() embed repr() of the offending
	// string (a backslash-x is shown as '\\x'); Go formats it with '%s'. Only
	// the text of an error that is a programming mistake (a bad url_for
	// value) differs; the failure itself is reproduced.
	"py-repr-in-message": "ValueError text embeds Python repr() of the value; Go uses '%s'",
	// Python's int() accepts a uuid.UUID (it defines __int__), so
	// url_path_for(id=uuid4()) on an {id:int} parameter produces the 128-bit
	// integer in decimal. Go's IntegerConvertor.ToString does not accept a
	// routing.UUID: a UUID is not a number, the result is a nonsense path, and
	// the ParamError tells the caller about the mistake. Decided not to
	// reproduce (PLAN decision log). Only diffs where a uuid value is given to
	// an int convertor and Go rejects exactly that value are excused.
	"uuid-as-int": "Python int(uuid.UUID) succeeds (128-bit integer); Go rejects a UUID for an int convertor (decided not to reproduce)",
	// Host patterns match with ASCII case folding (Pattern.fold). Python's
	// re.IGNORECASE folds Unicode (U+017F LATIN SMALL LETTER LONG S matches
	// "s", U+0130 matches "i"). Host names are ASCII on the wire (IDNs are
	// punycode), and a Host header is validated against an ASCII class
	// before it is matched, so only a non-ASCII literal in a host pattern
	// can tell the two apart.
	"host-unicode-fold": "Python's re.IGNORECASE folds Unicode; Go folds ASCII only (non-ASCII literal in a host pattern)",
}

func loadStarletteGolden(tb testing.TB, path string) *sgFile {
	tb.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	var g sgFile
	if err := json.Unmarshal(raw, &g); err != nil {
		tb.Fatalf("%s: %v", path, err)
	}
	return &g
}

// TestStarletteGoldenVersionsMatchPins keeps the recorded Starlette commit in
// step with the Makefile pin (STARLETTE_SHA, used by `make ref`).
func TestStarletteGoldenVersionsMatchPins(t *testing.T) {
	t.Parallel()
	g := loadStarletteGolden(t, "testdata/starlette/golden.json")
	if g.Meta.Python == "" || g.Meta.IntMaxStrDigits != 4300 {
		t.Errorf("unexpected golden meta: %+v (the int-digit-limit known diff assumes a 4300 digit limit)", g.Meta)
	}
	mk, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Skipf("no Makefile: %v", err)
	}
	m := regexp.MustCompile(`(?m)^STARLETTE_SHA\s*:=\s*(\w+)`).FindSubmatch(mk)
	if m == nil || string(m[1]) != g.Meta.StarletteCommit {
		t.Errorf("golden.json recorded starlette %s, Makefile pins %s: regenerate with testdata/starlette/gen_golden.py", g.Meta.StarletteCommit, m)
	}
}

// TestStarletteGolden replays every recorded case against this package and
// reports the disagreements, smallest first.
func TestStarletteGolden(t *testing.T) {
	t.Parallel()
	files := []string{"testdata/starlette/golden.json"}
	if p := os.Getenv("ROUTING_GOLDEN"); p != "" {
		files = append(files, p)
	}
	for _, f := range files {
		g := loadStarletteGolden(t, f)
		var r sgReplay
		r.run(g)
		t.Logf("%s: %d compile, %d match, %d urlpath, %d replace, %d mount, %d host, %d table queries; %d known diffs",
			f, r.n["compile"], r.n["match"], r.n["urlpath"], r.n["replace"], r.n["mount"], r.n["host"], r.n["table"], len(r.known))
		for kind, ds := range r.known {
			t.Logf("known diff %q (%d cases): %s", kind, ds, knownDiffs[kind])
		}
		if floor := map[string]int{"compile": 500, "match": 9000, "urlpath": 5000, "replace": 2500, "mount": 1000, "host": 1400, "table": 6000}; f == files[0] {
			for fam, n := range floor {
				if r.n[fam] < n {
					t.Errorf("%s: only %d %s cases replayed, want at least %d", f, r.n[fam], fam, n)
				}
			}
		}
		r.report(t, f)
	}
}

type sgReplay struct {
	n     map[string]int
	diffs []sgDiff
	known map[string]int
}

func (r *sgReplay) add(d sgDiff) {
	if d.kind != "" {
		if _, ok := knownDiffs[d.kind]; !ok {
			panic("unregistered known-diff kind " + d.kind)
		}
		if r.known == nil {
			r.known = map[string]int{}
		}
		r.known[d.kind]++
		return
	}
	r.diffs = append(r.diffs, d)
}

func (r *sgReplay) nKnown() (n int) {
	for _, c := range r.known {
		n += c
	}
	return n
}

// report fails one subtest per family so that a disagreement in one family
// does not hide that the others agree.
func (r *sgReplay) report(t *testing.T, file string) {
	limit := 20 // ROUTING_GOLDEN_ALL=1 lists every disagreement
	if os.Getenv("ROUTING_GOLDEN_ALL") != "" {
		limit = len(r.diffs)
	}
	for _, fam := range []string{"compile", "match", "urlpath", "replace", "mount", "host", "table"} {
		var ds []sgDiff
		for _, d := range r.diffs {
			if d.family == fam {
				ds = append(ds, d)
			}
		}
		t.Run(fam, func(t *testing.T) {
			if len(ds) == 0 {
				return
			}
			sort.SliceStable(ds, func(i, j int) bool { return ds[i].size() < ds[j].size() })
			var sb strings.Builder
			fmt.Fprintf(&sb, "%s: %d of %d %s cases disagree with Starlette (smallest first)\n", file, len(ds), r.n[fam], fam)
			for i, d := range ds {
				if i == limit {
					fmt.Fprintf(&sb, "  ... and %d more (ROUTING_GOLDEN_ALL=1 lists all)\n", len(ds)-i)
					break
				}
				fmt.Fprintf(&sb, "  pattern=%q input=%q\n    starlette: %s\n    routing:   %s\n", clipN(d.pattern, 300), clipN(d.input, 200), clipN(d.want, 400), clipN(d.got, 400))
			}
			t.Error(sb.String())
		})
	}
}

func (r *sgReplay) run(g *sgFile) {
	r.n = map[string]int{}
	r.replayCompile(g)
	r.replayMatch(g)
	r.replayURLPath(g)
	r.replayReplace(g)
	r.replayMount(g)
	r.replayHost(g)
	r.replayTable(g)
}

// ---------------------------------------------------------------- compile

// convKey names the built-in convertor of a pattern parameter.
func convKey(c Convertor) string {
	switch c.(type) {
	case StringConvertor:
		return "str"
	case PathConvertor:
		return "path"
	case IntegerConvertor:
		return "int"
	case FloatConvertor:
		return "float"
	case UUIDConvertor:
		return "uuid"
	}
	return fmt.Sprintf("%T", c)
}

// pyMsg strips the exception type from "Type: message".
func pyMsg(s string) string {
	if _, m, ok := strings.Cut(s, ": "); ok {
		return m
	}
	return s
}

func (r *sgReplay) replayCompile(g *sgFile) {
	for _, c := range g.Compile {
		r.n["compile"]++
		p, err := Compile(c.P)
		d := sgDiff{family: "compile", pattern: c.P}
		if c.Err != "" {
			d.want = "error " + c.Err
			if err == nil {
				d.got = "ok, format " + strconv.Quote(p.Format())
				r.add(d)
			} else if err.Error() != pyMsg(c.Err) {
				d.got = "error " + err.Error()
				r.add(d)
			}
			continue
		}
		var want []string
		for _, kv := range c.Conv {
			want = append(want, kv[0]+":"+kv[1])
		}
		d.want = fmt.Sprintf("format %q convertors %v", c.Fmt, want)
		if err != nil {
			d.got = "error " + err.Error()
			r.add(d)
			continue
		}
		var got []string
		for i, n := range p.ParamNames() {
			got = append(got, n+":"+convKey(p.ConvertorAt(i)))
		}
		if p.Format() != c.Fmt || !slices.Equal(got, want) {
			d.got = fmt.Sprintf("format %q convertors %v", p.Format(), got)
			r.add(d)
		}
	}
}

// ------------------------------------------------------------------ match

// goConv encodes the converted value of a parameter like gen_golden.py's
// enc_conv does.
func goConv(c Convertor, raw string) sgConv {
	v, err := c.Convert(raw)
	if err != nil {
		return sgConv{"err", err.Error()}
	}
	switch x := v.(type) {
	case string:
		return sgConv{"str", x}
	case int64:
		return sgConv{"int", strconv.FormatInt(x, 10)}
	case int:
		return sgConv{"int", strconv.Itoa(x)}
	case *big.Int:
		return sgConv{"int", x.String()}
	case float64:
		return sgConv{"float", fmt.Sprintf("%016x", math.Float64bits(x))}
	case UUID:
		return sgConv{"uuid", x.String()}
	}
	return sgConv{"?", fmt.Sprintf("%T %v", v, v)}
}

func descRes(raw []string, conv []sgConv) string {
	var parts []string
	for i, v := range raw {
		s := strconv.Quote(v)
		if i < len(conv) {
			s += "->" + conv[i][0] + ":" + clip(conv[i][1])
		}
		parts = append(parts, s)
	}
	return "[" + strings.Join(parts, " ") + "]"
}

func clipN(s string, n int) string {
	if len(s) > n {
		return s[:n/2] + "..." + s[len(s)-n/2:]
	}
	return s
}

func clip(s string) string {
	if len(s) > 60 {
		return s[:30] + "..." + strconv.Itoa(len(s)) + " bytes"
	}
	return s
}

// compareMatch compares a Go match with the recorded result. ok and params are
// what Match produced; p supplies the convertors. It returns the diff kind
// ("" for a plain diff, or a knownDiffs key) and whether they differ.
func compareMatch(p *Pattern, ok bool, ps *Params, want *sgRes) (wantDesc, gotDesc, kind string, differ bool) {
	if want == nil {
		if !ok {
			return "", "", "", false
		}
		raw, conv := goRawConv(p, ps)
		return "no match", "match " + descRes(raw, conv), "", true
	}
	if want.Err != "" {
		// Python raised inside matches(): the regex matched and a
		// convertor failed.
		wantDesc = "match, then " + want.Err
		if !ok {
			return wantDesc, "no match", "", true
		}
		raw, conv := goRawConv(p, ps)
		for _, c := range conv {
			if c[0] == "err" {
				return "", "", "", false
			}
		}
		if strings.Contains(want.Err, "Exceeds the limit") {
			return wantDesc, "match " + descRes(raw, conv), "int-digit-limit", true
		}
		return wantDesc, "match " + descRes(raw, conv), "", true
	}
	wantDesc = "match " + descRes(want.Raw, want.Conv)
	if !ok {
		return wantDesc, "no match", "", true
	}
	raw, conv := goRawConv(p, ps)
	if !slices.Equal(raw, want.Raw) {
		return wantDesc, "match " + descRes(raw, conv), "", true
	}
	if len(conv) != len(want.Conv) {
		return wantDesc, "match " + descRes(raw, conv), "", true
	}
	for i := range conv {
		w, h := want.Conv[i], conv[i]
		if w[0] == "err" && h[0] == "err" {
			continue
		}
		if w[0] == "err" && strings.Contains(w[1], "Exceeds the limit") {
			return wantDesc, "match " + descRes(raw, conv), "int-digit-limit", true
		}
		if !slices.Equal(w, h) {
			return wantDesc, "match " + descRes(raw, conv), "", true
		}
	}
	return "", "", "", false
}

func goRawConv(p *Pattern, ps *Params) (raw []string, conv []sgConv) {
	for i := 0; i < ps.Len(); i++ {
		_, v := ps.At(i)
		raw = append(raw, v)
		conv = append(conv, goConv(p.ConvertorAt(i), v))
	}
	return raw, conv
}

func (r *sgReplay) replayMatch(g *sgFile) {
	for _, grp := range g.Match {
		p, err := Compile(grp.P)
		if err != nil {
			continue // reported by the compile family
		}
		for _, c := range grp.Cases {
			r.n["match"]++
			var ps Params
			ok := p.Match(c.Path, &ps)
			if !ok && ps.Len() != 0 {
				r.add(sgDiff{family: "match", pattern: grp.P, input: c.Path, want: "failed Match leaves params untouched", got: fmt.Sprint(ps.Map())})
			}
			w, h, kind, differ := compareMatch(p, ok, &ps, c.Res)
			if differ {
				r.add(sgDiff{family: "match", pattern: grp.P, input: c.Path, want: w, got: h, kind: kind})
			}
		}
	}
}

// ---------------------------------------------------------------- urlpath

func decodeValue(v sgValue) any {
	switch v.T {
	case "none":
		return nil
	case "str":
		return v.V
	case "bool":
		return v.V == "1"
	case "int":
		b, _ := new(big.Int).SetString(v.V, 10)
		if b.IsInt64() {
			return b.Int64()
		}
		return b
	case "float":
		bits, err := strconv.ParseUint(v.V, 16, 64)
		if err != nil {
			panic(err)
		}
		return math.Float64frombits(bits)
	case "uuid":
		var u UUID
		h := strings.ReplaceAll(v.V, "-", "")
		for i := range u {
			b, err := strconv.ParseUint(h[2*i:2*i+2], 16, 8)
			if err != nil {
				panic(err)
			}
			u[i] = byte(b)
		}
		return u
	}
	panic("unknown value type " + v.T)
}

func decodeParams(m map[string]sgValue) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = decodeValue(v)
	}
	return out
}

func descParams(m map[string]sgValue) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		v := m[k]
		parts = append(parts, fmt.Sprintf("%s=%s(%s)", k, v.T, strconv.Quote(clip(v.V))))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// uuidAsInt reports whether a Go error is the rejection of a UUID value given
// to an int convertor: some parameter of p has a uuid value and an int
// convertor, and the error says that the argument was a routing.UUID. This is
// the known diff "uuid-as-int"; it deliberately does not excuse anything else.
func uuidAsInt(p *Pattern, params map[string]sgValue, goErr error) bool {
	if goErr == nil || !strings.Contains(goErr.Error(), "not 'routing.UUID'") {
		return false
	}
	for name, v := range params {
		if v.T != "uuid" {
			continue
		}
		if c, ok := p.Convertor(name); ok {
			if _, isInt := c.(IntegerConvertor); isInt {
				return true
			}
		}
	}
	return false
}

// errDiff compares the text of a convertor error with the one Python raised.
// For a TypeError the message names the Python type of the argument, which a
// Go value cannot reproduce, so only the failure itself is compared. A
// message that differs only in the repr() of the offending string is the
// "py-repr-in-message" known diff.
func errDiff(py string, goErr error) (differs bool, kind string) {
	if strings.HasPrefix(py, "TypeError:") {
		return false, ""
	}
	want, got := pyMsg(py), goErr.Error()
	if want == got {
		return false, ""
	}
	for _, prefix := range []string{"invalid literal for int() with base 10: ", "could not convert string to float: "} {
		if strings.HasPrefix(want, prefix) && strings.HasPrefix(got, prefix) {
			return true, "py-repr-in-message"
		}
	}
	return true, ""
}

func (r *sgReplay) replayURLPath(g *sgFile) {
	for _, grp := range g.URLPath {
		p, err := Compile(grp.P)
		if err != nil {
			continue
		}
		for _, c := range grp.Cases {
			r.n["urlpath"]++
			got, err := p.URLPath(decodeParams(c.Params))
			d := sgDiff{family: "urlpath", pattern: grp.P, input: descParams(c.Params)}
			switch {
			case c.Res.OK != nil:
				d.want = "ok " + strconv.Quote(*c.Res.OK)
				if err != nil {
					d.got = "error " + err.Error()
					if uuidAsInt(p, c.Params, err) {
						d.kind = "uuid-as-int"
					}
					r.add(d)
				} else if got != *c.Res.OK {
					d.got = "ok " + strconv.Quote(got)
					r.add(d)
				}
			case c.Res.NoMatch:
				d.want = "NoMatchFound"
				if !errors.Is(err, ErrParamsMismatch) {
					d.got = fmt.Sprintf("%q, %v", got, err)
					r.add(d)
				}
			default:
				d.want = "error " + c.Res.Err
				var pe *ParamError
				if !errors.As(err, &pe) {
					d.got = fmt.Sprintf("%q, %v", got, err)
					r.add(d)
				} else if differs, kind := errDiff(c.Res.Err, pe.Err); differs {
					d.got, d.kind = "error "+pe.Err.Error(), kind
					if d.kind == "" && uuidAsInt(p, c.Params, pe.Err) {
						d.kind = "uuid-as-int"
					}
					r.add(d)
				}
			}
		}
	}
}

func (r *sgReplay) replayReplace(g *sgFile) {
	for _, grp := range g.Replace {
		p, err := Compile(grp.P)
		if err != nil {
			continue
		}
		for _, c := range grp.Cases {
			r.n["replace"]++
			path, rem, err := p.Replace(decodeParams(c.Params))
			d := sgDiff{family: "replace", pattern: grp.P, input: descParams(c.Params)}
			if c.Res.OK != nil {
				want := sortedStrings(c.Res.Rem)
				d.want = fmt.Sprintf("ok %q remaining %v", *c.Res.OK, want)
				var got []string
				for k := range rem {
					got = append(got, k)
				}
				got = sortedStrings(got)
				if err != nil || path != *c.Res.OK || !slices.Equal(got, want) {
					d.got = fmt.Sprintf("%q remaining %v err %v", path, got, err)
					if err != nil && uuidAsInt(p, c.Params, err) {
						d.kind = "uuid-as-int"
					}
					r.add(d)
				}
				continue
			}
			d.want = "error " + c.Res.Err
			var pe *ParamError
			if !errors.As(err, &pe) {
				d.got = fmt.Sprintf("%q, %v", path, err)
				r.add(d)
			} else if differs, kind := errDiff(c.Res.Err, pe.Err); differs {
				d.got, d.kind = "error "+pe.Err.Error(), kind
				if d.kind == "" && uuidAsInt(p, c.Params, pe.Err) {
					d.kind = "uuid-as-int"
				}
				r.add(d)
			}
		}
	}
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func sortedStrings(s []string) []string {
	out := slices.Clone(s)
	if out == nil {
		out = []string{}
	}
	sort.Strings(out)
	return out
}

// ------------------------------------------------------------- mount, host

func (r *sgReplay) replayMount(g *sgFile) {
	for _, grp := range g.Mount {
		p, err := CompileMount(grp.P)
		if grp.Err != "" {
			r.n["mount"]++
			d := sgDiff{family: "mount", pattern: grp.P, want: "error " + grp.Err}
			if err == nil {
				d.got = "ok"
				r.add(d)
			} else if err.Error() != pyMsg(grp.Err) {
				d.got = "error " + err.Error()
				r.add(d)
			}
			continue
		}
		if err != nil {
			r.add(sgDiff{family: "mount", pattern: grp.P, want: "ok format " + grp.Fmt, got: "error " + err.Error()})
			continue
		}
		if p.Format() != grp.Fmt || p.Prefix() != grp.MPath {
			r.add(sgDiff{family: "mount", pattern: grp.P, want: fmt.Sprintf("format %q path %q", grp.Fmt, grp.MPath),
				got: fmt.Sprintf("format %q prefix %q", p.Format(), p.Prefix())})
		}
		for _, c := range grp.Cases {
			r.n["mount"]++
			in := fmt.Sprintf("path=%q root_path=%q", c.Path, c.Root)
			rp := RoutePath(c.Path, c.Root)
			if rp != c.RoutePath {
				r.add(sgDiff{family: "mount", pattern: grp.P, input: in, want: "route path " + strconv.Quote(c.RoutePath), got: "route path " + strconv.Quote(rp)})
				continue
			}
			var ps Params
			ok := p.Match(rp, &ps)
			w, h, kind, differ := compareMatch(p, ok, &ps, c.Res)
			if differ {
				r.add(sgDiff{family: "mount", pattern: grp.P, input: in, want: w, got: h, kind: kind})
				continue
			}
			if !ok || c.Res == nil || c.Res.Err != "" {
				continue
			}
			pathVal, _ := ps.Get("path")
			matched, remaining := MountSplit(rp, pathVal)
			if matched != c.Res.Matched || remaining != c.Res.Remaining || c.Root+matched != c.Res.Root {
				r.add(sgDiff{family: "mount", pattern: grp.P, input: in,
					want: fmt.Sprintf("matched %q remaining %q root_path %q", c.Res.Matched, c.Res.Remaining, c.Res.Root),
					got:  fmt.Sprintf("matched %q remaining %q root_path %q", matched, remaining, c.Root+matched)})
			}
		}
	}
}

func (r *sgReplay) replayHost(g *sgFile) {
	for _, grp := range g.Host {
		if grp.Err != "" {
			continue // compile errors are in the compile family
		}
		p, err := Compile(grp.P)
		if err != nil {
			r.add(sgDiff{family: "host", pattern: grp.P, want: "ok", got: "error " + err.Error()})
			continue
		}
		if !p.IsHost() || p.Format() != grp.Fmt {
			r.add(sgDiff{family: "host", pattern: grp.P, want: fmt.Sprintf("host format %q", grp.Fmt), got: fmt.Sprintf("host=%v format %q", p.IsHost(), p.Format())})
		}
		for _, c := range grp.Cases {
			r.n["host"]++
			var ps Params
			ok := p.MatchHost(c.Header, &ps)
			w, h, kind, differ := compareMatch(p, ok, &ps, c.Res)
			if differ {
				if kind == "" && !ok && c.Res != nil && c.Res.Err == "" && !isASCII(grp.P) {
					kind = "host-unicode-fold"
				}
				r.add(sgDiff{family: "host", pattern: grp.P, input: "Host: " + c.Header, want: w, got: h, kind: kind})
			}
		}
	}
}

// ------------------------------------------------------------------ table

func (r *sgReplay) replayTable(g *sgFile) {
	for ti, tbl := range g.Table {
		var b TableBuilder
		desc := make([]string, len(tbl.Routes))
		valid := true
		for i, rt := range tbl.Routes {
			var e Entry
			var err error
			switch rt.K {
			case "route":
				e.Pattern, err = Compile(rt.P)
				e.Scopes = ScopeHTTP
				e.Methods = rt.M
			case "ws":
				e.Pattern, err = Compile(rt.P)
				e.Scopes = ScopeWebSocket
			case "mount":
				e.Pattern, err = CompileMount(rt.P)
				e.Scopes = ScopeHTTP | ScopeWebSocket
			default:
				panic("unknown route kind " + rt.K)
			}
			if err == nil {
				_, err = b.Add(e)
			}
			if err != nil {
				r.add(sgDiff{family: "table", pattern: rt.P, want: "route compiles", got: err.Error()})
				valid = false
				break
			}
			desc[i] = fmt.Sprintf("%d:%s %s %v", i, rt.K, rt.P, rt.M)
		}
		if !valid {
			continue
		}
		tb := b.Build()
		for _, q := range tbl.Q {
			r.n["table"]++
			scope := ScopeHTTP
			if q.Scope == "websocket" {
				scope = ScopeWebSocket
			}
			var ps Params
			idx, m := tb.Lookup(scope, q.Path, q.Method, &ps)
			var got []string
			for i := 0; i < ps.Len(); i++ {
				_, v := ps.At(i)
				got = append(got, v)
			}
			if idx == q.Index && m.String() == q.Kind && slices.Equal(got, q.Raw) {
				continue
			}
			r.add(sgDiff{
				family:  "table",
				pattern: fmt.Sprintf("set %d: %s", ti, strings.Join(desc, " | ")),
				input:   fmt.Sprintf("%s %s %q", q.Scope, q.Method, q.Path),
				want:    fmt.Sprintf("route %d %s params %q", q.Index, q.Kind, q.Raw),
				got:     fmt.Sprintf("route %d %s params %q", idx, m, got),
			})
		}
	}
}
