package schema

import (
	"bytes"
	"encoding/json"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// fuzzGen builds a value from the bytes of a fuzz input: a tree of maps, lists,
// structs, pointers, Opt values and scalars of every kind the serializer knows.
// The same input always gives the same value.
type fuzzGen struct {
	data  []byte
	pos   int
	depth int
}

func (g *fuzzGen) next() byte {
	if g.pos >= len(g.data) {
		return 0
	}
	b := g.data[g.pos]
	g.pos++
	return b
}

func (g *fuzzGen) str() string {
	n := int(g.next() % 6)
	b := make([]byte, 0, n)
	for range n {
		switch c := g.next(); c % 5 {
		case 0:
			b = append(b, 'a'+c%26)
		case 1:
			b = append(b, `"\<>&`[c%5])
		case 2:
			b = append(b, c%0x20) // control characters
		case 3:
			b = append(b, "é日 😀"...)
		default:
			b = append(b, c) // possibly invalid UTF-8
		}
	}
	return string(b)
}

type fuzzModel struct {
	A int                 `json:"a"`
	B string              `json:"b,omitempty"`
	C *fuzzModel          `json:"c"`
	D []any               `json:"d"`
	E map[string]any      `json:"e"`
	F Opt[float64]        `json:"f"`
	G time.Time           `json:"g,omitzero"`
	H time.Duration       `json:"h"`
	I []fuzzModel         `json:"i"`
	J map[int]fuzzModel   `json:"j"`
	K gColor              `json:"k"`
	L *[]string           `json:"l"`
	M [2]uint8            `json:"m"`
	N Opt[map[string]int] `json:"n"`
	Q map[kJSON]int       `json:"q"`
}

func (g *fuzzGen) model() fuzzModel {
	g.depth++
	defer func() { g.depth-- }()
	m := fuzzModel{A: int(int8(g.next())), B: g.str(), H: time.Duration(int8(g.next())) * time.Second * 37}
	m.K = []gColor{"red", "green"}[g.next()%2]
	m.M = [2]uint8{g.next(), g.next()}
	if g.next()%2 == 0 {
		m.G = time.Unix(int64(g.next())*86400*365, int64(g.next())*1000003).In(time.FixedZone("", int(int8(g.next()))*900))
	}
	switch g.next() % 4 {
	case 1:
		m.F = Some(float64(int8(g.next())) / 7)
	case 2:
		m.F = Null[float64]()
	case 3:
		m.F = Some(math.Float64frombits(uint64(g.next())<<56 | uint64(g.next())))
	}
	if g.next()%3 == 0 {
		m.N = Some(map[string]int{g.str(): int(g.next()), g.str(): 2})
	}
	if g.next()%2 == 0 { // keys of a type with MarshalJSON: only the text may be used
		m.Q = map[kJSON]int{kJSON(g.str()): 1, kJSON(g.str()): 2}
	}
	if g.next()%3 == 0 {
		s := []string{g.str()}
		m.L = &s
	}
	if g.depth < 4 {
		if g.next()%2 == 0 {
			c := g.model()
			m.C = &c
		}
		for range g.next() % 3 {
			m.I = append(m.I, g.model())
		}
		if g.next()%2 == 0 {
			m.J = map[int]fuzzModel{int(int8(g.next())): g.model()}
		}
		m.D = []any{g.any(), g.any()}
		m.E = map[string]any{g.str(): g.any(), g.str(): g.any()}
	}
	return m
}

func (g *fuzzGen) any() any {
	if g.depth > 5 {
		return int(g.next())
	}
	g.depth++
	defer func() { g.depth-- }()
	switch g.next() % 12 {
	case 0:
		return nil
	case 1:
		return g.next()%2 == 0
	case 2:
		return int64(int8(g.next())) << (g.next() % 56)
	case 3:
		return g.str()
	case 4:
		return math.Float64frombits(uint64(g.next())<<56 | uint64(g.next())<<48 | uint64(g.next()))
	case 5:
		return []any{g.any(), g.any()}
	case 6:
		return map[string]any{g.str(): g.any(), g.str(): g.any()}
	case 7:
		return []byte(g.str())
	case 8:
		return time.Duration(int8(g.next())) * time.Millisecond * 313
	case 9:
		return time.Date(1+int(g.next())*8, 1, 1, 0, 0, 0, int(g.next())*1000, time.UTC)
	case 10:
		m := g.model()
		return &m
	default:
		return gColor("green")
	}
}

func FuzzEncode(f *testing.F) {
	f.Add([]byte{})
	f.Add([]byte("seed corpus for the serializer: nested values"))
	f.Add([]byte{3, 3, 3, 3, 10, 10, 10, 10, 5, 6, 7, 8, 9, 11, 0, 1, 2, 255, 254, 253})
	f.Add([]byte{4, 255, 255, 255, 4, 127, 240, 0, 4, 0, 0, 0})
	f.Add([]byte{10, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}) // a model with a MarshalJSON-keyed map
	f.Fuzz(func(t *testing.T, data []byte) {
		g := &fuzzGen{data: data}
		var vals []any
		vals = append(vals, g.any(), g.model())
		for _, v := range vals {
			for _, opts := range [][]DumpOption{
				nil,
				{ExcludeNone(true), ExcludeUnset(true)},
				{ExcludeDefaults(true), ByAlias(false)},
				{PythonFloats(), Exclude("a", "d.0", "i.*.a"), Include("a", "b", "c", "d", "e", "i")},
			} {
				for _, jsonable := range []bool{false, true} {
					var out []byte
					var err error
					if jsonable {
						out, err = AppendJSONable(nil, v, opts...)
					} else {
						out, err = AppendJSON(nil, v, opts...)
					}
					if err != nil {
						continue // an error is a valid answer (NaN, bad bytes, years out of range ...)
					}
					// The output is one valid JSON document, in the same form every time.
					if perr := jsonx.Valid(out); perr != nil {
						t.Fatalf("invalid JSON %q: %v", out, perr)
					}
					var again []byte
					if jsonable {
						again, _ = AppendJSONable(nil, v, opts...)
					} else {
						again, _ = AppendJSON(nil, v, opts...)
					}
					if string(again) != string(out) {
						t.Fatalf("not deterministic:\n%s\n%s", out, again)
					}
				}
			}
		}
	})
}

// FuzzEncodeAgainstEncodingJSON checks that, for the values both can write, the
// serializer's output and encoding/json's describe the same JSON value.
func FuzzEncodeAgainstEncodingJSON(f *testing.F) {
	f.Add([]byte("abc"))
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12})
	f.Fuzz(func(t *testing.T, data []byte) {
		g := &fuzzGen{data: data}
		v := g.plain(0)
		got, err := DumpJSON(v)
		if err != nil {
			t.Fatalf("DumpJSON(%#v): %v", v, err)
		}
		want, err := json.Marshal(v)
		if err != nil {
			t.Skip()
		}
		var a, b any
		dec := json.NewDecoder(bytes.NewReader(got))
		dec.UseNumber()
		if err := dec.Decode(&a); err != nil {
			t.Fatalf("invalid output %q: %v", got, err)
		}
		dec = json.NewDecoder(bytes.NewReader(want))
		dec.UseNumber()
		if err := dec.Decode(&b); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(normalizeNumbers(a), normalizeNumbers(b)) {
			t.Fatalf("differs from encoding/json\n got: %s\nwant: %s", got, want)
		}
	})
}

// plain builds a value made only of what encoding/json and the serializer write
// the same way: maps, lists, strings (valid UTF-8), integers, bools and null.
func (g *fuzzGen) plain(depth int) any {
	switch k := g.next() % 7; {
	case depth > 4 || k == 0:
		return nil
	case k == 1:
		return g.next()%2 == 0
	case k == 2:
		return int64(int8(g.next())) * 1000003
	case k == 3:
		return string([]rune(g.str()))
	case k == 4:
		return []any{g.plain(depth + 1), g.plain(depth + 1)}
	case k == 5:
		return map[string]any{string([]rune(g.str())): g.plain(depth + 1), string([]rune(g.str())): g.plain(depth + 1)}
	default:
		return []int{int(g.next()), int(g.next())}
	}
}

// normalizeNumbers turns json.Number into float64 so that 1 and 1.0 compare equal.
func normalizeNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		f, _ := x.Float64()
		return f
	case []any:
		for i := range x {
			x[i] = normalizeNumbers(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = normalizeNumbers(x[k])
		}
	}
	return v
}
