package exec

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Error is the error type that a resolver returns to control what the client
// sees (graphql-js: GraphQLError; Strawberry: a raised exception with
// extensions). It is exported by the graphql package as graphql.Error.
//
// The error handling of the executor finds it with errors.As, so it may be
// wrapped.
type Error struct {
	// Message is the "message" of the response error.
	Message string
	// Extensions is the "extensions" of the response error. When written, "code"
	// comes first and the other keys follow in ascending order.
	Extensions map[string]any
	// Err is the cause. It is not written to the response; Unwrap returns it.
	Err error
}

// Error implements error.
func (e *Error) Error() string { return e.Message }

// Unwrap returns the cause.
func (e *Error) Unwrap() error { return e.Err }

// ErrorPresenter turns the error of a resolver into the error that is sent to the
// client (Apollo: formatError). A presenter that returns nil leaves the error to
// the default mapping. It is exported by the graphql package as
// graphql.ErrorPresenter.
type ErrorPresenter func(ctx context.Context, err error) *Error

// Location is a position in the query text, 1-based.
type Location struct {
	Line   int
	Column int
}

// ResponseError is one entry of the "errors" list of a response.
type ResponseError struct {
	Message    string
	Locations  []Location
	Path       []any // string and int
	Extensions map[string]any
}

// Error implements error.
func (e *ResponseError) Error() string { return e.Message }

// Codes of extensions.code (Apollo's conventions, docs/design/graphql.md 8.4.1).
const (
	CodeParseFailed       = "GRAPHQL_PARSE_FAILED"
	CodeValidationFailed  = "GRAPHQL_VALIDATION_FAILED"
	CodeOperationFailure  = "OPERATION_RESOLUTION_FAILURE"
	CodeBadUserInput      = "BAD_USER_INPUT"
	CodeInternal          = "INTERNAL_SERVER_ERROR"
	CodeBadRequest        = "BAD_REQUEST"
	codeNoPersistedQuery  = "PERSISTED_QUERY_NOT_FOUND"
	maskedMessage         = "Internal Server Error"
	maxVariableErrorCount = 50
)

func requestError(code, format string, args ...any) *ResponseError {
	return &ResponseError{Message: fmt.Sprintf(format, args...), Extensions: map[string]any{"code": code}}
}

// AppendJSON appends the JSON object of the error: message, locations, path,
// extensions.
func (e *ResponseError) AppendJSON(dst []byte) []byte {
	dst = append(dst, `{"message":`...)
	dst = jsonx.AppendString(dst, e.Message)
	if len(e.Locations) > 0 {
		dst = append(dst, `,"locations":[`...)
		for i, l := range e.Locations {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = append(dst, `{"line":`...)
			dst = strconv.AppendInt(dst, int64(l.Line), 10)
			dst = append(dst, `,"column":`...)
			dst = strconv.AppendInt(dst, int64(l.Column), 10)
			dst = append(dst, '}')
		}
		dst = append(dst, ']')
	}
	if len(e.Path) > 0 {
		dst = append(dst, `,"path":[`...)
		for i, p := range e.Path {
			if i > 0 {
				dst = append(dst, ',')
			}
			switch v := p.(type) {
			case int:
				dst = strconv.AppendInt(dst, int64(v), 10)
			default:
				dst = jsonx.AppendString(dst, fmt.Sprint(v))
			}
		}
		dst = append(dst, ']')
	}
	if len(e.Extensions) > 0 {
		dst = append(dst, `,"extensions":`...)
		dst = appendExtensions(dst, e.Extensions)
	}
	return append(dst, '}')
}

// appendExtensions writes the map with "code" first and the other keys in
// ascending order, so that the bytes do not depend on map iteration.
func appendExtensions(dst []byte, m map[string]any) []byte {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if i := slices.Index(keys, "code"); i > 0 {
		keys = slices.Insert(slices.Delete(keys, i, i+1), 0, "code")
	}
	dst = append(dst, '{')
	for i, k := range keys {
		if i > 0 {
			dst = append(dst, ',')
		}
		dst = jsonx.AppendString(dst, k)
		dst = append(dst, ':')
		dst = appendAny(dst, m[k])
	}
	return append(dst, '}')
}

// appendAny writes an extension value the way a REST response writes it
// (jsonable_encoder), so that extensions.detail is the same bytes as the detail
// of a 422.
func appendAny(dst []byte, v any) []byte {
	if out, err := schema.AppendJSONable(dst, v); err == nil {
		return out
	}
	if out, err := jsonx.AppendMarshal(dst, v); err == nil {
		return out
	}
	return append(dst, "null"...)
}

// presenter ------------------------------------------------------------------

// present turns err into the *Error that is sent. The configured presenter goes
// first; it returns nil to leave the error to the default mapping.
func (e *Engine) present(ctx context.Context, err error) *Error {
	if e.cfg.Presenter != nil {
		if pe := e.cfg.Presenter(ctx, err); pe != nil {
			return pe
		}
	}
	return e.defaultPresent(ctx, err)
}

// DefaultPresent is the default mapping of docs/design/graphql.md 8.4.8, without
// the cases that need the REST types (HTTPException, which the graphql package
// maps in its own presenter).
func (e *Engine) defaultPresent(ctx context.Context, err error) *Error {
	var ge *Error
	if errors.As(err, &ge) && ge != nil {
		return ge
	}
	var ve *schema.ValidationError
	if errors.As(err, &ve) && ve != nil {
		return ValidationPresent(ve.Errors())
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return e.masked(err)
	}
	if !srverr.Report(ctx, err) {
		slog.ErrorContext(ctx, "graphql: resolver error", "error", err)
	}
	return e.masked(err)
}

func (e *Engine) masked(err error) *Error {
	msg := maskedMessage
	if !e.cfg.MaskErrors {
		msg = err.Error()
	}
	return &Error{Message: msg, Extensions: map[string]any{"code": CodeInternal}, Err: err}
}

// ValidationPresent maps the validation errors of an argument, a header or a
// cookie to the field error of docs/design/graphql.md 8.5.5: BAD_USER_INPUT, the
// first error as the message and the whole list, in the form of a 422, in
// extensions.detail.
func ValidationPresent(errs []schema.ErrorDetail) *Error {
	msg := "Validation failed"
	if len(errs) > 0 {
		var loc []string
		for _, l := range errs[0].Loc {
			loc = append(loc, fmt.Sprint(l))
		}
		msg = strings.Join(loc, ".") + ": " + errs[0].Msg
		if n := len(errs) - 1; n > 0 {
			msg += fmt.Sprintf(" (and %d more errors)", n)
		}
	}
	return &Error{
		Message:    msg,
		Extensions: map[string]any{"code": CodeBadUserInput, "detail": errs},
	}
}
