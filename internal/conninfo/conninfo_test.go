package conninfo

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

func TestOfWith(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("GET", "/", nil)
	if Of(r) != nil {
		t.Fatal("Of on a plain request is not nil")
	}
	ci := &Info{RootPath: "/api"}
	r2 := With(r, ci)
	if Of(r2) != ci {
		t.Fatal("Of(With(r, ci)) != ci")
	}
	if Of(r) != nil {
		t.Fatal("With modified the original request")
	}
}

func TestInfoAppAndRouteAreAny(t *testing.T) {
	t.Parallel()
	type app struct{ name string }
	a := &app{"x"}
	ci := &Info{App: a, RootApp: a, Route: 7}
	if got, ok := ci.App.(*app); !ok || got != a {
		t.Fatalf("App = %#v", ci.App)
	}
	if got, ok := ci.RootApp.(*app); !ok || got != a {
		t.Fatalf("RootApp = %#v", ci.RootApp)
	}
	if ci.Route != 7 {
		t.Fatalf("Route = %#v", ci.Route)
	}
}

func TestFormLimits(t *testing.T) {
	t.Parallel()
	var zero FormLimits
	if zero.HasFiles() || zero.HasFields() || zero.HasPartSize() {
		t.Fatal("the zero value has limits set")
	}
	// An explicit 0 is "set"; it differs from "not specified".
	l := zero.WithFiles(0)
	if !l.HasFiles() || l.HasFields() || l.HasPartSize() || l.MaxFiles != 0 {
		t.Fatalf("WithFiles(0) = %+v", l)
	}
	d := l.WithDefaults()
	if d.MaxFiles != 0 || d.MaxFields != DefaultMaxFields || d.MaxPartSize != DefaultMaxPartSize {
		t.Fatalf("WithDefaults = %+v", d)
	}
	if got := zero.WithDefaults(); got.MaxFiles != DefaultMaxFiles || got.MaxFields != 1000 || got.MaxPartSize != 1024*1024 {
		t.Fatalf("zero.WithDefaults = %+v", got)
	}
	// Each key inherits independently and the level closer to the route wins.
	outer := zero.WithFields(5).WithFiles(6)
	inner := zero.WithFiles(0).WithPartSize(7)
	got := outer.Override(inner)
	if want := zero.WithFields(5).WithFiles(0).WithPartSize(7); got != want {
		t.Fatalf("Override = %+v, want %+v", got, want)
	}
	if got := outer.Override(FormLimits{}); got != outer {
		t.Fatalf("Override(zero) = %+v", got)
	}
}

func TestAppRoot(t *testing.T) {
	t.Parallel()
	ci := &Info{RootPath: "/mnt"}
	if ci.HasAppRoot() || ci.AppRoot() != "/mnt" {
		t.Fatalf("unset: has=%v root=%q", ci.HasAppRoot(), ci.AppRoot())
	}
	ci.AppRootPath = "/top"
	if !ci.HasAppRoot() || ci.AppRoot() != "/top" {
		t.Fatalf("set: has=%v root=%q", ci.HasAppRoot(), ci.AppRoot())
	}
	// app_root_path may be set to "" explicitly.
	ci = &Info{RootPath: "/mnt", AppRootSet: true}
	if !ci.HasAppRoot() || ci.AppRoot() != "" {
		t.Fatalf("explicit empty: has=%v root=%q", ci.HasAppRoot(), ci.AppRoot())
	}
}

func TestPathParams(t *testing.T) {
	t.Parallel()
	// Set by whoever created the Info: no router involved.
	ci := &Info{PathParams: map[string]string{"id": "5"}}
	if v, ok := ci.PathParam("id"); !ok || v != "5" {
		t.Fatalf("PathParam(id) = %q %v", v, ok)
	}
	if _, ok := ci.PathParam("x"); ok {
		t.Fatal("PathParam(x) found")
	}
	if m := ci.PathParamMap(); !reflect.DeepEqual(m, map[string]string{"id": "5"}) {
		t.Fatalf("PathParamMap = %v", m)
	}
	if m := (&Info{}).PathParamMap(); m != nil {
		t.Fatalf("empty PathParamMap = %v", m)
	}

	// Matched by the router: a later entry with the same name wins.
	ci = &Info{}
	ci.AddParams(nil, nil) // a no-op
	ci.AddParams([]string{"a", "b"}, []string{"1", "2"})
	if m := ci.PathParamMap(); len(m) != 2 || m["a"] != "1" || m["b"] != "2" {
		t.Fatalf("PathParamMap = %v", m)
	}
	ci.AddParams([]string{"a"}, []string{"3"}) // the cached map is forgotten
	if v, _ := ci.PathParam("a"); v != "3" {
		t.Fatalf("PathParam(a) = %q, want the later entry", v)
	}
	if m := ci.PathParamMap(); len(m) != 2 || m["a"] != "3" || m["b"] != "2" {
		t.Fatalf("PathParamMap after AddParams = %v", m)
	}
}

func TestPathParamMapConcurrentFirstUse(t *testing.T) {
	t.Parallel()
	ci := &Info{}
	ci.AddParams([]string{"a", "b"}, []string{"x", "y"})
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if m := ci.PathParamMap(); len(m) != 2 || m["a"] != "x" || m["b"] != "y" {
				t.Errorf("PathParamMap = %v", m)
			}
		})
	}
	wg.Wait()
}

func TestRequestScheme(t *testing.T) {
	t.Parallel()
	plain := httptest.NewRequest("GET", "http://h/", nil)
	secure := httptest.NewRequest("GET", "https://h/", nil)
	tests := []struct {
		name string
		r    *http.Request
		ci   *Info
		ws   bool
		want string
	}{
		{"http", plain, nil, false, "http"},
		{"https", secure, nil, false, "https"},
		{"ws", plain, nil, true, "ws"},
		{"wss", secure, nil, true, "wss"},
		{"override", plain, &Info{Scheme: "https"}, false, "https"},
		{"empty override", plain, &Info{}, false, "http"},
	}
	for _, tc := range tests {
		if got := RequestScheme(tc.r, tc.ci, tc.ws); got != tc.want {
			t.Errorf("%s: RequestScheme = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestRequestClientAndServer(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "203.0.113.9:4000"
	if got := RequestClient(r, nil); got != (datastructures.Address{Host: "203.0.113.9", Port: 4000}) {
		t.Fatalf("RequestClient = %+v", got)
	}
	r.RemoteAddr = "@"
	if got := RequestClient(r, nil); got != (datastructures.Address{}) {
		t.Fatalf("RequestClient(unix) = %+v", got)
	}
	ci := &Info{Client: &datastructures.Address{Host: "1.2.3.4", Port: 9}}
	if got := RequestClient(r, ci); got.Host != "1.2.3.4" || got.Port != 9 {
		t.Fatalf("RequestClient(override) = %+v", got)
	}
	if got := RequestServer(r, nil); got != (urlx.Server{}) {
		t.Fatalf("RequestServer(none) = %+v", got)
	}
	ci = &Info{Server: &urlx.Server{Host: "h", Port: 80, Has: true}}
	if got := RequestServer(r, ci); got.Host != "h" || got.Port != 80 || !got.Has {
		t.Fatalf("RequestServer(override) = %+v", got)
	}
}

func TestAbsoluteAndBaseURL(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("GET", "http://testserver/sub/items?q=1", nil)
	if got := AbsoluteURL(r, nil, false).String(); got != "http://testserver/sub/items?q=1" {
		t.Fatalf("AbsoluteURL = %q", got)
	}
	if got := AbsoluteURL(r, nil, true).String(); got != "ws://testserver/sub/items?q=1" {
		t.Fatalf("AbsoluteURL(ws) = %q", got)
	}
	// The original scope path wins over a stripped r.URL.Path.
	ci := &Info{Path: "/mnt/sub/items"}
	if got := AbsoluteURL(r, ci, false).String(); got != "http://testserver/mnt/sub/items?q=1" {
		t.Fatalf("AbsoluteURL(scope path) = %q", got)
	}
	if got := BaseURL(r, nil, false).String(); got != "http://testserver/" {
		t.Fatalf("BaseURL = %q", got)
	}
	ci = &Info{RootPath: "/root/mnt", AppRootPath: "/root"}
	if got := BaseURL(r, ci, false).String(); got != "http://testserver/root/" {
		t.Fatalf("BaseURL(app root) = %q", got)
	}
	ci = &Info{RootPath: "/api/v1"}
	if got := BaseURL(r, ci, false).String(); got != "http://testserver/api/v1/" {
		t.Fatalf("BaseURL(root path) = %q", got)
	}
}

func TestHeadersCookiesQuery(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("GET", "/?a=1&a=2&b=x", nil)
	r.Header.Add("Cookie", "k=v; z=1")
	r.Header.Add("Cookie", "k=w")
	h := Headers(r)
	if got := Cookies(h); !reflect.DeepEqual(got, map[string]string{"k": "w", "z": "1"}) {
		t.Fatalf("Cookies = %v", got)
	}
	q := Query(r)
	if got := q.GetList("a"); !reflect.DeepEqual(got, []string{"1", "2"}) {
		t.Fatalf("Query a = %v", got)
	}
	if got := Query(httptest.NewRequest("GET", "/", nil)); got.Len() != 0 {
		t.Fatalf("empty Query = %v", got)
	}
}

// A proxy-headers layer overrides the client; RequestClient, the scheme and the URL then show it.
func TestSetClient(t *testing.T) {
	t.Parallel()
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:1234"
	ci := &Info{}
	if got := RequestClient(r, ci); got.Host != "127.0.0.1" || got.Port != 1234 {
		t.Fatalf("before: %+v", got)
	}
	ci.SetClient("203.0.113.9", 0)
	if got := RequestClient(r, ci); got.Host != "203.0.113.9" || got.Port != 0 {
		t.Fatalf("after: %+v", got)
	}
	if r.RemoteAddr != "127.0.0.1:1234" {
		t.Fatalf("the request changed: %s", r.RemoteAddr)
	}
}
