package security

import (
	"compress/gzip"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"testing"
)

// pyB64Decode is Python's base64.b64decode for a str. The golden holds b64decode of every
// string over a small alphabet (pad, data, a character that is not in the alphabet) up to
// seven characters, which reaches every branch of binascii.a2b_base64's non-strict mode.
func TestPyB64DecodeGolden(t *testing.T) {
	t.Parallel()
	f, err := os.Open("testdata/security_golden.json.gz")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(gz)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		B64 []struct {
			Alphabet string   `json:"alphabet"`
			MaxLen   int      `json:"max_len"`
			Out      []string `json:"out"`
		} `json:"b64"`
	}
	if err := json.Unmarshal(data, &d); err != nil {
		t.Fatal(err)
	}
	if len(d.B64) < 2 {
		t.Fatalf("the golden has %d tables", len(d.B64))
	}
	total := 0
	for _, tab := range d.B64 {
		total += checkB64Table(t, tab.Alphabet, tab.MaxLen, tab.Out)
	}
	if total < 50000 {
		t.Errorf("compared %d strings", total)
	}
}

// checkB64Table compares every string over alphabet up to maxLen characters, in the order
// of the generator (by length, then in the order of the alphabet), with the golden.
func checkB64Table(t *testing.T, alphabet string, maxLen int, out []string) int {
	t.Helper()
	n, i := 0, 0
	var walk func(prefix string, length int)
	walk = func(prefix string, length int) {
		if len(prefix) == length {
			if i >= len(out) {
				t.Fatalf("the golden has %d entries, the walk needs more", len(out))
			}
			want := out[i]
			i++
			got, ok := pyB64Decode(prefix)
			switch {
			case want == "-" && ok:
				t.Errorf("pyB64Decode(%q) = %x, Python raises", prefix, got)
			case want != "-" && (!ok || hex.EncodeToString(got) != want):
				t.Errorf("pyB64Decode(%q) = %x, %v; Python %s", prefix, got, ok, want)
			}
			n++
			return
		}
		for _, c := range alphabet {
			walk(prefix+string(c), length)
		}
	}
	for length := 0; length <= maxLen; length++ {
		walk("", length)
	}
	if i != len(out) {
		t.Errorf("walked %d strings, the golden has %d", i, len(out))
	}
	return n
}

func TestPyB64DecodeNonASCII(t *testing.T) {
	t.Parallel()
	for _, s := range []string{"é", "YQ== ", "\x80", "YQ==\xff"} {
		if got, ok := pyB64Decode(s); ok {
			t.Errorf("pyB64Decode(%q) = %x, want a failure (str.encode(\"ascii\") raises)", s, got)
		}
	}
}

// The scheme names are compared as Python's str.lower() does: only the ASCII letters fold.
// strings.EqualFold would also match U+017F (LATIN SMALL LETTER LONG S) with "s" and U+212A
// (KELVIN SIGN) with "k". Headers arrive as bytes decoded as latin-1, so those cannot come
// over the wire, but a connection of another implementation may hand them over.
func TestAsciiLowerEqual(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		s, lower string
		want     bool
	}{
		{"basic", "basic", true},
		{"BASIC", "basic", true},
		{"BaSiC", "basic", true},
		{"Baſic", "basic", false},
		{"Digeſt", "digest", false},
		{"Basıc", "basic", false},
		{"BASİC", "basic", false},
		{"basi", "basic", false},
		{"basicc", "basic", false},
		{"", "basic", false},
		{"bearer", "bearer", true},
		{"BEARER ", "bearer", false},
		{"Key", "key", false},
	} {
		if got := asciiLowerEqual(tc.s, tc.lower); got != tc.want {
			t.Errorf("asciiLowerEqual(%q, %q) = %v, want %v", tc.s, tc.lower, got, tc.want)
		}
	}
}
