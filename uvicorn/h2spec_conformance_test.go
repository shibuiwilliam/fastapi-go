//go:build conformance

package uvicorn

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// h2spec runs summerwind/h2spec (https://github.com/summerwind/h2spec, run in
// docker) against uvicorn.Run, in cleartext HTTP/2 (prior knowledge, --http2)
// and over TLS (ALPN h2, a self-signed CA). Run it with
//
//	go test -tags conformance -run TestH2Spec -v -timeout 20m ./uvicorn/
//
// or scripts/h2spec.sh. It needs docker; without it the tests skip.
//
// h2specKnownFailures maps the title of an h2spec case that is known to fail to
// the reason (docs/conformance.md). All of them also fail against a bare
// net/http server (Go 1.26, http.Protocols with HTTP/2), that is, they come from
// the standard library and not from uvicorn/. Any other failure fails the test.
var h2specKnownFailures = map[string]string{
	"Sends invalid connection preface": "h2c only: net/http reads a cleartext connection that does not start with " +
		"the HTTP/2 preface as HTTP/1 and closes it, without a GOAWAY",
	"Sends a large size HEADERS frame that exceeds the SETTINGS_MAX_FRAME_SIZE": "the server advertises " +
		"SETTINGS_MAX_FRAME_SIZE 1 MiB (http2MaxReadFrameSize, net/http's default) and h2spec assumes 16 KiB",
	"Sends multiple values of SETTINGS_INITIAL_WINDOW_SIZE": "net/http closes the connection instead of " +
		"applying the values in order",
	"Sends a HEADERS frame that contains the connection-specific header field": "net/http serves the request " +
		"instead of answering PROTOCOL_ERROR",
	`Sends a HEADERS frame that contains the TE header field with any value other than "trailers"`: "net/http serves the " +
		"request instead of answering PROTOCOL_ERROR",
}

var h2specSummary = regexp.MustCompile(`(\d+) tests, (\d+) passed, (\d+) skipped, (\d+) failed`)

func dockerAvailable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skip("docker is not installed")
	}
	if out, err := exec.Command("docker", "info", "--format", "{{.ServerVersion}}").CombinedOutput(); err != nil {
		t.Skipf("docker is not running: %v\n%s", err, out)
	}
}

// h2specHost is how a container reaches the host: host.docker.internal on
// Docker Desktop, or the docker0 gateway on Linux (--add-host adds the name).
const h2specHost = "host.docker.internal"

func TestH2Spec(t *testing.T) {
	dockerAvailable(t)
	for _, m := range []mode{allModes[1], allModes[3]} {
		t.Run(m.name, func(t *testing.T) {
			ln, err := net.Listen("tcp", "0.0.0.0:0")
			if err != nil {
				t.Fatal(err)
			}
			_, port, _ := net.SplitHostPort(ln.Addr().String())
			logs := &syncBuf{}
			sigs := make(chan os.Signal, 4)
			cfg := Config{HTTP2: true, Listener: ln, LogWriter: logs, AccessLogWriter: io.Discard, Signals: sigs}
			if m.tls {
				pki := newTestPKI(t)
				cfg.SSLCertfile, cfg.SSLKeyfile = pki.CertFile, pki.KeyFile
			}
			done := make(chan error, 1)
			h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				fmt.Fprint(w, "hello")
			})
			go func() { done <- Run(h, cfg) }()
			logs.waitFor(t, "Uvicorn running on")
			t.Cleanup(func() {
				sigs <- os.Interrupt
				select {
				case <-done:
				case <-time.After(10 * time.Second):
					sigs <- os.Interrupt
				}
			})

			args := []string{"run", "--rm", "--add-host=" + h2specHost + ":host-gateway",
				"summerwind/h2spec", "-h", h2specHost, "-p", port, "-o", "5"}
			if m.tls {
				args = append(args, "-t", "-k")
			}
			out, err := exec.Command("docker", args...).CombinedOutput()
			text := string(out)
			if path := os.Getenv("H2SPEC_OUT"); path != "" {
				os.WriteFile(path+"."+m.name+".txt", out, 0o644)
			}
			sm := h2specSummary.FindStringSubmatch(text)
			if sm == nil {
				t.Fatalf("h2spec printed no summary (err=%v):\n%s", err, text)
			}
			total, _ := strconv.Atoi(sm[1])
			passed, _ := strconv.Atoi(sm[2])
			skipped, _ := strconv.Atoi(sm[3])
			failed, _ := strconv.Atoi(sm[4])
			t.Logf("%s: %d tests, %d passed, %d skipped, %d failed", m.name, total, passed, skipped, failed)

			// The "Failures:" block repeats every failed case once as "× N: title".
			unexpected := 0
			if i := strings.Index(text, "Failures:"); i >= 0 {
				for _, line := range strings.Split(text[i:], "\n") {
					if title := h2specFailureTitle(line); title != "" {
						if why, known := h2specKnownFailures[title]; known {
							t.Logf("known failure %q: %s", title, why)
						} else {
							unexpected++
							t.Errorf("unexpected h2spec failure: %s", title)
						}
					}
				}
			}
			if failed > 0 && unexpected == 0 {
				t.Logf("%d failures, all known", failed)
			}
			if total < 100 {
				t.Errorf("only %d tests ran", total)
			}
		})
	}
}

var h2specFailureRE = regexp.MustCompile(`^\s*× \d+: (.+)$`)

// h2specFailureTitle returns the title of a "× N: title" line, or "".
func h2specFailureTitle(line string) string {
	if m := h2specFailureRE.FindStringSubmatch(line); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}
