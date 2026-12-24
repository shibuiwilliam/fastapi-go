package uvicorn

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type exportHandler struct {
	got  string
	err  error
	body string
}

func (e *exportHandler) ServeHTTP(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "hello") }

func (e *exportHandler) Export(spec string, w io.Writer) error {
	e.got = spec
	if e.err != nil {
		return e.err
	}
	_, err := io.WriteString(w, e.body)
	return err
}

// The hidden flag --fastapi-go-export makes Main write the export and exit, without
// serving and without looking at the other flags (docs/design/cli.md section 4).
func TestMainExport(t *testing.T) {
	t.Setenv(exportMarkerEnv, "1")
	for _, args := range [][]string{
		{"--fastapi-go-export=openapi"},
		{"--fastapi-go-export", "openapi"},
		{"--port", "notanumber", "--fastapi-go-export=openapi"},
	} {
		h := &exportHandler{body: `{"openapi":"3.1.0"}`}
		var out, errOut bytes.Buffer
		if code := runMain(h, args, &out, &errOut); code != 0 {
			t.Errorf("%v: code = %d, stderr = %q", args, code, errOut.String())
		}
		if h.got != "openapi" || out.String() != `{"openapi":"3.1.0"}` || errOut.Len() != 0 {
			t.Errorf("%v: spec = %q, stdout = %q, stderr = %q", args, h.got, out.String(), errOut.String())
		}
	}
}

func TestMainExportFailures(t *testing.T) {
	t.Setenv(exportMarkerEnv, "1")
	t.Run("export error", func(t *testing.T) {
		h := &exportHandler{err: errors.New("boom")}
		var out, errOut bytes.Buffer
		if code := runMain(h, []string{"--fastapi-go-export=sdl"}, &out, &errOut); code != 1 {
			t.Errorf("code = %d", code)
		}
		if !strings.Contains(errOut.String(), "boom") || out.Len() != 0 {
			t.Errorf("stdout = %q, stderr = %q", out.String(), errOut.String())
		}
	})
	t.Run("handler without export", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := runMain(plainHandler(), []string{"--fastapi-go-export=openapi"}, &out, &errOut); code != 1 {
			t.Errorf("code = %d", code)
		}
		if !strings.Contains(errOut.String(), "export") {
			t.Errorf("stderr = %q", errOut.String())
		}
	})
	t.Run("missing value", func(t *testing.T) {
		var out, errOut bytes.Buffer
		if code := runMain(&exportHandler{}, []string{"--fastapi-go-export"}, &out, &errOut); code != 2 {
			t.Errorf("code = %d, stderr = %q", code, errOut.String())
		}
	})
}

// The flag is hidden: not in --help, not an option of ParseFlags.
func TestExportFlagIsHidden(t *testing.T) {
	if strings.Contains(helpText("x"), "fastapi-go-export") {
		t.Error("--help lists the hidden flag")
	}
	if _, err := ParseFlags([]string{"--fastapi-go-export=openapi"}); err == nil {
		t.Error("ParseFlags accepts the hidden flag")
	}
}

// Without the marker that the fastapi-go CLI sets, the flag is refused: a production binary
// that is started with the flag by anyone who controls its arguments must not write the
// schema (docs/design/cli.md section 4.5).
func TestMainExportNeedsTheMarker(t *testing.T) {
	for _, marker := range []string{"", "0", "true", "yes"} {
		for _, args := range [][]string{
			{"--fastapi-go-export=sdl"},
			{"--fastapi-go-export", "sdl"},
			{"--port", "9", "--fastapi-go-export=openapi"},
			{"--fastapi-go-export"},
		} {
			t.Setenv(exportMarkerEnv, marker)
			h := &exportHandler{body: "SECRET SCHEMA"}
			var out, errOut bytes.Buffer
			code := runMain(h, args, &out, &errOut)
			if code != 2 {
				t.Errorf("marker %q, %v: code = %d, want 2", marker, args, code)
			}
			if out.Len() != 0 || h.got != "" {
				t.Errorf("marker %q, %v: the export ran: stdout = %q, spec = %q", marker, args, out.String(), h.got)
			}
			if !strings.Contains(errOut.String(), "only valid") || !strings.Contains(errOut.String(), "fastapi-go CLI") {
				t.Errorf("marker %q, %v: stderr = %q", marker, args, errOut.String())
			}
		}
	}
}

// The flag after "--" is not the flag.
func TestTakeExportFlagStopsAtDoubleDash(t *testing.T) {
	if _, ok := takeExportFlag([]string{"--", "--fastapi-go-export=sdl"}); ok {
		t.Error("the flag after -- was taken")
	}
}
