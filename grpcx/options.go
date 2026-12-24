package grpcx

import (
	"log/slog"
	"math"
	"strings"

	"google.golang.org/grpc"
)

// Defaults of the message size limits: the same as grpc-go's server.
const (
	defaultMaxRecvMsgSize = 4 << 20
	defaultMaxSendMsgSize = math.MaxInt32
)

// serverConfig is what the ServerOptions of Of set.
type serverConfig struct {
	samePort bool
	maxRecv  int
	maxSend  int

	reflection bool
	health     bool
	protoURL   string

	// The interceptors of UnaryInterceptors and StreamInterceptors, outermost first.
	unaryInts  []grpc.UnaryServerInterceptor
	streamInts []grpc.StreamServerInterceptor

	// logger writes the record of every call (nil: none).
	logger *slog.Logger

	// ext is the state that the services of builtins.go share with the Server (a pointer, so
	// that the Server's copy of the config sees what they record).
	ext *serverExt
}

func defaultServerConfig() serverConfig {
	return serverConfig{samePort: true, maxRecv: defaultMaxRecvMsgSize, maxSend: defaultMaxSendMsgSize, ext: &serverExt{}}
}

// ServerOption configures the Server of an App (the options of Of). It is a closed set: the
// options of this package are the only implementations.
type ServerOption interface{ applyServer(*serverConfig) }

type serverOption func(*serverConfig)

func (f serverOption) applyServer(c *serverConfig) { f(c) }

// MaxRecvMsgSize limits the size of a received message, after decompression (grpc-go:
// grpc.MaxRecvMsgSize). The default is 4 MiB. A larger message fails the call with
// ResourceExhausted. The limit is per message: it does not limit how many messages a
// client-stream or bidirectional call carries, and the MaxBodySize of the App does not apply to
// gRPC. It panics for a negative n.
func MaxRecvMsgSize(n int) ServerOption {
	if n < 0 {
		panic("grpcx: MaxRecvMsgSize must not be negative")
	}
	return serverOption(func(c *serverConfig) { c.maxRecv = n })
}

// MaxSendMsgSize limits the size of a message that the server sends (grpc-go:
// grpc.MaxSendMsgSize). The default is math.MaxInt32. Sending a larger one fails with
// ResourceExhausted. It panics for a negative n.
func MaxSendMsgSize(n int) ServerOption {
	if n < 0 {
		panic("grpcx: MaxSendMsgSize must not be negative")
	}
	return serverOption(func(c *serverConfig) { c.maxSend = n })
}

// SamePort chooses whether the App's own port serves gRPC (the default is true). With false the
// App answers application/grpc requests like any other (as REST routes that do not exist) and
// the services are served only by Server.NativeServer; the App then does not require HTTP/2.
func SamePort(on bool) ServerOption {
	return serverOption(func(c *serverConfig) { c.samePort = on })
}

// Reflection registers the server reflection service (grpc.reflection.v1 and v1alpha), which
// grpcurl and other tools use to list the services and read their descriptors. The default is
// false. The descriptors are looked up per App: the files that the App generated for its
// code-first services first, then the linked-in ones (the services that protoc generated, and
// the well-known types). FastAPI has no counterpart.
func Reflection(on bool) ServerOption {
	return serverOption(func(c *serverConfig) { c.reflection = on })
}

// Health registers the grpc.health.v1.Health service. Every registered service, and the server
// as a whole (the empty name), is SERVING; Server.Health changes a status. The default is
// false. FastAPI has no counterpart.
func Health(on bool) ServerOption {
	return serverOption(func(c *serverConfig) { c.health = on })
}

// ProtoURL serves the .proto files of the services over HTTP on the App's own port: GET url is
// {"files": ["items/v1/items.proto", ...]} and GET url/{file:path} is the text of one file
// (text/plain; 404 for a file that is not listed). The routes are not in the OpenAPI document.
// The empty string (the default) serves nothing. It panics for a url that does not start with
// "/" or that has a path parameter.
func ProtoURL(url string) ServerOption {
	if url != "" {
		if !strings.HasPrefix(url, "/") || strings.ContainsAny(url, "{}") {
			panic("grpcx: ProtoURL must start with \"/\" and have no path parameter: " + url)
		}
		if url = strings.TrimRight(url, "/"); url == "" {
			panic("grpcx: ProtoURL must not be \"/\"")
		}
	}
	return serverOption(func(c *serverConfig) { c.protoURL = url })
}

// UnaryInterceptors adds interceptors for the unary methods of every service of the server, of
// both modes and both transports (grpc-go: grpc.ChainUnaryInterceptor). The one given first is
// the outermost; calling it again adds to the chain. The interceptor runs after the request
// message has been read and before it is validated and before the dependencies run: for a
// code-first method req is the *In (a pointer to the input struct of the method, with the
// fields of the request message filled in), and the error that comes back from next is the one
// of the method as it is (a *fastapi.HTTPException stays one), because the mapping to a status
// (docs/design/grpc.md §9.8) is done outside the chain. A message that could not be decoded
// does not reach the interceptors, as in grpc-go. It panics for a nil interceptor.
//
// An interceptor is the place for what applies to a whole server, such as authentication
// (the middleware of the App does not apply to gRPC) and logging. The interceptors of
// Server.NativeServer's own grpc.ServerOption come first (they are outside these).
func UnaryInterceptors(ints ...grpc.UnaryServerInterceptor) ServerOption {
	for _, i := range ints {
		if i == nil {
			panic("grpcx: UnaryInterceptors: nil interceptor")
		}
	}
	return serverOption(func(c *serverConfig) { c.unaryInts = append(c.unaryInts, ints...) })
}

// StreamInterceptors is UnaryInterceptors for the streaming methods (grpc-go:
// grpc.ChainStreamInterceptor). The grpc.ServerStream that the interceptor gets is grpcx's
// own; wrapping it works as in grpc-go. It panics for a nil interceptor.
func StreamInterceptors(ints ...grpc.StreamServerInterceptor) ServerOption {
	for _, i := range ints {
		if i == nil {
			panic("grpcx: StreamInterceptors: nil interceptor")
		}
	}
	return serverOption(func(c *serverConfig) { c.streamInts = append(c.streamInts, ints...) })
}

// Logger writes one record per call to l (log/slog): the message "gRPC call", and the
// attributes service, method, code (the name of the status code), duration and peer (the
// address of the client). The level is Info for OK, Error for Unknown, Internal and DataLoss, and Warn for
// the other codes. When l has the Debug level enabled, a call that failed also has the
// attribute error, the error as the method returned it (before it became a status); that text
// is for the log of the server and may hold what the client is not told, so it is not written
// at the other levels. The metadata of the call (the authorization header among it) and the
// messages are never logged. It is the access log that the HTTP side has, which cannot show
// the status of a gRPC call (it is sent after the HTTP status). Both transports log; on the
// same port a call to a method that does not exist is logged as Unimplemented, on the dedicated
// port grpc-go answers it without telling grpcx. The default, and a nil l, is no log. FastAPI
// has no counterpart.
func Logger(l *slog.Logger) ServerOption {
	return serverOption(func(c *serverConfig) { c.logger = l })
}
