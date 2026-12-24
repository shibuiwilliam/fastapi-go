// Command grpc-errors shows how the errors of a code-first gRPC method become the status of
// the call (docs/design/grpc.md 9.8). FastAPI has no counterpart; the table is the gRPC side
// of FastAPI's exception handlers.
//
//	go run ./examples/grpc-errors --port 8000
//
// A method returns an error, as a REST route does, and grpcx turns it into a status:
//
//	status.Error                  as it is
//	grpcx.ErrorHandler[E]         what the handler returns (the gRPC ExceptionHandler)
//	*fastapi.HTTPException        by the HTTP status (404 NotFound, 401 Unauthenticated, ...);
//	                              its headers are trailers
//	a validation error            InvalidArgument and a google.rpc.BadRequest naming each field
//	a panic                       Internal, "Internal Server Error"
//	anything else                 Unknown with the text of the error
//
//docs:start imports
package main

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx"
	"github.com/shibuiwilliam/fastapi-go/security"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

//docs:end imports

// Reply is the response of every method here (one string, field 1).
//
//docs:start messages
type Reply struct {
	Message string `json:"message" pb:"1"`
}

// OrderIn is a request with a constraint: ids start at 1.
type OrderIn struct {
	ID int64 `pb:"1" ge:"1"`
}

// PaymentDeclined is an error of the application, not of HTTP or gRPC.
type PaymentDeclined struct{ Reason string }

func (e *PaymentDeclined) Error() string { return "payment declined: " + e.Reason }

//docs:end messages

// Token is the credential of the bearer scheme: the Authorization metadata of the call.
type Token string

//docs:start http-exception

// getOrder answers with an HTTPException, the error that a REST route raises: 404 becomes
// NotFound, and the detail is the message.
func getOrder(_ context.Context, in OrderIn) (*Reply, error) {
	if in.ID > 100 {
		return nil, fastapi.NewHTTPException(404, "Order not found")
	}
	return &Reply{Message: fmt.Sprint("order ", in.ID)}, nil
}

//docs:end http-exception

//docs:start app-error

// pay returns an error of the application. The ErrorHandler of newApp maps it.
func pay(_ context.Context, in OrderIn) (*Reply, error) {
	return nil, &PaymentDeclined{Reason: "insufficient funds"}
}

//docs:end app-error

//docs:start trailers

// limited sets headers on the exception; they are sent as trailers.
func limited(context.Context, OrderIn) (*Reply, error) {
	return nil, &fastapi.HTTPException{
		StatusCode: 429, Detail: "Slow down",
		Headers: map[string]string{"Retry-After": "30"},
	}
}

//docs:end trailers

//docs:start unknown-error

// explode returns an error that says too much. Unknown errors would reach the client with
// their text, which is what grpc-go does; the handler for error in newApp hides it.
func explode(context.Context, OrderIn) (*Reply, error) {
	return nil, errors.New("connection to db.internal:5432 refused")
}

//docs:end unknown-error

//docs:start metadata

// TenantIn reads the tenant from the metadata of the call, the way a REST route reads a
// header. The field is required (no pointer, no default); a call without it fails
// validation with the location ("metadata", "x-tenant").
type TenantIn struct {
	Tenant string `metadata:"x-tenant" min_length:"3"`
}

func whoami(_ context.Context, in TenantIn) (*Reply, error) {
	return &Reply{Message: "tenant " + in.Tenant}, nil
}

//docs:end metadata

//docs:start security

// SecretIn asks for the bearer token: the security scheme reads the authorization metadata
// and fails with 401 (Unauthenticated, and a www-authenticate trailer) when it is missing.
type SecretIn struct {
	Token Token `security:""`
}

func secret(_ context.Context, in SecretIn) (*Reply, error) {
	if in.Token != "s3cret" {
		return nil, fastapi.NewHTTPException(403, "Not allowed")
	}
	return &Reply{Message: "the secret"}, nil
}

//docs:end security

//docs:start panic

// crash panics: the client sees Internal and nothing of the panic.
func crash(context.Context, OrderIn) (*Reply, error) { panic("oops: secret detail") }

//docs:end panic

//docs:start app
func newApp() *fastapi.App {
	app := fastapi.New()
	//docs:start provide-security
	fastapi.ProvideSecurity(app, security.OAuth2PasswordBearer[Token]{TokenURL: "token"})
	//docs:end provide-security

	srv := grpcx.Of(app)
	//docs:start error-handlers
	// What the table does not know: map the application's own error.
	grpcx.ErrorHandler(srv, func(_ context.Context, err *PaymentDeclined) error {
		return status.Error(codes.FailedPrecondition, err.Error())
	})
	// The last resort, for the errors that nothing else matched: hide their text.
	grpcx.ErrorHandler(srv, func(_ context.Context, _ error) error {
		return status.Error(codes.Internal, "internal error")
	})
	//docs:end error-handlers

	svc := grpcx.NewService("shop.v1.Shop")
	grpcx.Unary(svc, "GetOrder", getOrder)
	grpcx.Unary(svc, "Pay", pay)
	grpcx.Unary(svc, "Limited", limited)
	grpcx.Unary(svc, "Explode", explode)
	grpcx.Unary(svc, "Whoami", whoami)
	grpcx.Unary(svc, "Secret", secret)
	grpcx.Unary(svc, "Crash", crash)
	srv.Mount(svc)
	return app
}

//docs:end app

//docs:start main
func main() {
	uvicorn.Main(newApp())
}

//docs:end main
