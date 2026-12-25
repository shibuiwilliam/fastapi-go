package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/dispatch"
)

// This file replays testdata/mount_golden.json, which testdata/gen_mount_golden.py
// recorded by running the real Starlette code (Router.app, Mount, Host, url_path_for,
// request.url_for) at the pinned reference commit. A Mount with routes becomes a
// sub-application here, a plain ASGI app becomes an http.Handler. There is no
// -update flag: only the generator writes the file.

type mgURLQuery struct {
	Name      string            `json:"name"`
	Params    map[string]string `json:"params"`
	GoDiffers string            `json:"go_differs"`
}

type mgNode struct {
	T       string       `json:"t"`
	Path    string       `json:"path"`
	Host    string       `json:"host"`
	Name    *string      `json:"name"`
	Methods []string     `json:"methods"`
	Prefix  string       `json:"prefix"`
	Routes  []mgNode     `json:"routes"`
	Asgi    string       `json:"asgi"`
	URLFor  []mgURLQuery `json:"url_for"`
}

type mgRequest struct {
	Method   string `json:"method"`
	Path     string `json:"path"`
	Host     string `json:"host"`
	RootPath string `json:"root_path"`
	Scheme   string `json:"scheme"`
	Query    string `json:"query"`
	RawPath  string `json:"raw_path"`
	WS       bool   `json:"ws"`
}

type mgResult struct {
	Status   int            `json:"status"`
	Location string         `json:"location"`
	Allow    string         `json:"allow"`
	JSON     map[string]any `json:"json"`
	Exc      string         `json:"exception"`
	WS       *struct {
		Accepted bool           `json:"accepted"`
		JSON     map[string]any `json:"json"`
	} `json:"ws"`
}

type mgURLResult struct {
	Path      string `json:"path"`
	Host      string `json:"host"`
	Protocol  string `json:"protocol"`
	Abs       string `json:"abs"`
	AbsHTTP   string `json:"abs_http"`
	NoMatch   string `json:"nomatch"`
	Assertion bool   `json:"assertion"`
}

type mgScenario struct {
	Name           string        `json:"name"`
	Routes         []mgNode      `json:"routes"`
	Requests       []mgRequest   `json:"requests"`
	URLs           []mgURLQuery  `json:"urls"`
	RequestResults []mgResult    `json:"request_results"`
	URLResults     []mgURLResult `json:"url_results"`
}

type mgInvalid struct {
	Node  mgNode  `json:"node"`
	Error *string `json:"error"`
}

type mgGolden struct {
	Commit    string       `json:"starlette_commit"`
	Scenarios []mgScenario `json:"scenarios"`
	Invalid   []mgInvalid  `json:"invalid"`
}

func loadMountGolden(t *testing.T) mgGolden {
	t.Helper()
	data, err := os.ReadFile("testdata/mount_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g mgGolden
	if err := json.Unmarshal(data, &g); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(g.Commit, "a82d635") {
		t.Fatalf("golden recorded at Starlette %s, want a82d635 (D-042)", g.Commit)
	}
	return g
}

// mgKey is the key of a url_for result in the echo: name + json.dumps(params,
// sort_keys=True).
func mgKey(q mgURLQuery) string {
	keys := make([]string, 0, len(q.Params))
	for k := range q.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	sb.WriteString(q.Name + "{")
	for i, k := range keys {
		if i > 0 {
			sb.WriteString(", ")
		}
		kb, _ := json.Marshal(k)
		vb, _ := json.Marshal(q.Params[k])
		sb.WriteString(string(kb) + ": " + string(vb))
	}
	sb.WriteString("}")
	return sb.String()
}

// mgEnv collects what the WebSocket endpoints saw: a handshake is not completed
// in these tests (a recorder cannot be hijacked), so the endpoint records the echo
// that the Python endpoint sends as its first message.
type mgEnv struct {
	mu sync.Mutex
	ws map[string]any
}

func (e *mgEnv) record(body map[string]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Through JSON, like the message of the golden.
	data, _ := json.Marshal(body)
	e.ws = nil
	_ = json.Unmarshal(data, &e.ws)
}

func (e *mgEnv) take() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := e.ws
	e.ws = nil
	return m
}

// mgBody is the echo of a request seen from inside (the counterpart of echo_route,
// echo_ws and echo_asgi of the generator).
func mgBody(conn HTTPConnection, root string, kind, name, label string) map[string]any {
	r := conn.HTTPRequest()
	ci := conninfo.Of(r)
	body := map[string]any{
		"kind":        kind,
		"path":        dispatch.ScopePath(r, ci),
		"root_path":   root,
		"path_params": conn.PathParams(),
	}
	if kind == "route" {
		body["name"] = name
	} else {
		body["label"] = label
		body["app_root_path"] = ci.AppRoot()
	}
	return body
}

// mgEcho is the endpoint of the scenarios.
func mgEcho(env *mgEnv, kind, name, label string, urlFor []mgURLQuery) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		req := NewRequest(r)
		body := mgBody(req, req.RootPath(), kind, name, label)
		if dispatch.IsWebSocketUpgrade(r) {
			env.record(body)
			return
		}
		if len(urlFor) > 0 {
			urls := map[string]string{}
			for _, q := range urlFor {
				u, err := req.URLFor(q.Name, q.Params)
				var pe *datastructures.PathParamError
				switch {
				case errors.As(err, &pe):
					urls[mgKey(q)] = "AssertionError"
				case err != nil:
					urls[mgKey(q)] = "NoMatchFound: " + err.Error()
				default:
					urls[mgKey(q)] = u.String()
				}
			}
			body["urls"] = urls
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(body)
	})
}

// mgRegistrar is what App and APIRouter share.
type mgRegistrar interface {
	Registrar
	AddRoute(path string, methods []string, h http.Handler, opts ...RouteOption)
	Mount(path string, h http.Handler, opts ...RouteOption)
	Host(pattern string, h http.Handler, opts ...RouteOption)
	IncludeRouter(r *APIRouter, opts ...IncludeOption)
}

// mgBuild registers nodes on reg.
func mgBuild(env *mgEnv, reg mgRegistrar, nodes []mgNode) {
	for _, n := range nodes {
		var opts []RouteOption
		if n.Name != nil {
			opts = append(opts, Name(*n.Name))
		}
		var h http.Handler
		if n.T == "mount" || n.T == "host" {
			if n.Asgi != "" {
				h = mgEcho(env, "asgi", "", n.Asgi, nil)
			} else {
				sub := New()
				mgBuild(env, sub, n.Routes)
				h = sub
			}
		}
		switch n.T {
		case "route":
			reg.AddRoute(n.Path, n.Methods, mgEcho(env, "route", *n.Name, "", n.URLFor), opts...)
		case "ws":
			WebSocketRoute(reg, n.Path, func(_ context.Context, ws *WebSocket, _ struct{}) error {
				env.record(mgBody(ws, ws.RootPath(), "route", *n.Name, ""))
				return nil
			}, opts...)
		case "mount":
			reg.Mount(n.Path, h, opts...)
		case "host":
			reg.Host(n.Host, h, opts...)
		case "include":
			r := NewRouter()
			mgBuild(env, r, n.Routes)
			reg.IncludeRouter(r, Prefix(n.Prefix))
		}
	}
}

func mgServe(app *App, r mgRequest) *httptest.ResponseRecorder {
	req := httptest.NewRequest(r.Method, "/", nil)
	// The path of the scope is the decoded one; set it directly, so that "//" and
	// "%2F" reach the router as they are.
	req.URL.Path, req.URL.RawQuery = r.Path, r.Query
	if r.RawPath != "" && r.RawPath != r.Path {
		req.URL.RawPath = r.RawPath
	}
	req.Host = r.Host
	if r.WS {
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==")
	}
	if r.Scheme == "https" || r.RootPath != "" {
		ci := &conninfo.Info{RootPath: r.RootPath}
		if r.Scheme == "https" {
			ci.Scheme = "https"
		}
		req = conninfo.With(req, ci)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}

func TestMountStarletteGolden(t *testing.T) {
	t.Parallel()
	g := loadMountGolden(t)
	for _, sc := range g.Scenarios {
		t.Run(sc.Name, func(t *testing.T) {
			t.Parallel()
			app := New()
			env := &mgEnv{}
			mgBuild(env, app, sc.Routes)
			if err := app.Build(); err != nil {
				t.Fatal(err)
			}
			for i, r := range sc.Requests {
				want := sc.RequestResults[i]
				t.Run(fmt.Sprintf("%s %s %s root=%q", r.Method, r.Host, r.Path, r.RootPath), func(t *testing.T) {
					env.take()
					rec := mgServe(app, r)
					if r.WS {
						got := env.take()
						switch {
						case want.WS.Accepted && got == nil:
							t.Fatalf("the handshake was not accepted (status %d), want the echo %v", rec.Code, want.WS.JSON)
						case want.WS.Accepted && !reflect.DeepEqual(got, want.WS.JSON):
							gb, _ := json.Marshal(got)
							wb, _ := json.Marshal(want.WS.JSON)
							t.Errorf("echo\n got %s\nwant %s", gb, wb)
						case !want.WS.Accepted && (got != nil || rec.Code != http.StatusForbidden):
							t.Errorf("handshake = %d, handler saw %v; want it closed before accept (403)", rec.Code, got)
						}
						return
					}
					if rec.Code != want.Status {
						t.Fatalf("status = %d, want %d (body %q)", rec.Code, want.Status, rec.Body)
					}
					if got := rec.Header().Get("Location"); got != want.Location {
						t.Errorf("Location = %q, want %q", got, want.Location)
					}
					if got := rec.Header().Get("Allow"); got != want.Allow {
						t.Errorf("Allow = %q, want %q", got, want.Allow)
					}
					if want.JSON == nil {
						return
					}
					var got map[string]any
					if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
						t.Fatalf("body %q: %v", rec.Body, err)
					}
					if !reflect.DeepEqual(got, want.JSON) {
						gb, _ := json.Marshal(got)
						wb, _ := json.Marshal(want.JSON)
						t.Errorf("body\n got %s\nwant %s", gb, wb)
					}
				})
			}
			for i, q := range sc.URLs {
				want := sc.URLResults[i]
				t.Run(mgKey(q), func(t *testing.T) {
					if q.GoDiffers != "" {
						t.Skipf("known difference: %s (TestMountNameEmptyIsUnnamed pins the Go behaviour)", q.GoDiffers)
					}
					p, err := app.URLPathFor(q.Name, q.Params)
					switch {
					case want.Assertion:
						var pe *datastructures.PathParamError
						if !errors.As(err, &pe) {
							t.Fatalf("err = %v (%+v), want a *PathParamError", err, p)
						}
					case want.NoMatch != "":
						var nm *datastructures.NoMatchFoundError
						if !errors.As(err, &nm) {
							t.Fatalf("err = %v (%+v), want a *NoMatchFoundError", err, p)
						}
						name, params := mgParseNoMatch(t, want.NoMatch)
						if nm.Name != name || !slices.Equal(nm.Params, params) {
							t.Errorf("NoMatchFound = %q %q, want %q %q (%s)", nm.Name, nm.Params, name, params, want.NoMatch)
						}
					default:
						if err != nil {
							t.Fatal(err)
						}
						if p.Path != want.Path || p.Host != want.Host || p.Protocol != want.Protocol {
							t.Errorf("URLPath = %+v, want path %q host %q protocol %q", p, want.Path, want.Host, want.Protocol)
						}
						if got := p.MakeAbsoluteURL(datastructures.NewURL("https://whatever/base/")).String(); got != want.Abs {
							t.Errorf("absolute (https base) = %q, want %q", got, want.Abs)
						}
						if got := p.MakeAbsoluteURL(datastructures.NewURL("http://x.test")).String(); got != want.AbsHTTP {
							t.Errorf("absolute (http base) = %q, want %q", got, want.AbsHTTP)
						}
					}
				})
			}
		})
	}
}

func TestMountDefinitionsStarletteRefuses(t *testing.T) {
	t.Parallel()
	g := loadMountGolden(t)
	for _, c := range g.Invalid {
		if c.Error == nil {
			t.Fatalf("the golden has no error for %+v", c.Node)
		}
		_, want, _ := strings.Cut(*c.Error, ": ")
		t.Run(want, func(t *testing.T) {
			app := New()
			mgBuild(&mgEnv{}, app, []mgNode{c.Node})
			err := app.Build()
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("Build = %v, want an error containing %q", err, want)
			}
		})
	}
}

var noMatchRe = regexp.MustCompile(`^No route exists for name "(.*)" and params "(.*)"\.$`)

// mgParseNoMatch reads Starlette's message; the parameters are sorted, because
// Starlette lists them in the order of the keyword arguments and a Go map has none.
func mgParseNoMatch(t *testing.T, msg string) (string, []string) {
	t.Helper()
	m := noMatchRe.FindStringSubmatch(msg)
	if m == nil {
		t.Fatalf("unexpected NoMatchFound message %q", msg)
	}
	var params []string
	if m[2] != "" {
		params = strings.Split(m[2], ", ")
		sort.Strings(params)
	}
	return m[1], params
}
