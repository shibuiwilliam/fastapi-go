package graphql

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// The mapping of the error of a resolver or a provider to the error that the client
// sees (docs/design/graphql.md 8.4.8 and 8.5.5 to 8.5.6). The executor's own
// presenter knows *graphql.Error and the validation errors; this one adds the
// REST types, which the executor does not import: *fastapi.HTTPException and the
// validation exceptions.

type debugKey struct{}

// withDebug records whether the App of the operation is in debug mode, which is the
// default of MaskErrors.
func withDebug(ctx context.Context, debug bool) context.Context {
	return context.WithValue(ctx, debugKey{}, debug)
}

// masks reports whether an error that is not a *graphql.Error is hidden from the
// client: the MaskErrors option, else unless the App is in debug mode.
func (c *bridgeConfig) masks(ctx context.Context) bool {
	if c.maskErrors != nil {
		return *c.maskErrors
	}
	debug, _ := ctx.Value(debugKey{}).(bool)
	return !debug
}

// present is the exec.ErrorPresenter of the bridge: the WithErrorPresenter option
// first (it returns nil to leave the error to the default mapping), then
// *graphql.Error and the validation errors (the executor's mapping, by returning
// nil), HTTPException, and last the unknown errors, which are reported like a 500 of
// a REST route.
func (b *bridge) present(ctx context.Context, err error) *exec.Error {
	if b.cfg.presenter != nil {
		if pe := b.cfg.presenter(ctx, err); pe != nil {
			return pe
		}
	}
	var ge *exec.Error
	if errors.As(err, &ge) && ge != nil {
		return nil
	}
	var ve fastapi.ValidationException
	if errors.As(err, &ve) && ve != nil {
		return exec.ValidationPresent(ve.Errors())
	}
	var he *fastapi.HTTPException
	if errors.As(err, &he) && he != nil {
		if he.StatusCode >= 500 {
			reportServerError(ctx, err)
		}
		return presentHTTPException(he)
	}
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		reportServerError(ctx, err)
	}
	msg := "Internal Server Error"
	if !b.cfg.masks(ctx) {
		msg = err.Error()
	}
	return &exec.Error{Message: msg, Extensions: map[string]any{"code": exec.CodeInternal}, Err: err}
}

// reportServerError hands err to the reporter of the request (the one that logs a
// 500 of a REST route, or fails a test), else logs it.
func reportServerError(ctx context.Context, err error) {
	if !srverr.Report(ctx, err) {
		slog.ErrorContext(ctx, "graphql: resolver error", "error", err)
	}
}

// presentHTTPException maps an *HTTPException: the detail is the message (the status
// phrase when it is not a string), the status is kept in extensions.status, and
// extensions.code names the class of the status. The headers are dropped.
func presentHTTPException(he *fastapi.HTTPException) *exec.Error {
	msg := fastapi.StatusPhrase(he.StatusCode)
	ext := map[string]any{"code": httpExceptionCode(he.StatusCode), "status": he.StatusCode}
	switch d := he.Detail.(type) {
	case nil:
	case string:
		msg = d
	default:
		ext["detail"] = d
	}
	return &exec.Error{Message: msg, Extensions: ext, Err: he}
}

func httpExceptionCode(status int) string {
	switch {
	case status == http.StatusBadRequest, status == http.StatusUnprocessableEntity:
		return exec.CodeBadUserInput
	case status == http.StatusUnauthorized:
		return "UNAUTHENTICATED"
	case status == http.StatusForbidden:
		return "FORBIDDEN"
	case status == http.StatusNotFound:
		return "NOT_FOUND"
	case status >= 500:
		return exec.CodeInternal
	}
	return exec.CodeBadRequest
}
