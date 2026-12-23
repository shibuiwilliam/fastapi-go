package exceptions

import (
	"errors"
	"testing"
)

func TestBuildError(t *testing.T) {
	t.Parallel()
	errA := errors.New("a")
	errB := errors.New("line one\nline two")
	be := &BuildError{Errs: []error{errA, errB}}
	want := "Build failed with 2 error(s):\n  - a\n  - line one\n    line two"
	if got := be.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	var err error = be
	if !errors.Is(err, errA) || !errors.Is(err, errB) {
		t.Error("errors.Is does not look into the collected errors")
	}
	var scope *DependencyScopeError
	wrapped := &BuildError{Errs: []error{&DependencyScopeError{Message: "bad scope"}}}
	if !errors.As(wrapped, &scope) || scope.Error() != "bad scope" {
		t.Errorf("errors.As = %v", scope)
	}
}

func TestConstructors(t *testing.T) {
	t.Parallel()
	if e := NewHTTPException(404, "x"); e.StatusCode != 404 || e.Detail != "x" || e.Headers != nil {
		t.Errorf("NewHTTPException = %+v", e)
	}
	if e := NewWebSocketException(1008, "why"); e.Code != 1008 || e.Reason != "why" {
		t.Errorf("NewWebSocketException = %+v", e)
	}
}
