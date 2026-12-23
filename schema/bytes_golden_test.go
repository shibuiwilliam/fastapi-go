package schema

import (
	"bytes"
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The golden file testdata/bytes_golden.json.gz is produced by
// testdata/gen_bytes_golden.py from real pydantic 2.14.4 / pydantic-core 2.50.5
// (P5-10): models whose config says val_json_bytes / ser_json_bytes, the result of
// validating a corpus of JSON documents (the base64 and hex decoders report the
// messages of the Rust base64 and hex crates), of model_dump_json() on byte values,
// and their JSON Schema, with pydantic's generator and with FastAPI's.

type bytesGolden struct {
	Meta    map[string]any               `json:"meta"`
	Inputs  map[string][]string          `json:"inputs"`
	Results map[string][]laxGoldenResult `json:"results"`
	Encode  map[string][]bytesGoldenEnc  `json:"encode"`
	Schema  map[string]struct {
		Pydantic map[string]string `json:"pydantic"`
		FastAPI  map[string]string `json:"fastapi"`
	} `json:"schema"`
}

type bytesGoldenEnc struct {
	Data  string            `json:"data"`
	Small string            `json:"small"`
	Opt   *string           `json:"opt"`
	Items []string          `json:"items"`
	By    map[string]string `json:"by"`
	OK    *string           `json:"ok"`
	Err   *string           `json:"err"`
}

func loadBytesGolden(t testing.TB) *bytesGolden {
	t.Helper()
	f, err := os.Open("testdata/bytes_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(z)
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var g bytesGolden
	if err := dec.Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// The models of the golden: the member set is that of the generator's make().

type BmPlain struct {
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmVal64 struct {
	_     struct{}          `val_json_bytes:"base64"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmSer64 struct {
	_     struct{}          `ser_json_bytes:"base64"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmBoth64 struct {
	_     struct{}          `val_json_bytes:"base64" ser_json_bytes:"base64"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmHex struct {
	_     struct{}          `val_json_bytes:"hex" ser_json_bytes:"hex"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmValHex struct {
	_     struct{}          `val_json_bytes:"hex"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmSerHex struct {
	_     struct{}          `ser_json_bytes:"hex"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

type BmMixed struct {
	_     struct{}          `val_json_bytes:"base64" ser_json_bytes:"hex"`
	Data  []byte            `json:"data"`
	Opt   *[]byte           `json:"opt"`
	Items [][]byte          `json:"items"`
	By    map[string][]byte `json:"by"`
	Small []byte            `json:"small" min_length:"2" max_length:"4"`
}

// BmField64 sets the mode with the field's format tag, not the model's config.
type BmField64 struct {
	Data []byte `json:"data" format:"base64"`
}

var bytesGoldenModels = map[string]reflect.Type{
	"plain": reflect.TypeFor[BmPlain](), "val64": reflect.TypeFor[BmVal64](),
	"ser64": reflect.TypeFor[BmSer64](), "both64": reflect.TypeFor[BmBoth64](),
	"hex": reflect.TypeFor[BmHex](), "valhex": reflect.TypeFor[BmValHex](),
	"serhex": reflect.TypeFor[BmSerHex](), "mixed": reflect.TypeFor[BmMixed](),
	"field64": reflect.TypeFor[BmField64](),
}

func TestBytesGoldenDecode(t *testing.T) {
	g := loadBytesGolden(t)
	t.Logf("golden: pydantic %v / pydantic-core %v", g.Meta["pydantic"], g.Meta["pydantic_core"])
	total := 0
	for name, typ := range bytesGoldenModels {
		inputs, results := g.Inputs[name], g.Results[name]
		total += len(inputs)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if len(inputs) == 0 || len(inputs) != len(results) {
				t.Fatalf("golden has %d inputs and %d results", len(inputs), len(results))
			}
			node, err := Compile(typ)
			if err != nil {
				t.Fatal(err)
			}
			dec, err := node.Decoder()
			if err != nil {
				t.Fatal(err)
			}
			failures := 0
			for i, text := range inputs {
				in, err := jsonx.ParseOrdered([]byte(text))
				if err != nil {
					t.Fatalf("golden input %q does not parse: %v", text, err)
				}
				dst := reflect.New(typ).Elem()
				errs := dec.Decode(dst, in, nil)
				var gotVal any
				if errs == nil {
					gotVal = encodeConstraintValue(dst)
				}
				if msg := compareConstraintResult(name, results[i], gotVal, errs); msg != "" {
					failures++
					if failures <= 10 {
						t.Errorf("%s(%.100s): %s", name, text, msg)
					}
				}
			}
			if failures > 10 {
				t.Errorf("%d of %d cases fail", failures, len(inputs))
			}
		})
	}
	if total < 2000 {
		t.Errorf("only %d golden cases", total)
	}
}

func TestBytesGoldenEncode(t *testing.T) {
	t.Parallel()
	g := loadBytesGolden(t)
	for name, typ := range bytesGoldenModels {
		cases := g.Encode[name]
		if len(cases) == 0 {
			t.Fatalf("%s: no golden encode cases", name)
		}
		for _, c := range cases {
			v := reflect.New(typ).Elem()
			unhex := func(s string) []byte {
				b, err := hex.DecodeString(s)
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			v.FieldByName("Data").SetBytes(unhex(c.Data))
			if typ != reflect.TypeFor[BmField64]() {
				v.FieldByName("Small").SetBytes(unhex(c.Small))
				if c.Opt != nil {
					b := unhex(*c.Opt)
					v.FieldByName("Opt").Set(reflect.ValueOf(&b))
				}
				items := make([][]byte, len(c.Items))
				for i, s := range c.Items {
					items[i] = unhex(s)
				}
				v.FieldByName("Items").Set(reflect.ValueOf(items))
				by := map[string][]byte{}
				for k, s := range c.By {
					by[k] = unhex(s)
				}
				v.FieldByName("By").Set(reflect.ValueOf(by))
			}
			got, err := AppendJSON(nil, v.Interface())
			if c.Err != nil {
				if err == nil {
					t.Errorf("%s: %+v encoded as %s, pydantic fails (%s)", name, c, got, *c.Err)
				}
				continue
			}
			if err != nil || string(got) != *c.OK {
				t.Errorf("%s: %+v\n got  %s, %v\n want %s", name, c, got, err, *c.OK)
			}
			// the jsonable path (a response without a response_model) writes the same text
			if gj, err := AppendJSONable(nil, v.Interface()); err != nil || string(gj) != *c.OK {
				t.Errorf("%s: AppendJSONable %+v\n got  %s, %v\n want %s", name, c, gj, err, *c.OK)
			}
		}
	}
}

func TestBytesGoldenJSONSchema(t *testing.T) {
	t.Parallel()
	g := loadBytesGolden(t)
	for name, typ := range bytesGoldenModels {
		node, err := Compile(typ)
		if err != nil {
			t.Fatal(err)
		}
		for _, mode := range []Mode{ModeValidation, ModeSerialization} {
			opts := []SchemaOption{WithRefTemplate(goldenRefTemplate), WithNamer(newGoldenNamer())}
			got, err := JSONSchema(node, mode, opts...)
			if err != nil {
				t.Fatal(err)
			}
			if want, have := g.Schema[name].Pydantic[modeName(mode)], jsonText(t, got); want != have {
				t.Errorf("%s/%s: pydantic JSON Schema differs\n want: %s\n  got: %s", name, modeName(mode), want, have)
			}
			got, err = JSONSchema(node, mode, append(opts, WithFastAPIBytes())...)
			if err != nil {
				t.Fatal(err)
			}
			if want, have := g.Schema[name].FastAPI[modeName(mode)], jsonText(t, got); want != have {
				t.Errorf("%s/%s: FastAPI JSON Schema differs\n want: %s\n  got: %s", name, modeName(mode), want, have)
			}
		}
	}
}
