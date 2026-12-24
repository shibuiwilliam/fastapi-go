package uvicorn

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

// exportFlag is the hidden flag that "fastapi-go openapi|proto|sdl" starts the program
// with (docs/design/cli.md section 4). It is not an option of the table: it is not in
// --help and ParseFlags does not accept it. FastAPI has no counterpart.
const exportFlag = "--fastapi-go-export"

// exportMarkerEnv is the environment variable that "fastapi-go openapi|proto|sdl" sets (to
// "1") for the program it starts. The hidden flag is answered only when it is set (the CLI
// does the same: cmd/fastapi-go). Without it, a program that is started with the flag by
// whoever controls its arguments (a container's command, an entrypoint, a supervisor's
// template) would write the OpenAPI document, the .proto files and the GraphQL schema,
// which Introspection(false) and the absence of the documentation routes keep away from a
// client. It is not a secret: whoever controls the environment too can still export.
const exportMarkerEnv = "FASTAPI_GO_EXPORT"

// Exporter is a handler that can write exports of itself: *fastapi.App (App.Export).
type Exporter interface {
	Export(spec string, w io.Writer) error
}

// takeExportFlag finds the hidden flag in args. found is false when it is not there; value
// is "" when it has none.
func takeExportFlag(args []string) (value string, found bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return "", false
		}
		if v, ok := strings.CutPrefix(a, exportFlag+"="); ok {
			return v, true
		}
		if a == exportFlag {
			if i+1 < len(args) {
				return args[i+1], true
			}
			return "", true
		}
	}
	return "", false
}

// runExport answers the hidden flag: it writes the export of h to stdout and returns the
// exit code (0, 1 for a failure, 2 for a usage error or when the marker exportMarkerEnv is
// not set: nothing is written then). The program does not serve.
func runExport(h http.Handler, spec string, stdout, stderr io.Writer) int {
	if os.Getenv(exportMarkerEnv) != "1" {
		fmt.Fprintf(stderr, "Error: the option '%s' is only valid when the program is started by the fastapi-go CLI (fastapi-go openapi, proto or sdl); it is not available here.\n", exportFlag)
		return 2
	}
	if spec == "" {
		fmt.Fprintf(stderr, "Error: Option '%s' requires an argument.\n", exportFlag)
		return 2
	}
	ex, ok := h.(Exporter)
	if !ok {
		fmt.Fprintf(stderr, "Error: the handler (%T) cannot export %q: pass a *fastapi.App to uvicorn.Main.\n", h, spec)
		return 1
	}
	if err := ex.Export(spec, stdout); err != nil {
		fmt.Fprintf(stderr, "Error: %v\n", err)
		return 1
	}
	return 0
}
