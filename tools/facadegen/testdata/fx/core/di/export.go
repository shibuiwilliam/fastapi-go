package di

// SpecOf returns the internals of d for the framework's own packages. It is
// not part of the public API.
//
//fastapi:internal
func SpecOf(d Dependency) int { return d.spec }

// Internal consts live in a block that is marked as a whole.
//
//fastapi:internal
const (
	// InternalA is internal.
	InternalA Scope = 7
	InternalB Scope = 8
)
