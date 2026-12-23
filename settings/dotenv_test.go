package settings

import (
	"encoding/json"
	"maps"
	"os"
	"strings"
	"testing"
)

// The cases of Starlette's tests/test_config.py (test_config,
// test_config_with_encoding, test_config_strips_matching_quotes) for the
// read_env_file rules.
func TestParseDotenvStarlette(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want map[string]string
	}{
		{
			"test_config",
			"# Do not commit to source control\n" +
				"DATABASE_URL=postgres://user:pass@localhost/dbname\n" +
				"REQUEST_HOSTNAME=example.com\n" +
				"SECRET_KEY=12345\n" +
				"BOOL_AS_INT=0\n\n\n",
			map[string]string{
				"DATABASE_URL":     "postgres://user:pass@localhost/dbname",
				"REQUEST_HOSTNAME": "example.com",
				"SECRET_KEY":       "12345",
				"BOOL_AS_INT":      "0",
			},
		},
		{"encoding", "MESSAGE=Hello 世界\n", map[string]string{"MESSAGE": "Hello 世界"}},
		{
			"strips matching quotes",
			"SINGLE='say \"hi\"'\nDOUBLE=\"it's\"\nTRAILING=\"secret'\"\nUNQUOTED=abc\nQUOTE=\"\n",
			map[string]string{"SINGLE": `say "hi"`, "DOUBLE": "it's", "TRAILING": "secret'", "UNQUOTED": "abc", "QUOTE": `"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ParseDotenv([]byte(tt.in))
			if !maps.Equal(got, tt.want) {
				t.Fatalf("ParseDotenv = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestParseDotenvRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		in   string
		want map[string]string
	}{
		{"empty", "", map[string]string{}},
		{"comment and blank lines", "# a=b\n\n   \n  # c=d\n", map[string]string{}},
		{"line without equals is skipped", "JUSTAKEY\nA=1\n", map[string]string{"A": "1"}},
		{"split at the first equals", "URL=a=b=c\n", map[string]string{"URL": "a=b=c"}},
		{"keys and values are stripped", "  A  =  1  \n", map[string]string{"A": "1"}},
		{"empty value", "A=\nB=''\n", map[string]string{"A": "", "B": ""}},
		{"later duplicate wins", "A=1\nA=2\n", map[string]string{"A": "2"}},
		{"CRLF", "A=1\r\nB=2\r\n", map[string]string{"A": "1", "B": "2"}},
		{"lone CR", "A=1\rB=2", map[string]string{"A": "1", "B": "2"}},
		{"no trailing newline", "A=1", map[string]string{"A": "1"}},
		{"BOM", "\ufeffA=1\n", map[string]string{"A": "1"}},
		{"export prefix", "export A=1\nexport\tB=2\n", map[string]string{"A": "1", "B": "2"}},
		{"export is a plain key when not a prefix", "exportA=1\nexport=2\n", map[string]string{"exportA": "1", "export": "2"}},
		{"inline comment is part of the value", "A=b # c\n", map[string]string{"A": "b # c"}},
		{"quote only at one end is kept", "A=\"b\nB=b'\n", map[string]string{"A": `"b`, "B": "b'"}},
		{"mismatched quotes are kept", "A=\"b'\n", map[string]string{"A": `"b'`}},
		{"empty key is dropped", "=1\nA=2\n", map[string]string{"A": "2"}},
		{"hash after equals is not a comment line", "A=#1\n", map[string]string{"A": "#1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := ParseDotenv([]byte(tt.in))
			if !maps.Equal(got, tt.want) {
				t.Fatalf("ParseDotenv(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

// refParse is a direct, unoptimised transcription of Starlette's _read_file
// (plus the documented additions: BOM, export, empty keys) for the fuzz test.
func refParse(s string) map[string]string {
	out := map[string]string{}
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, line := range strings.Split(s, "\n") {
		line = pyStrip(line)
		if !strings.Contains(line, "=") || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, _ := strings.Cut(line, "=")
		k = pyStrip(k)
		v = pyStrip(v)
		if len(v) >= 2 && v[0] == v[len(v)-1] && (v[0] == '"' || v[0] == '\'') {
			v = v[1 : len(v)-1]
		}
		if strings.HasPrefix(k, "export") && len(k) > 6 && (k[6] == ' ' || k[6] == '\t') {
			k = pyStrip(k[6:])
		}
		if k == "" {
			continue
		}
		out[k] = v
	}
	return out
}

func FuzzParseDotenv(f *testing.F) {
	for _, s := range []string{
		"", "A=1", "A=1\nB=2\n", "# c\nA='x'\n", "export A=\"b\"\r\n", "=\n", "A==\n", "\ufeffA=1",
		"A=\"\nB='", "export  A = ' x '", "\x00=\x00", "A=1\rB=2", "é=ü",
	} {
		f.Add(s)
	}
	// The inputs of the Python golden (Starlette's _read_file) are seeds and, when
	// the fuzzer reaches one of them, the oracle.
	gold := map[string]map[string]string{}
	if b, err := os.ReadFile("testdata/settings_golden.json"); err == nil {
		var g goldenFile
		if json.Unmarshal(b, &g) == nil {
			for _, c := range g.Dotenv {
				gold[c.Input] = c.Values
				f.Add(c.Input)
			}
		}
	}
	f.Fuzz(func(t *testing.T, s string) {
		got := ParseDotenv([]byte(s))
		if w, ok := gold[s]; ok && !maps.Equal(got, w) {
			t.Fatalf("ParseDotenv(%q) = %#v, Starlette gives %#v", s, got, w)
		}
		want := refParse(s)
		if !maps.Equal(got, want) {
			t.Fatalf("ParseDotenv(%q) = %#v, want %#v", s, got, want)
		}
		for k := range got {
			if k == "" || strings.Contains(k, "=") || k != pyStrip(k) {
				t.Fatalf("bad key %q", k)
			}
		}
	})
}

func BenchmarkParseDotenv(b *testing.B) {
	data := []byte(strings.Repeat("# comment\nDATABASE_URL=postgres://user:pass@localhost/dbname\nexport SECRET_KEY='12345'\n\nDEBUG=true\n", 20))
	b.ReportAllocs()
	b.SetBytes(int64(len(data)))
	for b.Loop() {
		_ = ParseDotenv(data)
	}
}
