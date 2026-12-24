package grpcx

import (
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/core"
)

// This is the only file of grpcx that imports package core (the extension bridge of
// docs/design/layout.md §2.4; depguard and core/ext_boundary_test.go enforce it).

// protocol is what the App sees of the Server: an ExtProtocol that the App asks, in front of its
// middleware, whether a request is gRPC. The Server itself does not implement the interface, so
// that its methods stay the public API.
type protocol struct{ srv *Server }

var _ core.ExtProtocol = (*protocol)(nil)

func (p *protocol) MatchRequest(r *http.Request) bool { return p.srv.match(r) }

func (p *protocol) ServeHTTP(w http.ResponseWriter, r *http.Request) { p.srv.serveHTTP(w, r) }

func (p *protocol) BuildProtocol(*fastapi.App) error { return p.srv.build() }

func (p *protocol) RequiresHTTP2() bool { return p.srv.cfg.samePort }

// attach returns the Server of app, or attaches the one that mk makes. mine reports whether
// it is the one from mk.
func attach(app *fastapi.App, mk func() *Server) (srv *Server, mine bool) {
	var made *Server
	p := core.UseExtProtocol(app, func() *protocol {
		made = mk()
		return &protocol{srv: made}
	})
	return p.srv, p.srv == made
}
