package grpcx

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
)

// DecodeStatusForTest is the status of a request message that could not be decoded.
func DecodeStatusForTest(err error) error { return decodeStatus(err) }

// StatusErrorForTest is the mapping of the error of a code-first method.
func StatusErrorForTest(err error) error { return (&Server{}).statusError(context.Background(), err) }

// LimitsForTest is the decoding limits that the server gives the plans of its methods.
func LimitsForTest(s *Server) wire.Limits { return s.limits() }
