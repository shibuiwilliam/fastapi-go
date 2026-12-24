// Package core is the implementation package of the fixture.
package core

import (
	"context"
	"errors"
)

// Server is a server. The second sentence must not appear.
type Server struct {
	// Addr is the listen address, for example ":8000". More text.
	Addr string
	// Port is the port.
	Port   int
	hidden bool
}

// Close stops the server.
func (s *Server) Close() error { return nil }

// Serve serves until ctx ends.
func (s *Server) Serve(ctx context.Context) error { return nil }

func (s *Server) unexported() {}

// Handler handles a request.
type Handler interface {
	// Handle handles r.
	Handle(r string) error
	private()
}

// Opt is an optional value.
type Opt[T any] struct {
	Value T
	Set   bool
}

// Start starts s.
func Start(ctx context.Context, s *Server) error { return nil }

// DefaultPort is the default port.
const DefaultPort = 8000

// ErrClosed is returned by a closed Server.
var ErrClosed = errors.New("closed")
