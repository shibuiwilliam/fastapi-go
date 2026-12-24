package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The tests run the real binary: TestMain builds it once, and the end-to-end tests below
// start it as a process, in the module (for the fixtures under testdata) or in a project
// that "fastapi-go new" made in a temporary directory.

var (
	cliBin   string // the fastapi-go binary
	repoRoot string // the module root
)

func TestMain(m *testing.M) {
	code := func() int {
		var err error
		if repoRoot, err = filepath.Abs("../.."); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		dir, err := os.MkdirTemp("", "fastapi-go-cli-test-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(dir)
		cliBin = filepath.Join(dir, "fastapi-go")
		if runtime.GOOS == "windows" {
			cliBin += ".exe"
		}
		if out, err := exec.Command("go", "build", "-o", cliBin, ".").CombinedOutput(); err != nil {
			fmt.Fprintf(os.Stderr, "go build: %v\n%s", err, out)
			return 1
		}
		return m.Run()
	}()
	os.Exit(code)
}

type result struct {
	stdout, stderr string
	code           int
}

// offline keeps the go command from reaching the network: the module cache has what the
// tests need.
func offline(env []string) []string {
	return append(env, "GOPROXY=off", "GOFLAGS=")
}

// cli runs the binary in dir with the extra environment, and waits.
func cli(t *testing.T, dir string, env []string, args ...string) result {
	t.Helper()
	cmd := exec.Command(cliBin, args...)
	cmd.Dir = dir
	cmd.Env = offline(append(os.Environ(), env...))
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		t.Fatalf("%v: %v", args, err)
	}
	return result{out.String(), errOut.String(), code}
}

func skipShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds programs with the go command")
	}
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

// newProject makes a project with "fastapi-go new" in a temporary directory and returns it.
func newProject(t *testing.T, name string, extra ...string) string {
	t.Helper()
	parent := t.TempDir()
	args := append([]string{"new", name, "--module", "example.com/" + name, "--replace", repoRoot}, extra...)
	if r := cli(t, parent, nil, args...); r.code != 0 {
		t.Fatalf("new: code %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	return filepath.Join(parent, name)
}

// server is a running fastapi-go (or a program) process.
type server struct {
	t    *testing.T
	cmd  *exec.Cmd
	url  string
	out  *syncBuffer
	done chan error
}

type syncBuffer struct {
	mu chan struct{}
	b  bytes.Buffer
}

func newSyncBuffer() *syncBuffer { return &syncBuffer{mu: make(chan struct{}, 1)} }
func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu <- struct{}{}
	defer func() { <-s.mu }()
	return s.b.Write(p)
}
func (s *syncBuffer) String() string {
	s.mu <- struct{}{}
	defer func() { <-s.mu }()
	return s.b.String()
}

// start runs the CLI in dir without waiting and registers its cleanup (SIGINT, then kill).
func start(t *testing.T, dir string, env []string, port int, args ...string) *server {
	t.Helper()
	cmd := exec.Command(cliBin, args...)
	cmd.Dir = dir
	cmd.Env = offline(append(os.Environ(), env...))
	out := newSyncBuffer()
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 5 * time.Second // a grandchild may hold the pipe
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &server{t: t, cmd: cmd, url: fmt.Sprintf("http://127.0.0.1:%d", port), out: out, done: make(chan error, 1)}
	go func() { s.done <- cmd.Wait(); close(s.done) }()
	t.Cleanup(func() {
		select {
		case <-s.done:
			return
		default:
		}
		cmd.Process.Signal(os.Interrupt)
		select {
		case <-s.done:
		case <-time.After(10 * time.Second):
			cmd.Process.Kill()
			<-s.done
		}
	})
	return s
}

// get polls GET path until the status is 200 and the body satisfies ok, for up to 90 s (the
// first build of a program is slow).
func (s *server) waitBody(path string, ok func(string) bool) string {
	s.t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		select {
		case err := <-s.done:
			s.t.Fatalf("the process ended (%v) before %s answered:\n%s", err, path, s.out.String())
		default:
		}
		resp, err := http.Get(s.url + path)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			last = string(b)
			if resp.StatusCode == 200 && ok(last) {
				return last
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	s.t.Fatalf("GET %s did not answer as expected (last body %q):\n%s", path, last, s.out.String())
	return ""
}

func (s *server) stop() int {
	s.t.Helper()
	s.cmd.Process.Signal(os.Interrupt)
	select {
	case err := <-s.done:
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode()
		}
		return 0
	case <-time.After(15 * time.Second):
		s.t.Fatalf("the process did not stop after SIGINT:\n%s", s.out.String())
	}
	return -1
}

func any200(string) bool { return true }

// --- usage ---

func TestUsage(t *testing.T) {
	r := cli(t, t.TempDir(), nil, "--help")
	if r.code != 0 {
		t.Fatalf("--help: code %d", r.code)
	}
	for _, c := range []string{"dev", "run", "openapi", "proto", "sdl", "vet", "new"} {
		if !strings.Contains(r.stdout, c) {
			t.Errorf("--help does not list %q:\n%s", c, r.stdout)
		}
	}
	if h := cli(t, t.TempDir(), nil, "help", "dev"); h.code != 0 || !strings.Contains(h.stdout, "--reload") {
		t.Errorf("help dev: %d\n%s", h.code, h.stdout)
	}
	if h := cli(t, t.TempDir(), nil, "dev", "--help"); h.code != 0 || !strings.Contains(h.stdout, "--host") {
		t.Errorf("dev --help: %d\n%s", h.code, h.stdout)
	}
	if r := cli(t, t.TempDir(), nil); r.code != 2 || !strings.Contains(r.stderr, "Usage") {
		t.Errorf("no arguments: code %d\n%s", r.code, r.stderr)
	}
	if r := cli(t, t.TempDir(), nil, "frobnicate"); r.code != 2 || !strings.Contains(r.stderr, "frobnicate") {
		t.Errorf("unknown command: code %d\n%s", r.code, r.stderr)
	}
	if r := cli(t, t.TempDir(), nil, "run", "--nope"); r.code != 2 || !strings.Contains(r.stderr, "--nope") {
		t.Errorf("unknown flag: code %d\n%s", r.code, r.stderr)
	}
	if r := cli(t, t.TempDir(), nil, "run", "--port", "abc"); r.code != 2 || !strings.Contains(r.stderr, "--port") {
		t.Errorf("bad port: code %d\n%s", r.code, r.stderr)
	}
	if v := cli(t, t.TempDir(), nil, "version"); v.code != 0 || !strings.HasPrefix(v.stdout, "fastapi-go ") {
		t.Errorf("version: %d %q", v.code, v.stdout)
	}
}

// --- the plans of dev and run (fastapi-cli's defaults) ---

func TestServePlan(t *testing.T) {
	tests := []struct {
		name    string
		cmd     string
		args    []string
		pkg     string
		host    string
		port    int
		reload  bool
		uvArgs  []string
		wantErr string
	}{
		{name: "dev defaults", cmd: "dev", pkg: ".", host: "127.0.0.1", port: 8000, reload: true,
			uvArgs: []string{"--host", "127.0.0.1", "--port", "8000"}},
		{name: "run defaults", cmd: "run", pkg: ".", host: "0.0.0.0", port: 8000,
			uvArgs: []string{"--host", "0.0.0.0", "--port", "8000"}},
		{name: "dev options", cmd: "dev", args: []string{"./cmd/app", "--host=0.0.0.0", "--port", "9000", "--no-reload", "--root-path", "/api", "--no-proxy-headers", "--forwarded-allow-ips", "*"},
			pkg: "./cmd/app", host: "0.0.0.0", port: 9000,
			uvArgs: []string{"--host", "0.0.0.0", "--port", "9000", "--root-path", "/api", "--no-proxy-headers", "--forwarded-allow-ips", "*"}},
		{name: "run workers and passthrough", cmd: "run", args: []string{"--workers", "4", "--", "--log-level", "debug"},
			pkg: ".", host: "0.0.0.0", port: 8000,
			uvArgs: []string{"--host", "0.0.0.0", "--port", "8000", "--workers", "4", "--log-level", "debug"}},
		{name: "dev reload dirs", cmd: "dev", args: []string{"--reload-dir", "a", "--reload-dir", "b"},
			pkg: ".", host: "127.0.0.1", port: 8000, reload: true,
			uvArgs: []string{"--host", "127.0.0.1", "--port", "8000"}},
		{name: "two packages", cmd: "run", args: []string{"a", "b"}, wantErr: "one package"},
		{name: "workers with dev", cmd: "dev", args: []string{"--workers", "2"}, wantErr: "--workers"},
		{name: "reload with run", cmd: "run", args: []string{"--reload"}, wantErr: "--reload"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p, err := planServe(tc.cmd, tc.args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if p.pkg != tc.pkg || p.host != tc.host || p.port != tc.port || p.reload != tc.reload {
				t.Errorf("plan = %+v", p)
			}
			if strings.Join(p.uvArgs, " ") != strings.Join(tc.uvArgs, " ") {
				t.Errorf("uvArgs = %q, want %q", p.uvArgs, tc.uvArgs)
			}
		})
	}
	p, _ := planServe("dev", []string{"--reload-dir", "a", "--reload-dir", "b"})
	if strings.Join(p.reloadDirs, ",") != "a,b" {
		t.Errorf("reloadDirs = %v", p.reloadDirs)
	}
}

// --- new ---

func TestNew(t *testing.T) {
	parent := t.TempDir()
	r := cli(t, parent, nil, "new", "my-app", "--module", "example.com/acme/my-app", "--replace", repoRoot, "--no-tidy")
	if r.code != 0 {
		t.Fatalf("code %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	dir := filepath.Join(parent, "my-app")
	read := func(name string) string {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	gomod := read("go.mod")
	for _, want := range []string{"module example.com/acme/my-app", "require github.com/shibuiwilliam/fastapi-go v0.0.0", "replace github.com/shibuiwilliam/fastapi-go =>"} {
		if !strings.Contains(gomod, want) {
			t.Errorf("go.mod lacks %q:\n%s", want, gomod)
		}
	}
	if m := read("main.go"); !strings.Contains(m, "uvicorn.Main(newApp())") || !strings.Contains(m, `fastapi.Title("My App")`) {
		t.Errorf("main.go:\n%s", m)
	}
	if m := read("main_test.go"); !strings.Contains(m, "fastapitest.New") {
		t.Errorf("main_test.go:\n%s", m)
	}
	if m := read("README.md"); !strings.Contains(m, "fastapi-go dev") || !strings.HasPrefix(m, "# My App") {
		t.Errorf("README.md:\n%s", m)
	}
	if g := read(".gitignore"); !strings.Contains(g, "/my-app") {
		t.Errorf(".gitignore:\n%s", g)
	}
	if !strings.Contains(r.stdout, "fastapi-go dev") {
		t.Errorf("the next steps are not printed:\n%s", r.stdout)
	}

	// A directory with files in it is not touched; an empty one is used.
	if r := cli(t, parent, nil, "new", "my-app", "--no-tidy"); r.code == 0 || !strings.Contains(r.stderr, "not empty") {
		t.Errorf("existing project: code %d\n%s", r.code, r.stderr)
	}
	if err := os.Mkdir(filepath.Join(parent, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if r := cli(t, parent, nil, "new", "empty", "--no-tidy"); r.code != 0 {
		t.Errorf("empty directory: code %d\n%s", r.code, r.stderr)
	}
	for _, bad := range []string{"", "a b", "../x/.."} {
		if r := cli(t, parent, nil, "new", bad, "--no-tidy"); r.code != 2 {
			t.Errorf("name %q: code %d\n%s", bad, r.code, r.stderr)
		}
	}
}

// --module and --version are checked: a line break in the module path would add a directive
// to go.mod.
func TestNewRejectsBadModuleAndVersion(t *testing.T) {
	parent := t.TempDir()
	for _, args := range [][]string{
		{"--module", "example.com/x\nreplace github.com/shibuiwilliam/fastapi-go => ./evil"},
		{"--module", "a b"},
		{"--module", "-x"},
		{"--module", "a/../b"},
		{"--module", "a//b"},
		{"--module", ""},
		{"--version", "v1.2.3\nreplace x => y"},
		{"--version", "master"},
		{"--version", "1.2.3"},
	} {
		r := cli(t, parent, nil, append([]string{"new", "proj", "--no-tidy"}, args...)...)
		if r.code != 2 {
			t.Errorf("%q: code %d\n%s", args, r.code, r.stderr)
		}
		if _, err := os.Stat(filepath.Join(parent, "proj")); err == nil {
			t.Errorf("%q: the project was made", args)
			os.RemoveAll(filepath.Join(parent, "proj"))
		}
	}
	// What is valid goes through, and the file has one module directive.
	r := cli(t, parent, nil, "new", "proj", "--no-tidy", "--module", "example.com/acme/proj", "--version", "v0.0.0-20260102150405-abcdefabcdef")
	if r.code != 0 {
		t.Fatalf("code %d\n%s", r.code, r.stderr)
	}
	b, _ := os.ReadFile(filepath.Join(parent, "proj", "go.mod"))
	if strings.Count(string(b), "module ") != 1 || !strings.Contains(string(b), "fastapi-go v0.0.0-20260102150405-abcdefabcdef") {
		t.Errorf("go.mod:\n%s", b)
	}
	// --version latest leaves the version to go mod tidy.
	r = cli(t, parent, nil, "new", "lastproj", "--no-tidy", "--version", "latest")
	if b, _ := os.ReadFile(filepath.Join(parent, "lastproj", "go.mod")); r.code != 0 || strings.Contains(string(b), "latest") || strings.Contains(string(b), "require") {
		t.Errorf("--version latest: code %d\n%s", r.code, b)
	}
}

// "new ." makes the project in the current directory, named after it.
func TestNewInTheCurrentDirectory(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "my-shop")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	r := cli(t, dir, nil, "new", ".", "--no-tidy")
	if r.code != 0 {
		t.Fatalf("code %d\n%s", r.code, r.stderr)
	}
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil || !strings.Contains(string(b), "module my-shop\n") {
		t.Errorf("go.mod: %v\n%s", err, b)
	}
	if m, _ := os.ReadFile(filepath.Join(dir, "main.go")); !strings.Contains(string(m), `fastapi.Title("My Shop")`) {
		t.Errorf("main.go:\n%s", m)
	}
	// Not empty any more: the second one is refused, and says why.
	if r := cli(t, dir, nil, "new", ".", "--no-tidy"); r.code != 1 || !strings.Contains(r.stderr, "not empty") {
		t.Errorf("second: code %d\n%s", r.code, r.stderr)
	}
}

// The project that "new" makes builds, passes its own test and can be vetted.
func TestNewProjectBuildsAndPasses(t *testing.T) {
	skipShort(t)
	dir := newProject(t, "shop")
	cmd := exec.Command("go", "test", "-count=1", "./...")
	cmd.Dir = dir
	cmd.Env = offline(os.Environ())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go test in the new project: %v\n%s", err, out)
	}
}

// --- openapi, proto and sdl ---

func TestOpenAPIMatchesTheEndpoint(t *testing.T) {
	skipShort(t)
	dir := newProject(t, "shop")
	port := freePort(t)
	srv := start(t, dir, nil, port, "run", "--host", "127.0.0.1", "--port", fmt.Sprint(port))
	served := srv.waitBody("/openapi.json", any200)

	r := cli(t, dir, nil, "openapi")
	if r.code != 0 {
		t.Fatalf("openapi: code %d\n%s", r.code, r.stderr)
	}
	if got := strings.TrimSuffix(r.stdout, "\n"); got != served {
		t.Errorf("openapi differs from GET /openapi.json:\n%s\n---\n%s", got, served)
	}
	if !strings.HasSuffix(r.stdout, "\n") {
		t.Error("the output does not end with a newline")
	}

	// -o writes a file and prints nothing; --indent keeps the key order.
	file := filepath.Join(t.TempDir(), "out", "openapi.json")
	if r := cli(t, dir, nil, "openapi", "-o", file, "--indent", "2"); r.code != 0 || r.stdout != "" {
		t.Fatalf("openapi -o: code %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var want bytes.Buffer
	if err := json.Indent(&want, []byte(served), "", "  "); err != nil {
		t.Fatal(err)
	}
	if string(b) != want.String()+"\n" {
		t.Errorf("indented file differs:\n%s", b)
	}
	srv.stop()
}

func TestExportSDLAndProto(t *testing.T) {
	skipShort(t)
	pkg := "./cmd/fastapi-go/testdata/exportapp"
	t.Run("sdl", func(t *testing.T) {
		r := cli(t, repoRoot, []string{"EXPORTAPP_NOISE=1"}, "sdl", pkg)
		if r.code != 0 {
			t.Fatalf("code %d\n%s", r.code, r.stderr)
		}
		// Introspection is off and no SDL route is registered: the export still has the schema.
		if !strings.HasPrefix(r.stdout, "type Query {\n  item(itemId: Int!): Item\n}") {
			t.Errorf("sdl:\n%s", r.stdout)
		}
		if !strings.Contains(r.stderr, "stderr noise") {
			t.Errorf("the program's stderr is not passed through:\n%s", r.stderr)
		}
		file := filepath.Join(t.TempDir(), "schema.graphql")
		if f := cli(t, repoRoot, nil, "sdl", pkg, "-o", file); f.code != 0 || f.stdout != "" {
			t.Fatalf("sdl -o: %d\n%s%s", f.code, f.stdout, f.stderr)
		}
		if b, _ := os.ReadFile(file); string(b) != r.stdout {
			t.Errorf("file = %q, want %q", b, r.stdout)
		}
		if r := cli(t, repoRoot, nil, "sdl", pkg, "--schema", "/graphql"); r.code != 0 || !strings.HasPrefix(r.stdout, "type Query") {
			t.Errorf("sdl --schema /graphql: %d\n%s%s", r.code, r.stdout, r.stderr)
		}
		if r := cli(t, repoRoot, nil, "sdl", pkg, "--schema", "/nope"); r.code != 1 || !strings.Contains(r.stderr, "/nope") {
			t.Errorf("sdl --schema /nope: %d\n%s", r.code, r.stderr)
		}
	})
	t.Run("proto to stdout", func(t *testing.T) {
		r := cli(t, repoRoot, nil, "proto", pkg)
		if r.code != 0 {
			t.Fatalf("code %d\n%s", r.code, r.stderr)
		}
		for _, want := range []string{"syntax = \"proto3\";", "service ItemService {", "message GetItemRequest {"} {
			if !strings.Contains(r.stdout, want) {
				t.Errorf("proto lacks %q:\n%s", want, r.stdout)
			}
		}
	})
	t.Run("proto to a directory", func(t *testing.T) {
		out := t.TempDir()
		r := cli(t, repoRoot, nil, "proto", pkg, "-o", out)
		if r.code != 0 || r.stdout != "" {
			t.Fatalf("code %d\n%s%s", r.code, r.stdout, r.stderr)
		}
		b, err := os.ReadFile(filepath.Join(out, "items", "v1", "items.proto"))
		if err != nil || !strings.Contains(string(b), "package items.v1;") {
			t.Errorf("items/v1/items.proto: %v\n%s", err, b)
		}
		if !strings.Contains(r.stderr, "items/v1/items.proto") {
			t.Errorf("the written files are not listed:\n%s", r.stderr)
		}
	})
	t.Run("openapi of the same program", func(t *testing.T) {
		r := cli(t, repoRoot, nil, "openapi", pkg)
		if r.code != 0 || !strings.Contains(r.stdout, `"title":"Export App"`) {
			t.Errorf("code %d\n%s%s", r.code, r.stdout, r.stderr)
		}
	})
}

func TestExportFailures(t *testing.T) {
	skipShort(t)
	t.Run("build error", func(t *testing.T) {
		r := cli(t, repoRoot, nil, "openapi", "./cmd/fastapi-go/testdata/missing")
		if r.code != 1 || !strings.Contains(r.stderr, "missing") {
			t.Errorf("code %d\n%s", r.code, r.stderr)
		}
	})
	t.Run("a program that never answers", func(t *testing.T) {
		start := time.Now()
		r := cli(t, repoRoot, nil, "openapi", "./cmd/fastapi-go/testdata/hang", "--timeout", "2s")
		if r.code != 1 || !strings.Contains(r.stderr, "timed out") {
			t.Errorf("code %d\n%s", r.code, r.stderr)
		}
		if time.Since(start) > 60*time.Second {
			t.Error("the timeout did not stop the program")
		}
	})
	t.Run("a kind the app does not have", func(t *testing.T) {
		dir := newProject(t, "plain")
		r := cli(t, dir, nil, "sdl")
		if r.code != 1 || !strings.Contains(r.stderr, "unknown kind") {
			t.Errorf("code %d\n%s", r.code, r.stderr)
		}
	})
}

// --- the hidden export flag ---

// The flag that the CLI starts the program with is answered only with the marker that the
// CLI sets: started with the flag alone, a program writes nothing and says why (code 2).
func TestExportFlagNeedsTheMarker(t *testing.T) {
	skipShort(t)
	exe := filepath.Join(t.TempDir(), "exportapp")
	build := exec.Command("go", "build", "-o", exe, "./cmd/fastapi-go/testdata/exportapp")
	build.Dir = repoRoot
	build.Env = offline(os.Environ())
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	run := func(marker string, args ...string) result {
		cmd := exec.Command(exe, args...)
		cmd.Env = without(os.Environ(), "FASTAPI_GO_EXPORT")
		if marker != "" {
			cmd.Env = append(cmd.Env, "FASTAPI_GO_EXPORT="+marker)
		}
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		return result{out.String(), errOut.String(), code}
	}
	for _, spec := range []string{"sdl", "openapi", "proto"} {
		r := run("", "--fastapi-go-export="+spec)
		if r.code != 2 || r.stdout != "" || !strings.Contains(r.stderr, "only valid") {
			t.Errorf("%s without the marker: code %d, stdout %q, stderr %q", spec, r.code, r.stdout, r.stderr)
		}
		if r := run("", "--fastapi-go-export", spec); r.code != 2 || r.stdout != "" {
			t.Errorf("%s (two arguments) without the marker: code %d, stdout %q", spec, r.code, r.stdout)
		}
	}
	if r := run("1", "--fastapi-go-export=sdl"); r.code != 0 || !strings.HasPrefix(r.stdout, "type Query") {
		t.Errorf("with the marker: code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	// Through the CLI the marker is there: the commands in TestExportSDLAndProto work.
}

// dev and run do not pass the marker on: the flag after "--" does not export even when the
// developer's shell has the variable.
func TestServeDoesNotLetTheFlagExport(t *testing.T) {
	skipShort(t)
	r := cli(t, repoRoot, []string{"FASTAPI_GO_EXPORT=1"}, "run", "./cmd/fastapi-go/testdata/exportapp", "--", "--fastapi-go-export=sdl")
	if r.code != 2 || strings.Contains(r.stdout, "type Query") {
		t.Errorf("run: code %d, stdout %q\n%s", r.code, r.stdout, r.stderr)
	}
	r = cli(t, repoRoot, []string{"FASTAPI_GO_EXPORT=1"}, "dev", "--no-reload", "./cmd/fastapi-go/testdata/exportapp", "--", "--fastapi-go-export=sdl")
	if r.code != 2 || strings.Contains(r.stdout, "type Query") {
		t.Errorf("dev: code %d, stdout %q\n%s", r.code, r.stdout, r.stderr)
	}
}

// --- dev and run ---

func TestDevReloads(t *testing.T) {
	skipShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("the reloader needs Unix sockets inheritance")
	}
	dir := newProject(t, "shop")
	mainGo := filepath.Join(dir, "main.go")
	src, err := os.ReadFile(mainGo)
	if err != nil {
		t.Fatal(err)
	}
	// A route that shows the mode of the app: dev turns debug on.
	s := strings.Replace(string(src), "return app\n", "fastapi.Get(app, \"/mode\", mode)\n\treturn app\n", 1)
	s += "\nfunc mode(_ context.Context, _ struct{}) (map[string]any, error) {\n\treturn map[string]any{\"debug\": debugOn, \"env\": os.Getenv(\"FASTAPI_ENV\")}, nil\n}\n\nvar debugOn bool\n"
	s = strings.Replace(s, "fastapi.Get(app, \"/mode\", mode)", "debugOn = app.Debug()\n\tfastapi.Get(app, \"/mode\", mode)", 1)
	s = strings.Replace(s, "import (\n", "import (\n\t\"os\"\n", 1)
	if err := os.WriteFile(mainGo, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}

	port := freePort(t)
	srv := start(t, dir, nil, port, "dev", "--port", fmt.Sprint(port), "--", "--reload-delay", "0.1")
	first := srv.waitBody("/", func(b string) bool { return strings.Contains(b, "Hello World") })
	if first != `{"message":"Hello World"}` {
		t.Errorf("first body = %q", first)
	}
	mode := srv.waitBody("/mode", any200)
	if mode != `{"debug":true,"env":"development"}` && mode != `{"env":"development","debug":true}` {
		t.Errorf("mode = %q: dev did not set debug and FASTAPI_ENV", mode)
	}
	if !strings.Contains(srv.out.String(), "http://127.0.0.1:"+fmt.Sprint(port)) {
		t.Errorf("the banner does not give the address:\n%s", srv.out.String())
	}

	// A change to a source file is built and served.
	changed := strings.Replace(s, "Hello World", "Hello Reload", 1)
	if err := os.WriteFile(mainGo, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}
	srv.waitBody("/", func(b string) bool { return strings.Contains(b, "Hello Reload") })

	// A change that does not build keeps the running program and reports the compiler.
	if err := os.WriteFile(mainGo, []byte(changed+"\nfunc broken( {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(60 * time.Second)
	for !strings.Contains(srv.out.String(), "go build failed") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !strings.Contains(srv.out.String(), "go build failed") {
		t.Fatalf("the build failure is not reported:\n%s", srv.out.String())
	}
	srv.waitBody("/", func(b string) bool { return strings.Contains(b, "Hello Reload") })

	if code := srv.stop(); code != 0 {
		t.Errorf("exit code %d after SIGINT:\n%s", code, srv.out.String())
	}
	_, err = http.Get(srv.url + "/")
	if err == nil {
		t.Error("the server still answers after the stop")
	}
}

func TestDevBuildFailureExits(t *testing.T) {
	skipShort(t)
	dir := newProject(t, "shop")
	if err := os.WriteFile(filepath.Join(dir, "broken.go"), []byte("package main\nfunc broken( {\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := cli(t, dir, nil, "dev", "--port", fmt.Sprint(freePort(t)))
	if r.code != 1 || !strings.Contains(r.stderr, "broken.go") {
		t.Errorf("code %d\n%s", r.code, r.stderr)
	}
}

func TestRunServesAndStops(t *testing.T) {
	skipShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	dir := newProject(t, "shop")
	port := freePort(t)
	srv := start(t, dir, []string{"FASTAPI_GO_DEBUG="}, port, "run", "--host", "127.0.0.1", "--port", fmt.Sprint(port))
	srv.waitBody("/", func(b string) bool { return strings.Contains(b, "Hello World") })
	// run is the production mode: no reloader, so the debug page is off and the docs stay.
	srv.waitBody("/docs", any200)
	if strings.Contains(srv.out.String(), "reloader") {
		t.Errorf("run started a reloader:\n%s", srv.out.String())
	}
	if code := srv.stop(); code != 0 {
		t.Errorf("exit code %d after SIGINT:\n%s", code, srv.out.String())
	}
}

// mode reads GET /mode of testdata/modeapp.
type modeResponse struct {
	Debug       bool   `json:"debug"`
	Env         string `json:"env"`
	DebugEnv    string `json:"debug_env"`
	DebugEnvSet bool   `json:"debug_env_set"`
	ExportMark  string `json:"export_marker"`
}

func modeOf(t *testing.T, srv *server) modeResponse {
	t.Helper()
	var m modeResponse
	if err := json.Unmarshal([]byte(srv.waitBody("/mode", any200)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// run is production: FASTAPI_GO_DEBUG in the developer's environment does not turn the
// debug pages on in the program, and does not even reach it. dev does turn debug on.
func TestRunDoesNotEnableDebug(t *testing.T) {
	skipShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	pkg := "./cmd/fastapi-go/testdata/modeapp"
	env := []string{"FASTAPI_GO_DEBUG=1", "FASTAPI_GO_EXPORT=1"}

	port := freePort(t)
	srv := start(t, repoRoot, env, port, "run", pkg, "--host", "127.0.0.1", "--port", fmt.Sprint(port))
	if m := modeOf(t, srv); m.Debug || m.DebugEnvSet || m.ExportMark != "" || m.Env != "" {
		t.Errorf("run: mode = %+v: the debug variable reached the program", m)
	}
	srv.stop()

	port = freePort(t)
	srv = start(t, repoRoot, env, port, "dev", "--no-reload", pkg, "--port", fmt.Sprint(port))
	if m := modeOf(t, srv); !m.Debug || m.Env != "development" || m.ExportMark != "" {
		t.Errorf("dev: mode = %+v", m)
	}
	srv.stop()

	port = freePort(t)
	srv = start(t, repoRoot, nil, port, "dev", "--no-reload", "--no-debug", pkg, "--port", fmt.Sprint(port))
	if m := modeOf(t, srv); m.Debug {
		t.Errorf("dev --no-debug: mode = %+v", m)
	}
	srv.stop()
}

// dev on a non-loopback address says that the debug pages are exposed.
func TestDevWarnsOnANonLoopbackAddress(t *testing.T) {
	skipShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	pkg := "./cmd/fastapi-go/testdata/modeapp"
	port := freePort(t)
	srv := start(t, repoRoot, nil, port, "dev", "--no-reload", pkg, "--host", "0.0.0.0", "--port", fmt.Sprint(port))
	srv.waitBody("/mode", any200)
	if !strings.Contains(srv.out.String(), "debug pages are exposed on a non-loopback address") {
		t.Errorf("no warning:\n%s", srv.out.String())
	}
	srv.stop()

	port = freePort(t)
	srv = start(t, repoRoot, nil, port, "dev", "--no-reload", pkg, "--port", fmt.Sprint(port))
	srv.waitBody("/mode", any200)
	if strings.Contains(srv.out.String(), "non-loopback") {
		t.Errorf("a warning on 127.0.0.1:\n%s", srv.out.String())
	}
	srv.stop()
}

func TestRunPassesTheExitCodeOfTheProgram(t *testing.T) {
	skipShort(t)
	if runtime.GOOS == "windows" {
		t.Skip("signals")
	}
	dir := newProject(t, "shop")
	// A port that is taken: the program fails to start (uvicorn's code 3) and run says so.
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port
	r := cli(t, dir, nil, "run", "--host", "127.0.0.1", "--port", fmt.Sprint(port))
	if r.code != 3 {
		t.Errorf("code %d, want 3\n%s", r.code, r.stderr)
	}
}

// --- vet ---

func TestVetCallsTheVetBinary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub")
	}
	bin := t.TempDir()
	stub := "#!/bin/sh\necho \"args: $*\"\nexit 3\n"
	if err := os.WriteFile(filepath.Join(bin, "fastapi-go-vet"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	env := []string{"PATH=" + bin + string(os.PathListSeparator) + os.Getenv("PATH")}
	r := cli(t, t.TempDir(), env, "vet")
	if r.code != 3 || strings.TrimSpace(r.stdout) != "args: ./..." {
		t.Errorf("default: code %d, stdout %q, stderr %q", r.code, r.stdout, r.stderr)
	}
	r = cli(t, t.TempDir(), env, "vet", "-root", "x/y", "./a")
	if r.code != 3 || strings.TrimSpace(r.stdout) != "args: -root x/y ./a" {
		t.Errorf("arguments: code %d, stdout %q", r.code, r.stdout)
	}
}

func TestVetWithoutTheBinary(t *testing.T) {
	// An empty PATH has no fastapi-go-vet, and the CLI is not next to one either.
	env := []string{"PATH=" + t.TempDir()}
	r := cli(t, t.TempDir(), env, "vet")
	if r.code != 1 || !strings.Contains(r.stderr, "go install") || !strings.Contains(r.stderr, "fastapi-go-vet") {
		t.Errorf("code %d\n%s", r.code, r.stderr)
	}
}

// keep the imports honest on platforms where a test above is skipped.
var _ = context.Background
var _ = syscall.SIGINT
