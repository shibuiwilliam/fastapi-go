package core

import "context"

// Opt is an optional value (a value that may be absent).
type Opt[T any] struct {
	// V is the value when Set is true.
	V   T
	Set bool
}

// Some returns an Opt holding v.
func Some[T any](v T) Opt[T] { return Opt[T]{V: v, Set: true} }

// Get returns the value and whether it is set.
func (o Opt[T]) Get() (T, bool) { return o.V, o.Set }

// Number is a constraint listing the numeric types.
type Number interface {
	~int | ~int64 | ~float64
}

// Stat sums numbers; its type parameter uses a package-level constraint.
type Stat[T Number] struct{ Sum T }

// Pair has two type parameters with different constraints.
type Pair[K comparable, V any] struct {
	Key K
	Val V
}

// Convert has a constraint that refers to another type parameter.
func Convert[S ~[]E, E any](in S) []E { return in }

// Constrained is a generic type that is an alias of another type.
type Constrained[T Number] = Stat[T]

// HTTPConnection is the connection a security scheme reads (a sealed-free interface).
type HTTPConnection interface {
	// Header returns a request header.
	Header(name string) string
}

// SecurityScheme authenticates a request and yields a T.
type SecurityScheme[T any] interface {
	// Authenticate reads the connection.
	Authenticate(ctx context.Context, c HTTPConnection) (T, error)
}

// ProvideSecurity registers a security scheme; T is inferred from s.
func ProvideSecurity[T any](app *App, s SecurityScheme[T]) {}
