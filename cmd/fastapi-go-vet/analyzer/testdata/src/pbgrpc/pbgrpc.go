package pbgrpc

import (
	"context"

	"github.com/shibuiwilliam/fastapi-go/grpcx"
)

type Req struct {
	ID   int    `pb:"1"`
	Name string `json:"name"` // want `field Name has no pb tag, but other fields of Req do`
}

type Nested struct {
	Value int `json:"value"` // want `field Value has no pb tag: Nested is used by the gRPC method "Req" \(grpcx.Unary\)`
}

type Reply struct {
	Items []Item          `pb:"1"`
	Inner *Nested         `pb:"2"`
	Count int             `pb:"3"`
	Meta  map[string]Item `pb:"4"`
}

type Item struct {
	Name string `pb:"1"`
}

type Plain struct {
	A int    // want `field A has no pb tag: Plain is used by the gRPC method "Plain"`
	B string `json:"b"` // want `field B has no pb tag: Plain is used by the gRPC method "Plain"`
}

type Empty struct{}

type Ok struct {
	A int `pb:"1"`
}

func f1(ctx context.Context, in Req) (Reply, error) { return Reply{}, nil }
func f2(ctx context.Context, in Plain) (Ok, error)  { return Ok{}, nil }
func f3(ctx context.Context, in Empty) (*Ok, error) { return nil, nil }

func register(s *grpcx.Service) {
	grpcx.Unary(s, "Req", f1)
	grpcx.Unary(s, "Plain", f2)
	grpcx.Unary(s, "Empty", f3)
}
