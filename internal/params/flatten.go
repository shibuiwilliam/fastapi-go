package params

// FlattenErrors appends to dst the leaves of err: an error that has
// Unwrap() []error (errors.Join, the framework's BuildError) is replaced by its
// parts, recursively, and any other error is kept whole. A nil err adds nothing.
//
// It is the framework's one place that flattens a joined definition error, used
// by package core and the dependency-graph compiler (layout T5). It is for use
// inside the framework and is not part of the public API.
func FlattenErrors(dst []error, err error) []error {
	switch e := err.(type) {
	case nil:
		return dst
	case interface{ Unwrap() []error }:
		for _, sub := range e.Unwrap() {
			dst = FlattenErrors(dst, sub)
		}
		return dst
	}
	return append(dst, err)
}
