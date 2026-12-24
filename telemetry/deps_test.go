package telemetry_test

import (
	"os/exec"
	"strings"
	"testing"
)

// D-092: the core does not depend on OpenTelemetry. Only the telemetry package (and the
// examples that use it) imports go.opentelemetry.io; the packages that the rest of the
// framework is made of must not reach it through any import.
func TestCoreDoesNotDependOnOpenTelemetry(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go tool")
	}
	pkgs := []string{".", "./core/...", "./internal/...", "./schema/...", "./openapi/...", "./security/...",
		"./middleware/...", "./staticfiles/...", "./templating/...", "./fastapitest/...", "./settings/...", "./uvicorn/..."}
	cmd := exec.Command(goTool, append([]string{"list", "-deps", "-f", "{{.ImportPath}}"}, pkgs...)...)
	cmd.Dir = ".."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, p := range strings.Fields(string(out)) {
		if strings.HasPrefix(p, "go.opentelemetry.io/") || strings.HasPrefix(p, "google.golang.org/") {
			t.Errorf("the core depends on %s", p)
		}
	}
}
