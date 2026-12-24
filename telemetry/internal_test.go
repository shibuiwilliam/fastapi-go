package telemetry

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"go.opentelemetry.io/otel"
	logglobal "go.opentelemetry.io/otel/log/global"
	lognoop "go.opentelemetry.io/otel/log/noop"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// The defaults of the global providers must be "not configured", the way FastAPI's
// _unconfigured sees the proxy providers of the Python API, and the providers that an
// application sets must not be. These read the globals and set nothing, so they can run
// beside the other tests; the tests that set the globals do not run in parallel.
func TestGlobalDefaultsAreUnconfigured(t *testing.T) {
	if !unconfigured(otel.GetTracerProvider()) {
		t.Errorf("the default tracer provider %T is configured", otel.GetTracerProvider())
	}
	if !unconfigured(otel.GetMeterProvider()) {
		t.Errorf("the default meter provider %T is configured", otel.GetMeterProvider())
	}
	if !unconfigured(logglobal.GetLoggerProvider()) {
		t.Errorf("the default logger provider %T is configured", logglobal.GetLoggerProvider())
	}
}

func TestUnconfiguredProviders(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		p    any
		want bool
	}{
		{"noop tracer", tracenoop.NewTracerProvider(), true},
		{"noop meter", metricnoop.NewMeterProvider(), true},
		{"noop logger", lognoop.NewLoggerProvider(), true},
		{"sdk tracer", sdktrace.NewTracerProvider(), false},
		{"sdk meter", sdkmetric.NewMeterProvider(), false},
		{"sdk logger", sdklog.NewLoggerProvider(), false},
		{"nil", nil, true},
	} {
		if got := unconfigured(tc.p); got != tc.want {
			t.Errorf("%s: unconfigured = %v", tc.name, got)
		}
	}
}

func TestRedactQuery(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want string }{
		{"", ""},
		{"q=x", "q=x"},
		{"q=x&sig=abc", "q=x&sig=REDACTED"},
		{"X-Amz-Signature=a&X-Amz-Credential=b&X-Amz-Security-Token=c&X-Goog-Signature=d&sig=e", "X-Amz-Signature=REDACTED&X-Amz-Credential=REDACTED&X-Amz-Security-Token=REDACTED&X-Goog-Signature=REDACTED&sig=REDACTED"},
		{"blank=&flag", "blank=&flag="},
		{"a=1&a=2", "a=1&a=2"},
		{"q=a%20b+c", "q=a+b+c"},
		{"SIG=abc", "SIG=abc"}, // the names are case sensitive, as in FastAPI
		{"a=%zz", "a=%25zz"},
	} {
		if got := redactQuery(tc.in); got != tc.want {
			t.Errorf("redactQuery(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

type myError struct{}

func (*myError) Error() string { return "mine" }

func TestErrorType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		want string
	}{
		{errors.New("x"), "errors.errorString"},
		{&myError{}, "github.com/shibuiwilliam/fastapi-go/telemetry.myError"},
		{fmt.Errorf("w: %w", fs.ErrNotExist), "fmt.wrapError"},
		{&fs.PathError{}, "io/fs.PathError"},
	} {
		if got := errorType(tc.err); got != tc.want {
			t.Errorf("errorType(%T) = %q, want %q", tc.err, got, tc.want)
		}
	}
}

// A parser of the query string of a request: whatever it is given, it must not fail, and
// a sensitive value must never get through.
func FuzzRedactQuery(f *testing.F) {
	for _, s := range []string{"", "a=1", "sig=abc&b=2", "x-amz-signature=a", "X-Amz-Signature=%zz", "&&=&", "sig=a=b&sig", "%73ig=secret", "sig=%00", "a=b%"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		got := redactQuery(raw)
		for part := range strings.SplitSeq(got, "&") {
			name, value, _ := strings.Cut(part, "=")
			if _, ok := sensitiveQueryParameters[unescapeQuery(name)]; ok && value != "REDACTED" {
				t.Fatalf("redactQuery(%q) = %q: %s is not redacted", raw, got, name)
			}
		}
		// Redacting again changes nothing.
		if again := redactQuery(got); again != got {
			t.Fatalf("redactQuery(%q) = %q, and again %q", raw, got, again)
		}
	})
}
