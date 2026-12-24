// Package grpcx is a stub of the code-first gRPC registration of fastapi-go.
package grpcx

import "context"

type Service struct{}

func NewService(name string) *Service { return &Service{} }

func Unary[In, Out any](s *Service, name string, h func(ctx context.Context, in In) (Out, error)) {}
