package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// Unit tests of the pieces of the CLI that need no go command and no binary.

func TestServeEnv(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		name      string
		cmd       string
		debug     *bool
		environ   []string
		wantDebug string // "" with wantSet false: not in the environment
		wantSet   bool
		wantEnv   string
	}{
		{name: "dev turns debug on", cmd: "dev", environ: []string{"A=1"}, wantDebug: "1", wantSet: true, wantEnv: "development"},
		{name: "dev keeps the user's debug", cmd: "dev", environ: []string{"FASTAPI_GO_DEBUG=0"}, wantDebug: "0", wantSet: true, wantEnv: "development"},
		{name: "dev keeps the user's FASTAPI_ENV", cmd: "dev", environ: []string{"FASTAPI_ENV=staging"}, wantDebug: "1", wantSet: true, wantEnv: "staging"},
		{name: "dev --debug wins", cmd: "dev", debug: &yes, environ: []string{"FASTAPI_GO_DEBUG=0"}, wantDebug: "1", wantSet: true, wantEnv: "development"},
		{name: "dev --no-debug wins", cmd: "dev", debug: &no, environ: []string{"FASTAPI_GO_DEBUG=1"}, wantDebug: "0", wantSet: true, wantEnv: "development"},
		// run is production: the debug variable of the developer's shell does not reach it.
		{name: "run drops FASTAPI_GO_DEBUG", cmd: "run", environ: []string{"FASTAPI_GO_DEBUG=1", "A=1"}},
		{name: "run without it", cmd: "run", environ: []string{"A=1"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			environ := slices.Clone(tc.environ)
			env := serveEnv(tc.cmd, &servePlan{debug: tc.debug}, environ)
			got, set := envOf(env, "FASTAPI_GO_DEBUG")
			if got != tc.wantDebug || set != tc.wantSet {
				t.Errorf("FASTAPI_GO_DEBUG = %q (set %v), want %q (set %v)", got, set, tc.wantDebug, tc.wantSet)
			}
			if tc.cmd == "dev" {
				if e, _ := envOf(env, "FASTAPI_ENV"); e != tc.wantEnv {
					t.Errorf("FASTAPI_ENV = %q, want %q", e, tc.wantEnv)
				}
			} else if _, set := envOf(env, "FASTAPI_ENV"); set {
				t.Error("run set FASTAPI_ENV")
			}
			if v, _ := envOf(env, "A"); tc.environ != nil && slices.Contains(tc.environ, "A=1") && v != "1" {
				t.Error("the rest of the environment was dropped")
			}
			if !slices.Equal(environ, tc.environ) {
				t.Errorf("serveEnv changed its argument: %v", environ)
			}
		})
	}
}

// The marker of the hidden export flag never reaches a program that dev or run start: a
// flag passed after "--" must not export (docs/design/cli.md section 4.5).
func TestServeEnvDropsTheExportMarker(t *testing.T) {
	for _, cmd := range []string{"dev", "run"} {
		env := serveEnv(cmd, &servePlan{}, []string{"FASTAPI_GO_EXPORT=1", "B=2"})
		if _, set := envOf(env, "FASTAPI_GO_EXPORT"); set {
			t.Errorf("%s: FASTAPI_GO_EXPORT reaches the program: %v", cmd, env)
		}
		if v, _ := envOf(env, "B"); v != "2" {
			t.Errorf("%s: the environment lost B: %v", cmd, env)
		}
	}
}

func TestServeWarnings(t *testing.T) {
	yes, no := true, false
	tests := []struct {
		name  string
		cmd   string
		host  string
		debug *bool
		env   []string
		warn  bool
	}{
		{name: "dev loopback", cmd: "dev", host: "127.0.0.1"},
		{name: "dev localhost", cmd: "dev", host: "localhost"},
		{name: "dev ipv6 loopback", cmd: "dev", host: "::1"},
		{name: "dev 127.x", cmd: "dev", host: "127.0.0.2"},
		{name: "dev all interfaces", cmd: "dev", host: "0.0.0.0", warn: true},
		{name: "dev ipv6 any", cmd: "dev", host: "::", warn: true},
		{name: "dev a name", cmd: "dev", host: "example.com", warn: true},
		{name: "dev all interfaces, debug off", cmd: "dev", host: "0.0.0.0", debug: &no},
		{name: "dev all interfaces, debug off by the user", cmd: "dev", host: "0.0.0.0", env: []string{"FASTAPI_GO_DEBUG=0"}},
		{name: "dev all interfaces, debug on", cmd: "dev", host: "0.0.0.0", debug: &yes, warn: true},
		{name: "run all interfaces", cmd: "run", host: "0.0.0.0"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			plan := &servePlan{host: tc.host, debug: tc.debug}
			env := serveEnv(tc.cmd, plan, tc.env)
			w := serveWarnings(tc.cmd, plan, env)
			if (len(w) > 0) != tc.warn {
				t.Fatalf("warnings = %q, want a warning: %v", w, tc.warn)
			}
			if tc.warn && !strings.Contains(w[0], "debug pages are exposed on a non-loopback address") {
				t.Errorf("warning = %q", w[0])
			}
		})
	}
}

func TestValidModulePath(t *testing.T) {
	for _, ok := range []string{"myapp", "my-app", "example.com/acme/my-app", "github.com/a/b.c", "a/b_c/d~e", "example.com/acme/app/v2"} {
		if err := validModulePath(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "-x", "-example.com/x", "a b", " a", "a ", "a\tb", "a\nreplace evil => ./x", "a\r\nb", "a\x00b",
		"a//b", "/a", "a/", "a/../b", "..", "a/..", "../a", ".a", "a/.b", "a.", "a./b", "a\"b", "a\\b", "a{b", "a;b", "a#b",
		"é", "a/é", "a\u202eb", "a:b", "a?b", "a*b", "a'b", "a`b", "a$b", "a+b",
	} {
		if err := validModulePath(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestValidVersion(t *testing.T) {
	for _, ok := range []string{"latest", "v0.1.0", "v1.2.3", "v10.20.30", "v1.2.3-rc.1", "v1.2.3-beta", "v0.0.0-20060102150405-abcdefabcdef", "v1.2.4-0.20060102150405-abcdefabcdef", "v1.2.3-pre.0.20060102150405-abcdefabcdef", "v1.2.3+incompatible"} {
		if err := validVersion(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "1.2.3", "v1", "v1.2", "v1.2.3.4", "v1.2.3\nreplace x => y", "v1.2.3 ", " v1.2.3", "v1.2.3-", "master", "v1.2.3-a b", "v01.2.3", "v1.2.3;x", "latest\n", "Latest", "v1.2.3\"", "v1.2.3-é"} {
		if err := validVersion(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

// proto -o writes inside the directory and nowhere else: not through "..", not to an
// absolute path, not through a symbolic link that points out (docs/design/cli.md section 4.3).
func TestWriteProtoFilesStaysInside(t *testing.T) {
	var errOut bytes.Buffer
	st := streams{stdout: &bytes.Buffer{}, stderr: &errOut}
	outside := t.TempDir()
	write := func(out string, files ...protoFile) error { return writeProtoFiles(st, out, files) }

	t.Run("normal", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "gen")
		if err := write(out, protoFile{"items/v1/items.proto", "syntax"}); err != nil {
			t.Fatal(err)
		}
		if b, err := os.ReadFile(filepath.Join(out, "items", "v1", "items.proto")); err != nil || string(b) != "syntax" {
			t.Errorf("file = %q, %v", b, err)
		}
	})
	for _, p := range []string{"../x.proto", "a/../../x.proto", "/abs/x.proto", ""} {
		t.Run("path "+p, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "gen")
			if err := write(out, protoFile{p, "x"}); err == nil {
				t.Error("accepted")
			}
		})
	}
	t.Run("absolute path into the outside", func(t *testing.T) {
		out := t.TempDir()
		target := filepath.Join(outside, "abs.proto")
		if err := write(out, protoFile{target, "x"}); err == nil {
			t.Error("accepted")
		}
		if _, err := os.Stat(target); err == nil {
			t.Error("the file was written")
		}
	})
	if runtime.GOOS == "windows" {
		return
	}
	t.Run("directory symlink", func(t *testing.T) {
		out := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(out, "link")); err != nil {
			t.Skip(err)
		}
		if err := write(out, protoFile{"link/x.proto", "x"}); err == nil {
			t.Error("accepted")
		}
		if _, err := os.Stat(filepath.Join(outside, "x.proto")); err == nil {
			t.Error("the file was written through the link")
		}
	})
	t.Run("file symlink", func(t *testing.T) {
		out := t.TempDir()
		target := filepath.Join(outside, "victim.proto")
		if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(out, "a.proto")); err != nil {
			t.Skip(err)
		}
		if err := write(out, protoFile{"a.proto", "overwritten"}); err == nil {
			t.Error("accepted")
		}
		if b, _ := os.ReadFile(target); string(b) != "keep" {
			t.Errorf("the target of the link was overwritten: %q", b)
		}
	})
	t.Run("the output directory is itself a link", func(t *testing.T) {
		// What the user asked for: a link as the output directory is the user's own choice.
		target := t.TempDir()
		link := filepath.Join(t.TempDir(), "gen")
		if err := os.Symlink(target, link); err != nil {
			t.Skip(err)
		}
		if err := write(link, protoFile{"a/x.proto", "ok"}); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(filepath.Join(target, "a", "x.proto")); string(b) != "ok" {
			t.Errorf("file = %q", b)
		}
	})
	t.Run("a link that stays inside", func(t *testing.T) {
		out := t.TempDir()
		if err := os.Mkdir(filepath.Join(out, "real"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("real", filepath.Join(out, "alias")); err != nil {
			t.Skip(err)
		}
		if err := write(out, protoFile{"alias/x.proto", "ok"}); err != nil {
			t.Fatal(err)
		}
	})
}

// A Ctrl+C that arrives while an export is running ends it as an interruption, with the
// exit code 130, and says so; it does not print "context canceled".
func TestExportInterrupted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out, errOut bytes.Buffer
	code := runOpenAPI(ctx, streams{&out, &errOut}, []string{})
	if code != 130 {
		t.Errorf("code = %d, want 130\n%s", code, errOut.String())
	}
	if strings.Contains(errOut.String(), "context canceled") || !strings.Contains(strings.ToLower(errOut.String()), "interrupted") {
		t.Errorf("stderr = %q", errOut.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestVetInstallHint(t *testing.T) {
	h := vetInstallHint()
	if !strings.Contains(h, "go install github.com/shibuiwilliam/fastapi-go/cmd/fastapi-go-vet@") {
		t.Errorf("hint = %q", h)
	}
	if strings.Contains(h, "@latest") && !strings.Contains(h, "#") {
		t.Errorf("an unpinned @latest without a comment: %q", h)
	}
}
