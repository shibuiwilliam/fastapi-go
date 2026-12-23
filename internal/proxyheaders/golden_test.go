package proxyheaders_test

import (
	"compress/gzip"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/proxyheaders"
)

// The golden file is what uvicorn's proxy_headers.py itself answers (see
// middleware/testdata/gen_proxyheaders_golden.py).
const goldenPath = "../../middleware/testdata/proxyheaders_golden.json.gz"

// initSpec is a trusted_hosts argument: a string (the comma separated form) or a list.
type initSpec struct {
	str    string
	list   []string
	isList bool
}

func (s *initSpec) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '[' {
		s.isList = true
		return json.Unmarshal(b, &s.list)
	}
	return json.Unmarshal(b, &s.str)
}

func (s initSpec) build() *proxyheaders.Trusted {
	if s.isList {
		return proxyheaders.New(s.list)
	}
	return proxyheaders.Parse(s.str)
}

type golden struct {
	Trust []struct {
		Init initSpec `json:"init"`
		Host string   `json:"host"`
		Want bool     `json:"want"`
	} `json:"trust"`
	HostPort []struct {
		Value string `json:"value"`
		Host  string `json:"host"`
		Port  int64  `json:"port"`
	} `json:"hostport"`
	XFF []struct {
		Init initSpec `json:"init"`
		XFF  string   `json:"xff"`
		Host string   `json:"host"`
		Port int64    `json:"port"`
	} `json:"xff"`
	Scope []struct {
		Init       initSpec    `json:"init"`
		Type       string      `json:"type"`
		Client     *[2]any     `json:"client"`
		Scheme     string      `json:"scheme"`
		Headers    [][2]string `json:"headers"`
		WantScheme string      `json:"want_scheme"`
		WantClient *[2]any     `json:"want_client"`
	} `json:"scope"`
}

func loadGolden(t *testing.T) *golden {
	t.Helper()
	f, err := os.Open(goldenPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	var g golden
	if err := json.NewDecoder(zr).Decode(&g); err != nil {
		t.Fatal(err)
	}
	return &g
}

// latin1 turns a string whose characters are all at most U+00FF (a header value as
// Python decoded it) into the bytes it came from; a string of other characters
// (a configuration value) stays as it is.
func latin1(s string) string {
	b := make([]byte, 0, len(s))
	for _, r := range s {
		if r > 0xff {
			return s
		}
		b = append(b, byte(r))
	}
	return string(b)
}

func TestGoldenTrust(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	if len(g.Trust) < 1000 {
		t.Fatalf("golden has only %d trust cases", len(g.Trust))
	}
	for _, c := range g.Trust {
		tr := c.Init.build()
		if got := tr.Contains(latin1(c.Host)); got != c.Want {
			t.Errorf("trusted %+v: Contains(%q) = %v, uvicorn says %v", c.Init, c.Host, got, c.Want)
		}
	}
}

func TestGoldenHostPort(t *testing.T) {
	t.Parallel()
	for _, c := range loadGolden(t).HostPort {
		host, port := proxyheaders.ParseHostPort(latin1(c.Value))
		if host != latin1(c.Host) || int64(port) != c.Port {
			t.Errorf("ParseHostPort(%q) = %q, %d; uvicorn: %q, %d", c.Value, host, port, c.Host, c.Port)
		}
	}
}

func TestGoldenClientAddress(t *testing.T) {
	t.Parallel()
	for _, c := range loadGolden(t).XFF {
		tr := c.Init.build()
		host, port := tr.ClientAddress([]string{latin1(c.XFF)})
		if host != latin1(c.Host) || int64(port) != c.Port {
			t.Errorf("trusted %+v: ClientAddress(%q) = %q, %d; uvicorn: %q, %d", c.Init, c.XFF, host, port, c.Host, c.Port)
		}
	}
}

// The middleware as a whole, on the scope that the Python test builds: the same
// answer for the scheme and the client of every combination.
func TestGoldenResolve(t *testing.T) {
	t.Parallel()
	g := loadGolden(t)
	if len(g.Scope) < 10000 {
		t.Fatalf("golden has only %d scope cases", len(g.Scope))
	}
	for _, c := range g.Scope {
		tr := c.Init.build()
		var proto, xff []string
		for _, h := range c.Headers {
			switch h[0] {
			case "x-forwarded-proto":
				proto = append(proto, latin1(h[1]))
			case "x-forwarded-for":
				xff = append(xff, latin1(h[1]))
			}
		}
		clientHost := ""
		if c.Client != nil {
			clientHost, _ = c.Client[0].(string)
		}
		o := tr.Resolve(clientHost, proto, xff, c.Type == "websocket")

		scheme := c.Scheme
		if o.Scheme != "" {
			scheme = o.Scheme
		}
		var client *[2]any
		if c.Client != nil {
			cc := *c.Client
			client = &cc
		}
		if o.HasClient {
			client = &[2]any{o.Host, float64(o.Port)}
		}
		if scheme != c.WantScheme || !equalClient(client, c.WantClient) {
			t.Errorf("trusted %+v, %s, client %v, headers %q: got scheme %q client %v; uvicorn: scheme %q client %v",
				c.Init, c.Type, c.Client, c.Headers, scheme, client, c.WantScheme, c.WantClient)
		}
	}
}

func equalClient(a, b *[2]any) bool {
	if a == nil || b == nil {
		return a == b
	}
	ah, _ := a[0].(string)
	bh, _ := b[0].(string)
	return latin1(ah) == latin1(bh) && slices.Equal([]any{a[1]}, []any{b[1]})
}
