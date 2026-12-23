package uvicorn

import (
	"crypto/tls"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// opensslGolden is testdata/ssl_ciphers.golden.json, written by
// testdata/gen_ssl_ciphers.py from Python's ssl module (OpenSSL): what
// SSLContext.set_ciphers selects for each expression, restricted to the TLS 1.2
// suites that Go can serve.
type opensslGolden struct {
	OpenSSL  string   `json:"openssl"`
	GoSuites []string `json:"go_suites"`
	Cases    []struct {
		Expr    string   `json:"expr"`
		Ciphers []string `json:"ciphers"`
		Error   string   `json:"error"`
	} `json:"cases"`
}

func loadOpenSSLGolden(t testing.TB) opensslGolden {
	t.Helper()
	b, err := os.ReadFile("testdata/ssl_ciphers.golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g opensslGolden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	return g
}

func suiteNames(ids []uint16) []string {
	names := make([]string, len(ids))
	for i, id := range ids {
		names[i] = opensslCipherName(id)
	}
	slices.Sort(names)
	return names
}

// TestCipherListMatchesOpenSSL compares the Go parser with what OpenSSL selects
// for the same string (the table is generated from Python's ssl module).
func TestCipherListMatchesOpenSSL(t *testing.T) {
	t.Parallel()
	g := loadOpenSSLGolden(t)
	// The set of suites the Go side serves is the one that the golden was
	// restricted to.
	var ours []string
	for _, s := range cipherUniverse {
		ours = append(ours, s.name)
	}
	slices.Sort(ours)
	want := slices.Clone(g.GoSuites)
	slices.Sort(want)
	if !slices.Equal(ours, want) {
		t.Fatalf("cipher universe differs from the golden's go_suites:\n got  %v\n want %v", ours, want)
	}
	if len(g.Cases) < 100 {
		t.Fatalf("only %d golden cases", len(g.Cases))
	}
	for _, c := range g.Cases {
		t.Run(c.Expr, func(t *testing.T) {
			t.Parallel()
			ids, _, err := parseCipherList(c.Expr)
			if c.Error != "" || len(c.Ciphers) == 0 {
				// OpenSSL fails, or selects only suites that Go cannot serve.
				if err == nil {
					t.Fatalf("parseCipherList(%q) = %v, want an error (OpenSSL: %q, Go-servable: %v)",
						c.Expr, suiteNames(ids), c.Error, c.Ciphers)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCipherList(%q): %v, want %v", c.Expr, err, c.Ciphers)
			}
			got := suiteNames(ids)
			w := slices.Clone(c.Ciphers)
			slices.Sort(w)
			if !slices.Equal(got, w) {
				t.Errorf("parseCipherList(%q)\n got  %v\n want %v", c.Expr, got, w)
			}
		})
	}
}

func TestCipherUniverse(t *testing.T) {
	t.Parallel()
	known := map[uint16]string{}
	for _, s := range tls.CipherSuites() {
		known[s.ID] = s.Name
	}
	for _, s := range tls.InsecureCipherSuites() {
		known[s.ID] = s.Name
	}
	seen := map[string]bool{}
	for _, s := range cipherUniverse {
		if _, ok := known[s.id]; !ok {
			t.Errorf("%s: id %#x is not a suite of crypto/tls", s.name, s.id)
		}
		if seen[s.name] {
			t.Errorf("%s listed twice", s.name)
		}
		seen[s.name] = true
		if strings.HasPrefix(known[s.id], "TLS_AES_") || strings.HasPrefix(known[s.id], "TLS_CHACHA") {
			t.Errorf("%s: a TLS 1.3 suite cannot be configured", s.name)
		}
		if got := opensslCipherName(s.id); got != s.name {
			t.Errorf("opensslCipherName(%#x) = %q, want %q", s.id, got, s.name)
		}
	}
	if got := opensslCipherName(0xFFFF); got != "0xffff" {
		t.Errorf("opensslCipherName(unknown) = %q", got)
	}
}

func TestCipherListIgnored(t *testing.T) {
	t.Parallel()
	ids, ignored, err := parseCipherList("ECDHE:FOO:TLS_AES_128_GCM_SHA256:DHE-RSA-AES256-SHA:!CAMELLIA:-ARIA:AES256-SHA")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"FOO", "TLS_AES_128_GCM_SHA256", "DHE-RSA-AES256-SHA"}; !slices.Equal(ignored, want) {
		t.Errorf("ignored = %q, want %q", ignored, want)
	}
	// 12 ECDHE suites and AES256-SHA.
	if len(ids) != 13 {
		t.Errorf("got %d suites: %v", len(ids), suiteNames(ids))
	}
}

func TestCipherListErrors(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ in, want string }{
		{"FOO", "no cipher"},
		{"DHE-RSA-AES256-SHA", "no cipher"},
		{"RC4-SHA:DES-CBC3-SHA", "no cipher"},
		{"TLS_AES_128_GCM_SHA256", "TLS 1.3"},
		{"ECDHE:#", "invalid"},
		{"ECDHE:@FOO", "invalid"},
		{"ECDHE:@SECLEVEL=9", "SECLEVEL"},
		{"ALL:!ALL", "no cipher"},
	} {
		_, _, err := parseCipherList(tt.in)
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tt.want)) {
			t.Errorf("parseCipherList(%q) error = %v, want it to mention %q", tt.in, err, tt.want)
		}
	}
	// The error names the suites that Go can serve, so that the fix is obvious.
	_, _, err := parseCipherList("DHE-RSA-AES256-SHA")
	if err == nil || !strings.Contains(err.Error(), "ECDHE-RSA-AES128-GCM-SHA256") {
		t.Errorf("error does not list the supported suites: %v", err)
	}
}

func FuzzParseCipherList(f *testing.F) {
	for _, c := range loadOpenSSLGolden(f).Cases {
		f.Add(c.Expr)
	}
	f.Add("")
	f.Add("+++---!!!@@@")
	f.Add("\x00:ALL")
	f.Fuzz(func(t *testing.T, s string) {
		ids, ignored, err := parseCipherList(s)
		ids2, ignored2, err2 := parseCipherList(s)
		if (err == nil) != (err2 == nil) || !slices.Equal(ids, ids2) || !slices.Equal(ignored, ignored2) {
			t.Fatalf("not deterministic for %q", s)
		}
		if err != nil {
			if len(ids) != 0 {
				t.Fatalf("suites with an error for %q", s)
			}
			return
		}
		if len(ids) == 0 {
			t.Fatalf("no error and no suites for %q", s)
		}
		seen := map[uint16]bool{}
		for _, id := range ids {
			if seen[id] {
				t.Fatalf("duplicate %#x for %q", id, s)
			}
			seen[id] = true
			if opensslCipherName(id) == "" || strings.HasPrefix(opensslCipherName(id), "0x") {
				t.Fatalf("%#x for %q is not in the universe", id, s)
			}
		}
	})
}
