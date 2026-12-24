package grpcx

import "github.com/shibuiwilliam/fastapi-go/grpcx/internal/protogen"

// InstallBuiltinsForTest runs the installation that Of does for its options (reflection,
// health, ProtoURL). It is idempotent, so a test can call it whether or not Of already did.
func InstallBuiltinsForTest(s *Server) { s.installBuiltins() }

// BuiltinsInstalled reports whether the services of the options are installed already (when
// no test has called InstallBuiltinsForTest, whether Of did it).
func BuiltinsInstalled(s *Server) bool { return s.cfg.ext.isInstalled() }

// SetCodeFirstForTest gives the Server the files that the code-first mode generates (the
// compile step of P11-05 does it with the result of protogen.Build).
func SetCodeFirstForTest(s *Server, res *protogen.Result) { s.cfg.ext.setCodeFirst(res) }
