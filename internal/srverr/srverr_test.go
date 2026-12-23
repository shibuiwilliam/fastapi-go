package srverr

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestReportWithoutReporter(t *testing.T) {
	t.Parallel()
	if Report(context.Background(), errors.New("x")) {
		t.Fatal("Report must return false when no reporter is installed")
	}
}

func TestReportCallsReporter(t *testing.T) {
	t.Parallel()
	var got error
	ctx := WithReporter(context.Background(), func(err error) { got = err })
	want := errors.New("boom")
	if !Report(ctx, want) {
		t.Fatal("Report must return true when a reporter is installed")
	}
	if got != want {
		t.Fatalf("reporter got %v, want %v", got, want)
	}
}

func TestInnermostReporterWins(t *testing.T) {
	t.Parallel()
	var outer, inner int
	ctx := WithReporter(context.Background(), func(error) { outer++ })
	ctx = WithReporter(ctx, func(error) { inner++ })
	Report(ctx, errors.New("x"))
	if outer != 0 || inner != 1 {
		t.Fatalf("outer=%d inner=%d, want 0 and 1", outer, inner)
	}
}

func TestPanicError(t *testing.T) {
	t.Parallel()
	cause := errors.New("cause")
	tests := []struct {
		name      string
		value     any
		wantMsg   string
		wantCause bool
	}{
		{"error value", cause, "panic: cause", true},
		{"string value", "boom", "panic: boom", false},
		{"int value", 42, "panic: 42", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			e := &PanicError{Value: tc.value, Stack: []byte("stack")}
			if e.Error() != tc.wantMsg {
				t.Fatalf("Error() = %q, want %q", e.Error(), tc.wantMsg)
			}
			if got := errors.Is(e, cause); got != tc.wantCause {
				t.Fatalf("errors.Is(cause) = %v, want %v", got, tc.wantCause)
			}
		})
	}
}

func TestNewPanicErrorCapturesStack(t *testing.T) {
	t.Parallel()
	e := NewPanicError("boom")
	if !strings.Contains(string(e.Stack), "srverr_test.go") {
		t.Fatalf("stack does not mention the test file:\n%s", e.Stack)
	}
}
