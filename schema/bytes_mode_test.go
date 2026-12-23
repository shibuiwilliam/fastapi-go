package schema

import (
	"bytes"
	"encoding/base64"
	"reflect"
	"strings"
	"testing"
)

func TestDecodeBase64(t *testing.T) {
	t.Parallel()
	ok := []struct{ in, want string }{
		{"", ""}, {"aGVsbG8=", "hello"}, {"aGVsbG8", "hello"}, {"QUJD", "ABC"}, {"QQ==", "A"}, {"QQ", "A"}, {"QQ=", "A"},
		{"-_8=", "\xfb\xff"}, {"+/8=", "\xfb\xff"}, {"_w", "\xff"}, {"/w==", "\xff"}, {"AAAA", "\x00\x00\x00"},
	}
	for _, c := range ok {
		got, msg := decodeBase64(c.in)
		if msg != "" || string(got) != c.want {
			t.Errorf("decodeBase64(%q) = %q, %q; want %q", c.in, got, msg, c.want)
		}
	}
	// the messages are those of the Rust base64 crate, which pydantic-core reports
	bad := []struct{ in, msg string }{
		{"A", "Invalid input length: 1"},
		{"AAAAA", "Invalid input length: 5"},
		{"!!!!", "Invalid symbol 33, offset 0."},
		{"QUJD\n", "Invalid symbol 10, offset 4."},
		{"aGVsbG8==", "Invalid symbol 61, offset 7."},
		{"Q=", "Invalid symbol 61, offset 1."},
		{"=", "Invalid symbol 61, offset 0."},
		{"AB==", "Invalid last symbol 0x42 ('B') at offset 1, decoded as 0b00000001."},
		{"AAB", "Invalid last symbol 0x42 ('B') at offset 2, decoded as 0b00000001."},
		{"é", "Invalid symbol 195, offset 0."},
		{"a+b-", "Invalid symbol 45, offset 3."}, // the standard alphabet is tried after "+", and fails on "-"
		{"A\x00AA!", "Invalid symbol 33, offset 4."},
	}
	for _, c := range bad {
		got, msg := decodeBase64(c.in)
		if got != nil || msg != c.msg {
			t.Errorf("decodeBase64(%q) = %q, %q; want the error %q", c.in, got, msg, c.msg)
		}
	}
}

func TestDecodeHex(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"": "", "00": "\x00", "ff": "\xff", "FF": "\xff", "aF0b": "\xaf\x0b", "68656c6c6f": "hello"} {
		got, msg := decodeHex(in)
		if msg != "" || string(got) != want {
			t.Errorf("decodeHex(%q) = %q, %q", in, got, msg)
		}
	}
	for in, msg := range map[string]string{
		"abc": "Odd number of digits", "xy": "Invalid character 'x' at position 0", "0g": "Invalid character 'g' at position 1",
		"é": "Invalid character 'Ã' at position 0", "\x00\x00": `Invalid character '\0' at position 0`,
		"ab\n1": `Invalid character '\n' at position 2`, "'a": `Invalid character '\'' at position 0`,
		"\x7f\x7f": `Invalid character '\u{7f}' at position 0`, `"a`: `Invalid character '"' at position 0`,
	} {
		if got, m := decodeHex(in); got != nil || m != msg {
			t.Errorf("decodeHex(%q) = %q, %q; want the error %q", in, got, m, msg)
		}
	}
}

// FuzzBytesCodec: a text that decodes is the base64 of its bytes in some spelling,
// writing and reading is the identity, and nothing panics.
func FuzzBytesCodec(f *testing.F) {
	for _, s := range []string{"", "aGVsbG8=", "AB==", "A", "-_8", "+/8=", "é", "QUJD\n", "====", "AAAA=", "AA=", "ff", "0g"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if b, msg := decodeBase64(s); msg == "" {
			written := string(appendBytesJSON(nil, b, BytesBase64))
			again, msg2 := decodeBase64(strings.Trim(written, `"`))
			if msg2 != "" || !bytes.Equal(again, b) {
				t.Fatalf("decodeBase64(%q) = %x, but its encoding %s does not read back: %x, %q", s, b, written, again, msg2)
			}
			if want, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimRight(s, "=")); err == nil && !bytes.Equal(want, b) {
				t.Fatalf("decodeBase64(%q) = %x, encoding/base64 says %x", s, b, want)
			}
		}
		if b, msg := decodeHex(s); msg == "" {
			text := strings.Trim(string(appendBytesJSON(nil, b, BytesHex)), `"`)
			if !strings.EqualFold(text, s) {
				t.Fatalf("decodeHex(%q) = %x, written as %q", s, b, text)
			}
		}
	})
}

type bytesParam struct {
	Token []byte   `query:"token" format:"base64"`
	Keys  [][]byte `query:"key" format:"hex"`
	Plain []byte   `query:"plain"`
	Name  string   `query:"name" format:"base64"` // not bytes: a format of the JSON Schema
}

func TestBytesFormatTagOnParameters(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[bytesParam]()
	field := func(name string) *Field {
		sf, _ := typ.FieldByName(name)
		f, err := CompileField(sf)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	tok := field("Token")
	var b []byte
	dst := reflect.ValueOf(&b).Elem()
	if e := tok.Type.SetFromString(dst, "aGVsbG8"); e != nil || string(b) != "hello" {
		t.Errorf("SetFromString = %v, %q", e, b)
	}
	e := tok.Type.SetFromString(dst, "x y")
	if e == nil || e.Type != "bytes_invalid_encoding" || e.Msg != "Data should be valid base64: Invalid symbol 32, offset 1." {
		t.Errorf("error = %+v", e)
	}
	if tok.Meta.Format != nil {
		t.Errorf("the format tag is the bytes mode, not a JSON Schema format: %q", *tok.Meta.Format)
	}
	keys := field("Keys")
	var ks [][]byte
	if errs := keys.Type.SetFromStrings(reflect.ValueOf(&ks).Elem(), []string{"00ff", "zz", "1"}); len(errs) != 2 ||
		errs[0].Loc[0] != 1 || errs[1].Loc[0] != 2 || errs[1].Msg != "Data should be valid hex: Odd number of digits" {
		t.Errorf("errs = %+v", errs)
	}
	if p := field("Plain"); p.Type.ValBytes != BytesUTF8 || p.Type.SerBytes != BytesUTF8 {
		t.Error("Plain has a mode")
	}
	if n := field("Name"); n.Meta.Format == nil || *n.Meta.Format != "base64" {
		t.Error("the format tag of a string is kept for the JSON Schema")
	}
}

// A mode set on a model does not reach into the models inside it.
func TestBytesModeDoesNotEnterStructs(t *testing.T) {
	t.Parallel()
	type Inner struct {
		B []byte `json:"b"`
	}
	type Outer struct {
		_ struct{} `val_json_bytes:"base64" ser_json_bytes:"hex"`
		A []byte   `json:"a"`
		I Inner    `json:"i"`
	}
	ct, err := Compile(reflect.TypeFor[Outer]())
	if err != nil {
		t.Fatal(err)
	}
	a, i := ct.FieldByName("a").Type, ct.FieldByName("i").Type
	if a.ValBytes != BytesBase64 || a.SerBytes != BytesHex || a.Base == nil {
		t.Errorf("a = %v / %v", a.ValBytes, a.SerBytes)
	}
	if b := i.FieldByName("b").Type; b.ValBytes != BytesUTF8 || b.SerBytes != BytesUTF8 {
		t.Errorf("Inner.b = %v / %v", b.ValBytes, b.SerBytes)
	}
	// the shared []byte node is untouched
	canon, _ := Compile(reflect.TypeFor[[]byte]())
	if canon.ValBytes != BytesUTF8 || canon.SerBytes != BytesUTF8 {
		t.Error("the canonical []byte has a mode")
	}
}

func TestBytesModeWithDefault(t *testing.T) {
	t.Parallel()
	type M struct {
		_ struct{} `val_json_bytes:"base64" ser_json_bytes:"base64"`
		D []byte   `json:"d" default:"abc"`
	}
	typ, err := Compile(reflect.TypeFor[M]())
	if err != nil {
		t.Fatal(err)
	}
	d, err := typ.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	var m M
	if errs := d.Decode(reflect.ValueOf(&m).Elem(), map[string]any{}, nil); errs != nil || string(m.D) != "abc" {
		t.Errorf("the default is the text as bytes: %q, %v", m.D, errs)
	}
	out, err := AppendJSON(nil, M{D: []byte("abc")})
	if err != nil || string(out) != `{"d":"YWJj"}` {
		t.Errorf("AppendJSON = %s, %v", out, err)
	}
}
