package graphql

// Tests of the executor (P10-04). They run real registrations through
// Schema.engine and compare the exact JSON of the response.
//
// The expectations are ported from graphql-js v16, src/execution/__tests__/
// (behaviour, not code), as docs/design/graphql.md 8.10.2 item 7 asks:
//
//   executor-test    exec_basic_test.go     fields, aliases, arguments, fragments,
//                                          merging, operation selection, __typename,
//                                          errors with path and locations
//   nonnull-test     exec_nonnull_test.go   null propagation, Non-Null lists, error order
//   lists-test       exec_nonnull_test.go   lists of nullable and Non-Null items, errors
//   abstract-test,   exec_abstract_test.go  interfaces, unions, unknown runtime types
//   union-interface-test
//   directives-test  exec_basic_test.go     @skip, @include on fields and fragments
//   variables-test   exec_variables_test.go coercion of scalars, enums, lists, input
//                                          objects; defaults; the error wording
//   mutations-test   exec_parallel_test.go  serial execution, stop at a Non-Null failure
//
// Not ported: tests of graphql-js internals that have no counterpart here (async
// iterables, promises, custom field resolvers by name, rootValue, the `sync`
// execution entry point, @defer / @stream, oneOf input objects).

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// engineOf builds the engine of s. mod changes the config.
func engineOf(t testing.TB, s *Schema, mod ...func(*exec.Config)) *exec.Engine {
	t.Helper()
	cfg := exec.Config{}
	for _, m := range mod {
		m(&cfg)
	}
	e, err := s.engine(cfg)
	if err != nil {
		t.Fatalf("engine: %v", err)
	}
	return e
}

// vars parses a JSON object of variables the way the transport does.
func vars(t testing.TB, js string) any {
	t.Helper()
	if js == "" {
		return nil
	}
	v, err := jsonx.ParseOrdered([]byte(js))
	if err != nil {
		t.Fatalf("variables %q: %v", js, err)
	}
	return v
}

// quiet is a context whose server errors go to a collector, not to the log.
func quiet() (context.Context, *reported) {
	r := &reported{}
	return srverr.WithReporter(context.Background(), func(err error) { r.add(err) }), r
}

type reported struct {
	mu   sync.Mutex
	errs []error
}

func (r *reported) add(err error) {
	r.mu.Lock()
	r.errs = append(r.errs, err)
	r.mu.Unlock()
}

func (r *reported) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.errs)
}

// run executes query and returns the response JSON.
func run(t testing.TB, e *exec.Engine, query, variables string) string {
	t.Helper()
	ctx, _ := quiet()
	return runCtx(ctx, t, e, exec.Request{Query: query, Variables: vars(t, variables)})
}

func runOp(t testing.TB, e *exec.Engine, query, op, variables string) string {
	t.Helper()
	ctx, _ := quiet()
	return runCtx(ctx, t, e, exec.Request{Query: query, OperationName: op, Variables: vars(t, variables)})
}

func runCtx(ctx context.Context, t testing.TB, e *exec.Engine, req exec.Request) string {
	t.Helper()
	return string(e.Execute(ctx, req).JSON())
}

type execCase struct {
	name, query, vars, want string
}

func checkCases(t *testing.T, e *exec.Engine, cases []execCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := run(t, e, c.query, c.vars); got != c.want {
				t.Errorf("query %s\nvars  %s\n got  %s\n want %s", c.query, c.vars, got, c.want)
			}
		})
	}
}

// execGoroutines lists the goroutines that are inside the executor.
func execGoroutines() string {
	buf := make([]byte, 1<<20)
	buf = buf[:runtime.Stack(buf, true)]
	var out []string
	for _, g := range strings.Split(string(buf), "\n\n") {
		if strings.Contains(g, "graphql/internal/exec.") && !strings.Contains(g, "testing.tRunner") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// leakCheck fails the test when a goroutine of the executor is alive after the test.
func leakCheck(t testing.TB) {
	t.Helper()
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		var leaked string
		for {
			leaked = execGoroutines()
			if leaked == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if leaked != "" {
			t.Errorf("leaked executor goroutines:\n%s", leaked)
		}
	})
}
