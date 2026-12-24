package fx

import (
	"context"

	"example.com/fx/core"
)

// Server is a server (Go: core.Server). It has fields and methods that the
// reference lists under the type.
type Server = core.Server

// Handler handles a request (e.g. a GET).
type Handler = core.Handler

// Opt is an optional value, e.g. a patch field.
type Opt[T any] = core.Opt[T]

// Start starts s. It blocks until ctx ends.
func Start(ctx context.Context, s *Server) error { return core.Start(ctx, s) }

// DefaultPort is the port that a Server listens on without a Port option.
const DefaultPort = core.DefaultPort

// ErrClosed is returned by a closed Server.
var ErrClosed = core.ErrClosed
