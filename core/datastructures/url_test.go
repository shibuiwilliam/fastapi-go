package datastructures

import (
	"testing"
)

// Expected values are taken from Starlette's tests/test_datastructures.py.

func TestURLComponents(t *testing.T) {
	t.Parallel()
	u := NewURL("https://example.org:123/path/to/somewhere?abc=123#anchor")
	if u.Scheme() != "https" || u.Hostname() != "example.org" || u.Netloc() != "example.org:123" ||
		u.Path() != "/path/to/somewhere" || u.Query() != "abc=123" || u.Fragment() != "anchor" {
		t.Errorf("components: %q %q %q %q %q %q", u.Scheme(), u.Hostname(), u.Netloc(), u.Path(), u.Query(), u.Fragment())
	}
	if p, ok := u.Port(); !ok || p != 123 {
		t.Errorf("Port = %d, %v", p, ok)
	}
	if _, ok := u.Username(); ok {
		t.Error("Username must be absent")
	}
	if _, ok := u.Password(); ok {
		t.Error("Password must be absent")
	}
	if !u.IsSecure() || NewURL("http://x").IsSecure() || !NewURL("wss://x").IsSecure() || NewURL("ws://x").IsSecure() {
		t.Error("IsSecure")
	}
	if got := u.String(); got != "https://example.org:123/path/to/somewhere?abc=123#anchor" {
		t.Errorf("String = %q", got)
	}
}

func TestURLReplace(t *testing.T) {
	t.Parallel()
	u := NewURL("https://example.org:123/path/to/somewhere?abc=123#anchor")

	if got := u.WithScheme("http").String(); got != "http://example.org:123/path/to/somewhere?abc=123#anchor" {
		t.Errorf("WithScheme = %q", got)
	}
	n := u.WithoutPort()
	if n.String() != "https://example.org/path/to/somewhere?abc=123#anchor" {
		t.Errorf("WithoutPort = %q", n)
	}
	if _, ok := n.Port(); ok {
		t.Error("port must be gone")
	}
	n = u.WithHostname("example.com")
	if n.String() != "https://example.com:123/path/to/somewhere?abc=123#anchor" || n.Hostname() != "example.com" {
		t.Errorf("WithHostname = %q", n)
	}

	ipv6 := NewURL("https://[fe::2]:12345")
	if got := ipv6.WithHostname(ipv6.Hostname()); got != ipv6 {
		t.Errorf("IPv6 round trip = %q", got)
	}
	if got := ipv6.WithPort(8080).String(); got != "https://[fe::2]:8080" {
		t.Errorf("WithPort = %q", got)
	}
	n = ipv6.WithUsername("username").WithPassword("password")
	if n.String() != "https://username:password@[fe::2]:12345" || n.Netloc() != "username:password@[fe::2]:12345" {
		t.Errorf("userinfo = %q", n)
	}
	if got := NewURL("https://[fe::2]").WithPort(123).String(); got != "https://[fe::2]:123" {
		t.Errorf("got %q", got)
	}

	url := NewURL("https://example.org:8443/path")
	if got := url.WithHostname("[::1]").String(); got != "https://[::1]:8443/path" {
		t.Errorf("got %q", got)
	}
	if got := url.Replace(URLReplace{Hostname: ptr("[::1]:8080"), NoPort: true}).String(); got != "https://[::1]:8080/path" {
		t.Errorf("got %q", got)
	}
	if got := url.Replace(URLReplace{Hostname: ptr("example.org:8080"), NoPort: true}).String(); got != "https://example.org:8080/path" {
		t.Errorf("got %q", got)
	}
	if got := NewURL("http://u:p@host/").WithHostname("bar").String(); got != "http://u:p@bar/" {
		t.Errorf("got %q", got)
	}
	if got := NewURL("http://u:p@host:80").WithPort(88).String(); got != "http://u:p@host:88" {
		t.Errorf("got %q", got)
	}
	if got := NewURL("http://host:80").WithUsername("u").String(); got != "http://u@host:80" {
		t.Errorf("got %q", got)
	}

	// Replacing authority components of a URL without an authority adds them.
	rel := NewURL("/path?a=1")
	if got := rel.WithPort(8080); got.String() != "//:8080/path?a=1" {
		t.Errorf("got %q", got)
	} else if p, ok := got.Port(); !ok || p != 8080 {
		t.Errorf("Port = %d, %v", p, ok)
	}
	if got := rel.WithUsername("u").String(); got != "//u@/path?a=1" {
		t.Errorf("got %q", got)
	}

	if got := u.WithPath("/x").WithQuery("q=1").WithFragment("").String(); got != "https://example.org:123/x?q=1" {
		t.Errorf("got %q", got)
	}
}

func TestURLQueryParams(t *testing.T) {
	t.Parallel()
	u := NewURL("https://example.org/path/?page=3")
	if u.Query() != "page=3" {
		t.Errorf("Query = %q", u.Query())
	}
	u = u.IncludeQueryParams(KeyValue{"page", "4"})
	if u.String() != "https://example.org/path/?page=4" {
		t.Errorf("got %q", u)
	}
	u = u.IncludeQueryParams(KeyValue{"search", "testing"})
	if u.String() != "https://example.org/path/?page=4&search=testing" {
		t.Errorf("got %q", u)
	}
	u = u.ReplaceQueryParams(KeyValue{"order", "name"})
	if u.String() != "https://example.org/path/?order=name" {
		t.Errorf("got %q", u)
	}
	u = u.RemoveQueryParams("order")
	if u.String() != "https://example.org/path/" {
		t.Errorf("got %q", u)
	}
	u = u.IncludeQueryParams(KeyValue{"page", "4"}, KeyValue{"search", "testing"})
	if u.String() != "https://example.org/path/?page=4&search=testing" {
		t.Errorf("got %q", u)
	}
	u = u.RemoveQueryParams("page", "search")
	if u.String() != "https://example.org/path/" {
		t.Errorf("got %q", u)
	}
}

func TestURLAppendQueryParams(t *testing.T) {
	t.Parallel()
	u := NewURL("https://example.org/path/")
	u = u.AppendQueryParams(KeyValue{"category", "cat1"}, KeyValue{"category", "cat2"})
	if u.String() != "https://example.org/path/?category=cat1&category=cat2" {
		t.Errorf("got %q", u)
	}
	u = u.AppendQueryParams(KeyValue{"page", "4"})
	if u.String() != "https://example.org/path/?category=cat1&category=cat2&page=4" {
		t.Errorf("got %q", u)
	}
	u = u.AppendQueryParams(KeyValue{"filter", "new"}, KeyValue{"filter", "popular"})
	if u.String() != "https://example.org/path/?category=cat1&category=cat2&page=4&filter=new&filter=popular" {
		t.Errorf("got %q", u)
	}
}

func TestURLAppendQueryParamsPreservesExisting(t *testing.T) {
	t.Parallel()
	u := NewURL("https://example.org/path/?flag&q=hello%20world&&invalid=%FF")
	u = u.AppendQueryParams(KeyValue{"category", "books"})
	if want := "https://example.org/path/?flag&q=hello%20world&&invalid=%FF&category=books"; u.String() != want {
		t.Errorf("got %q, want %q", u, want)
	}
	empty := NewURL("https://example.org/path/?")
	if got := empty.AppendQueryParams(); got.String() != "https://example.org/path/?" {
		t.Errorf("got %q", got)
	}
}

func TestURLRedacted(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"https://example.org/path/to/somewhere":                   "https://example.org/path/to/somewhere",
		"https://username@example.org/path/to/somewhere":          "https://username@example.org/path/to/somewhere",
		"https://username:password@example.org/path/to/somewhere": "https://username:********@example.org/path/to/somewhere",
	} {
		if got := NewURL(in).Redacted(); got != want {
			t.Errorf("Redacted(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestURLStd(t *testing.T) {
	t.Parallel()
	u, err := NewURL("https://example.org:123/a%3Fb?x=1#f").Std()
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "example.org:123" || u.RawQuery != "x=1" || u.Fragment != "f" || u.EscapedPath() != "/a%3Fb" {
		t.Errorf("got %#v", u)
	}
}

func ptr[T any](v T) *T { return &v }
