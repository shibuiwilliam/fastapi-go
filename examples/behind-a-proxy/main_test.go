package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// serve runs app on a loopback port with cfg, as `uvicorn.Run` does, and returns its URL.
func serve(t *testing.T, app *fastapi.App, cfg uvicorn.Config) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Listener = ln
	cfg.LogWriter, cfg.AccessLogWriter = io.Discard, io.Discard
	s := uvicorn.NewServer(app, cfg)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("Serve: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("the server did not stop")
		}
	})
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := s.WaitStarted(wctx); err != nil {
		t.Fatal(err)
	}
	return "http://" + ln.Addr().String()
}

var client = &http.Client{
	Transport:     &http.Transport{DisableKeepAlives: true},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func fetch(t *testing.T, url string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			req.Host = hdr[i+1]
			continue
		}
		req.Header.Add(hdr[i], hdr[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func jsonEqual(t *testing.T, got string, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatalf("got %q: %v", got, err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(g)
	wb, _ := json.Marshal(w)
	if string(gb) != string(wb) {
		t.Errorf("got  %s\nwant %s", gb, wb)
	}
}

const (
	pathsApp = `"paths":{"/app":{"get":{"summary":"Read Main","operationId":"read_main_app_get","responses":{"200":{"description":"Successful Response","content":{"application/json":{"schema":{}}}}}}}}`
	info     = `"openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"}`
)

// test_tutorial001 / test_tutorial002 of FastAPI: root_path "/api/v1" comes from the
// server (--root-path), the proxy has stripped the prefix, and /openapi.json says
// where the API is.
func TestTutorial001And002WithARootPath(t *testing.T) {
	for name, mk := range map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002} {
		t.Run(name, func(t *testing.T) {
			base := serve(t, mk(), uvicorn.Config{RootPath: "/api/v1"})
			resp, body := fetch(t, base+"/app")
			if resp.StatusCode != 200 {
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}
			jsonEqual(t, body, `{"message":"Hello World","root_path":"/api/v1"}`)

			resp, body = fetch(t, base+"/openapi.json")
			if resp.StatusCode != 200 {
				t.Fatalf("status %d: %s", resp.StatusCode, body)
			}
			jsonEqual(t, body, `{`+info+`,`+pathsApp+`,"servers":[{"url":"/api/v1"}]}`)
		})
	}
}

// Without a root path the app is as usual: root_path is "" and there are no servers.
func TestTutorial001WithoutARootPath(t *testing.T) {
	base := serve(t, tutorial001(), uvicorn.Config{})
	_, body := fetch(t, base+"/app")
	jsonEqual(t, body, `{"message":"Hello World","root_path":""}`)
	_, body = fetch(t, base+"/openapi.json")
	jsonEqual(t, body, `{`+info+`,`+pathsApp+`}`)
}

// The docs page asks for the OpenAPI schema where the browser can reach it, behind the
// prefix of the proxy.
func TestDocsPointAtThePrefixedOpenAPIURL(t *testing.T) {
	base := serve(t, tutorial001(), uvicorn.Config{RootPath: "/api/v1"})
	resp, body := fetch(t, base+"/docs")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if !strings.Contains(body, "url: '/api/v1/openapi.json'") {
		t.Errorf("/docs does not use the prefixed openapi_url:\n%s", body)
	}
	_, body = fetch(t, base+"/redoc")
	if !strings.Contains(body, `spec-url="/api/v1/openapi.json"`) {
		t.Errorf("/redoc does not use the prefixed openapi_url:\n%s", body)
	}
}

// uvicorn puts the root path in front of the path of the request and Starlette takes it
// off again to route. A client that sends the prefixed path itself (a proxy that does not
// strip it) therefore gets a 404: a root path declares a proxy that strips.
func TestAPrefixedPathIsNotStrippedTwice(t *testing.T) {
	base := serve(t, tutorial001(), uvicorn.Config{RootPath: "/api/v1"})
	if resp, _ := fetch(t, base+"/api/v1/app"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("status %d, want 404", resp.StatusCode)
	}
}

// test_tutorial003: the root path comes before the servers of the app.
func TestTutorial003ServersStartWithTheRootPath(t *testing.T) {
	base := serve(t, tutorial003(), uvicorn.Config{RootPath: "/api/v1"})
	_, body := fetch(t, base+"/app")
	jsonEqual(t, body, `{"message":"Hello World","root_path":"/api/v1"}`)
	_, body = fetch(t, base+"/openapi.json")
	jsonEqual(t, body, `{`+info+`,"servers":[{"url":"/api/v1"},`+
		`{"url":"https://stag.example.com","description":"Staging environment"},`+
		`{"url":"https://prod.example.com","description":"Production environment"}],`+pathsApp+`}`)
}

// test_tutorial004: root_path_in_servers=False leaves the root path out.
func TestTutorial004RootPathNotInServers(t *testing.T) {
	base := serve(t, tutorial004(), uvicorn.Config{RootPath: "/api/v1"})
	_, body := fetch(t, base+"/app")
	jsonEqual(t, body, `{"message":"Hello World","root_path":"/api/v1"}`)
	_, body = fetch(t, base+"/openapi.json")
	jsonEqual(t, body, `{`+info+`,"servers":[`+
		`{"url":"https://stag.example.com","description":"Staging environment"},`+
		`{"url":"https://prod.example.com","description":"Production environment"}],`+pathsApp+`}`)
}

// test_tutorial001_01 and "Redirects with HTTPS": a peer in --forwarded-allow-ips (the
// loopback here) says that the client used https, so the redirect of the router goes to
// https. Without the headers it goes to http.
func TestRedirectUsesTheSchemeOfTheProxyHeaders(t *testing.T) {
	base := serve(t, tutorial001_01(), uvicorn.Config{})
	resp, _ := fetch(t, base+"/items", "Host", "mysuperapp.com")
	if resp.StatusCode != http.StatusTemporaryRedirect || resp.Header.Get("Location") != "http://mysuperapp.com/items/" {
		t.Errorf("without headers: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, _ = fetch(t, base+"/items", "Host", "mysuperapp.com", "X-Forwarded-Proto", "https", "X-Forwarded-For", "203.0.113.9")
	if resp.StatusCode != http.StatusTemporaryRedirect || resp.Header.Get("Location") != "https://mysuperapp.com/items/" {
		t.Errorf("with headers: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	resp, body := fetch(t, base+"/items/", "X-Forwarded-Proto", "https")
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	jsonEqual(t, body, `["plumbus","portal gun"]`)
}

// The server does not believe a peer that is not in --forwarded-allow-ips, and not
// anyone when the proxy headers are off, however the headers are set.
func TestRedirectIgnoresTheHeadersOfAnUntrustedPeerOrWhenOff(t *testing.T) {
	for name, cfg := range map[string]uvicorn.Config{
		"untrusted": {ForwardedAllowIPs: []string{"10.9.9.9"}},
		"off":       {NoProxyHeaders: true, ForwardedAllowIPs: []string{"*"}},
	} {
		t.Run(name, func(t *testing.T) {
			base := serve(t, tutorial001_01(), cfg)
			resp, _ := fetch(t, base+"/items", "Host", "mysuperapp.com", "X-Forwarded-Proto", "https")
			if got := resp.Header.Get("Location"); got != "http://mysuperapp.com/items/" {
				t.Errorf("Location = %q", got)
			}
		})
	}
}

// With a root path the redirect keeps it: Starlette redirects scope["path"] + "/", which
// is the path with the prefix (the one the browser used).
func TestRedirectKeepsTheRootPath(t *testing.T) {
	base := serve(t, tutorial001_01(), uvicorn.Config{RootPath: "/api/v1"})
	resp, _ := fetch(t, base+"/items", "Host", "mysuperapp.com", "X-Forwarded-Proto", "https")
	if resp.StatusCode != http.StatusTemporaryRedirect || resp.Header.Get("Location") != "https://mysuperapp.com/api/v1/items/" {
		t.Errorf("%d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
}
