// Package grpcx serves gRPC from a fastapi App: services that protoc generated (the standard
// mode) and services declared with Go types (code-first). It has no counterpart in
// FastAPI; the design is docs/design/grpc.md §9.
//
// # Security: the middleware of the App does not apply to gRPC
//
// WARNING. A gRPC request is answered before the middleware of the App runs. Everything that
// is added with App.AddMiddleware or as an option of the App (authentication, CORS,
// TrustedHost, GZip, MaxBodySize, ProxyHeaders, sessions, and any other http middleware) and
// the Dependencies of the App and of its routers apply to the REST routes only. They do not
// apply to the services that Of registers.
//
// Authenticate and authorize in a UnaryInterceptors / StreamInterceptors interceptor of the
// server, or inside the service: in the method (or, for code-first services, in a dependency of
// the method, such as a security scheme that reads the "authorization" metadata). In
// particular, registering a service with Of on an App that protects its routes with a global
// authentication does NOT protect the service: it is served without authentication unless the
// server or the service checks the caller itself. The metadata of the call is on the context
// (metadata.FromIncomingContext).
//
// # Standard mode
//
// Of returns the gRPC server of an App. It is a grpc.ServiceRegistrar, so the generated
// register functions take it as they take a *grpc.Server:
//
//	app := fastapi.New()
//	pb.RegisterGreeterServer(grpcx.Of(app), &greeter{})
//	uvicorn.Main(app) // REST and gRPC on one port; h2c is enabled by itself
//
// # Code-first mode
//
// A code-first service is declared with Go functions and structs; the protobuf descriptors are
// generated from the types and the `pb:"N"` tags (the field numbers are always explicit):
//
//	type GetItemIn struct {
//		ID int64 `pb:"1" ge:"1"` // the request message; constraint tags validate it
//	}
//	type Item struct {
//		Name string `json:"name" pb:"1"`
//	}
//
//	svc := grpcx.NewService("items.v1.ItemService")
//	grpcx.Unary(svc, "GetItem", getItem)            // func(ctx, GetItemIn) (*Item, error)
//	grpcx.ServerStream(svc, "ListItems", listItems) // returns an iter.Seq2[*Item, error]
//	grpcx.ClientStream(svc, "ImportItems", importItems)
//	grpcx.BidiStream(svc, "Chat", chat)
//	grpcx.Of(app).Mount(svc)
//
// The input struct of a method is also where the dependencies are declared (depends, header and
// cookie parameters, `metadata:"key"` fields), solved by the same engine as the REST routes
// (providers, cleanups, scopes, overrides, max_concurrency). Definition errors are reported by
// App.Build together; a syntax error in a pb tag panics where the method is registered.
//
// # Errors
//
// The error that a method returns becomes the status of the call by one table (docs/design/
// grpc.md §9.8): a status error (status.Error, also when wrapped: the message is that of the
// status, not of the code around it) as it is; ErrorHandler registrations; a
// *fastapi.HTTPException by CodeFromHTTPStatus (its headers are trailers, those that are valid
// metadata and not reserved by gRPC or HTTP/2); a validation error as InvalidArgument with a
// google.rpc.BadRequest that names each field (never the values that the client sent); a panic
// and a response that is not valid as Internal ("Internal Server Error", reported); the context
// errors as Canceled and DeadlineExceeded; anything else as Unknown with the text of the error,
// reported.
//
// WARNING. The last rule is what grpc-go does (status.FromError), and it tells the client the
// text of the error: an error such as "dial tcp 10.0.0.5:5432: connection refused" or one that
// wraps a SQL statement reaches the caller as it is. Unlike a REST route, whose 500 says nothing,
// a method that returns a plain error discloses what the error says. Return a status error
// (status.Error) or a *fastapi.HTTPException for what the client may be told, and hide the rest
// with a last resort handler, which is asked only for the errors that no other rule answers:
//
//	grpcx.ErrorHandler(grpcx.Of(app), func(ctx context.Context, err error) error {
//		// err was reported already (the log of the server has its text)
//		return status.Error(codes.Internal, "internal error")
//	})
//
// # Telemetry and logs
//
// On the same port the server span and the metrics of the telemetry package (fastapi.Telemetry)
// cover gRPC calls too, with the semantic conventions of RPC (span "pkg.Service/Method",
// rpc.response.status_code, rpc.server.call.duration), and grpcx tells the observer of the
// request the method of the call, the operations of a code-first method (dependencies, endpoint,
// serialization), the validation failures and the unhandled errors. The Logger option writes one
// slog record per call, on both transports. The metadata of the call and the messages are never
// recorded. On the dedicated port use grpc-go's StatsHandler (NativeServer).
//
// # Two transports
//
// On the same port as the REST routes, grpcx answers the requests whose Content-Type is
// application/grpc with a gRPC transport of its own on top of net/http (package
// internal/transport), in front of the middleware of the App. uvicorn serves it, and turns on
// HTTP/2 because the App says it requires it (App.RequiresHTTP2). For more speed, or to use
// grpc-go's own features (keepalive, StatsHandler, credentials), Server.NativeServer returns a
// *grpc.Server that serves the same services on a port of its own.
//
// # gRPC-Web
//
// The same port also serves gRPC-Web, the protocol of browsers (application/grpc-web,
// application/grpc-web+proto, application/grpc-web-text and application/grpc-web-text+proto),
// for unary and server-streaming methods, over HTTP/1.1 and HTTP/2 (GRPCWeb turns it off).
// It uses the same frames as gRPC; the status and the trailing metadata are a last frame of the
// body (flag 0x80, "name: value" lines) because a browser can not read HTTP trailers, and the
// text variants are base64 (a streamed response is a sequence of padded pieces, one for every
// flushed message). Over HTTP/1.1 only unary and server-streaming methods are served (the others
// answer Unimplemented). Like gRPC it is answered in front of the middleware of the App, so
// a browser client needs the CORS headers on its POST: give the middleware.CORS to WebMiddleware
// as well as to the App (the preflight request is an ordinary HTTP request, which the App
// answers). Connect is not served.
package grpcx
