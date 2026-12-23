package core

import "errors"

// BuildError collects the definition errors found by [App.Build].
type BuildError struct {
	// Problems holds one message per problem.
	Problems []string
}

// Error implements error.
func (e *BuildError) Error() string { return "build failed" }

// ErrClosed is returned after shutdown.
var ErrClosed = errors.New("closed")

// Sentinel errors of the fixture.
var (
	// ErrFirst is the first sentinel.
	ErrFirst = errors.New("first")
	// ErrSecond is the second sentinel.
	ErrSecond  = errors.New("second")
	errPrivate = errors.New("private")
)
