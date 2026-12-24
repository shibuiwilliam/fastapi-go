package grpcx_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

// grpcurl runs the grpcurl binary against addr (plain text), and returns what it printed.
func grpcurl(t *testing.T, addr string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// the flags (they start with "-") come before the address, the command after it
	all := []string{"-plaintext", "-connect-timeout", "10"}
	var cmd []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			all = append(all, args[i], args[i+1])
			i++
		} else {
			cmd = append(cmd, args[i])
		}
	}
	all = append(append(all, addr), cmd...)
	out, err := exec.CommandContext(ctx, "grpcurl", all...).CombinedOutput()
	if err != nil {
		t.Fatalf("grpcurl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// The scenario of the task's definition of done: grpcurl lists the services, describes one,
// checks the health and calls a unary method, with no .proto file and no import path, so
// everything comes from the reflection service. The test is skipped without the grpcurl
// binary (go install github.com/fullstorydev/grpcurl/cmd/grpcurl@latest).
func TestGrpcurlScenario(t *testing.T) {
	if _, err := exec.LookPath("grpcurl"); err != nil {
		t.Skip("grpcurl is not installed")
	}
	for _, k := range builtinKinds {
		t.Run(k.name, func(t *testing.T) {
			app, srv := newBuiltinApp(t, grpcx.Reflection(true), grpcx.Health(true))
			grpcx.SetCodeFirstForTest(srv, buildGreeter(t))
			srv.RegisterService(codeFirstServiceDesc(), struct{}{})
			addr := k.dial(t, app).Target()
			addr = strings.TrimPrefix(addr, "passthrough:///")

			list := grpcurl(t, addr, "list")
			for _, want := range []string{"cf.v1.Greeter", "grpc.health.v1.Health", "grpc.reflection.v1.ServerReflection", "grpc.testing.SearchService", "grpc.testing.TestService"} {
				if !strings.Contains(list, want+"\n") {
					t.Errorf("list lacks %s:\n%s", want, list)
				}
			}
			if out := grpcurl(t, addr, "list", "grpc.testing.TestService"); !strings.Contains(out, "grpc.testing.TestService.UnaryCall") {
				t.Errorf("list TestService:\n%s", out)
			}
			if out := grpcurl(t, addr, "describe", "grpc.testing.SearchService"); !strings.Contains(out, "rpc StreamingSearch ( stream .grpc.testing.SearchRequest ) returns ( stream .grpc.testing.SearchResponse );") {
				t.Errorf("describe SearchService:\n%s", out)
			}
			// the code-first service: described from the App's own descriptors
			if out := grpcurl(t, addr, "describe", "cf.v1.Greeter"); !strings.Contains(out, "rpc Greet ( .cf.v1.GreetRequest ) returns ( .cf.v1.greetOut );") ||
				!strings.Contains(out, "rpc Watch ( .cf.v1.WatchRequest ) returns ( stream .cf.v1.greetOut );") {
				t.Errorf("describe cf.v1.Greeter:\n%s", out)
			}
			if out := grpcurl(t, addr, "describe", "grpc.testing.SearchResponse.Result"); !strings.Contains(out, "string title = 2;") {
				t.Errorf("describe nested message:\n%s", out)
			}
			if out := grpcurl(t, addr, "grpc.health.v1.Health/Check"); !strings.Contains(out, `"status": "SERVING"`) {
				t.Errorf("health:\n%s", out)
			}
			if out := grpcurl(t, addr, "-d", `{"service":"grpc.testing.TestService"}`, "grpc.health.v1.Health/Check"); !strings.Contains(out, `"status": "SERVING"`) {
				t.Errorf("health of a service:\n%s", out)
			}
			if out := grpcurl(t, addr, "-d", `{"response_size": 4}`, "grpc.testing.TestService/UnaryCall"); !strings.Contains(out, `"payload"`) || !strings.Contains(out, `"body": "AAAAAA=="`) {
				t.Errorf("unary call:\n%s", out)
			}
			if out := grpcurl(t, addr, "grpc.testing.TestService/EmptyCall"); strings.TrimSpace(out) != "{}" {
				t.Errorf("EmptyCall = %q", out)
			}
		})
	}
}

// requireGrpcurl skips the test without the grpcurl binary.
func requireGrpcurl(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("grpcurl"); err != nil {
		t.Skip("grpcurl is not installed")
	}
}
