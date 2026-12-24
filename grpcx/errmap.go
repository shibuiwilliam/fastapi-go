package grpcx

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/reflect/protoreflect"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/transport"
	"github.com/shibuiwilliam/fastapi-go/grpcx/internal/wire"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The mapping of the error of a method to the status of the call (docs/design/grpc.md §9.8).
// It is done outside the interceptors, in the wrapper that wraps every method of both modes
// and both transports (wrap.go), so the interceptors see the error as the method returned it.

// CodeFromHTTPStatus is the code that an *fastapi.HTTPException with the given HTTP status
// maps to (docs/design/grpc.md §9.8.2): the reverse of the HTTP mapping of google.rpc.Code
// (AIP-193). 400, 415 and 422 are InvalidArgument; 401 Unauthenticated; 403 PermissionDenied;
// 404 and 410 NotFound; 405 and 501 Unimplemented; 408 and 504 DeadlineExceeded; 409
// AlreadyExists; 412 FailedPrecondition; 413 and 429 ResourceExhausted; 416 OutOfRange; 499
// Canceled; 500 Internal; 502 and 503 Unavailable. Any other 4xx is FailedPrecondition, any
// other 5xx is Internal, and a status that is not an error (1xx to 3xx, or out of range) is
// Unknown. FastAPI has no counterpart.
func CodeFromHTTPStatus(httpStatus int) codes.Code {
	switch httpStatus {
	case 400, 415, 422:
		return codes.InvalidArgument
	case 401:
		return codes.Unauthenticated
	case 403:
		return codes.PermissionDenied
	case 404, 410:
		return codes.NotFound
	case 405, 501:
		return codes.Unimplemented
	case 408, 504:
		return codes.DeadlineExceeded
	case 409:
		return codes.AlreadyExists
	case 412:
		return codes.FailedPrecondition
	case 413, 429:
		return codes.ResourceExhausted
	case 416:
		return codes.OutOfRange
	case 499:
		return codes.Canceled
	case 500:
		return codes.Internal
	case 502, 503:
		return codes.Unavailable
	}
	switch {
	case httpStatus >= 400 && httpStatus < 500:
		return codes.FailedPrecondition
	case httpStatus >= 500 && httpStatus < 600:
		return codes.Internal
	}
	return codes.Unknown
}

// errorHandler is one ErrorHandler registration.
type errorHandler struct {
	typ reflect.Type
	// any: E is error, the last resort for what no row of the table matched.
	any bool
	// try calls the handler if err is an E. ok reports whether it is.
	try func(ctx context.Context, err error) (result error, ok bool)
}

// ErrorHandler registers h for the errors of type E that a method of the server returns (the
// gRPC counterpart of fastapi.ExceptionHandler). The error is matched along its chain (errors.As
// style: the outermost link first) by type assertion, and the handlers in the order they were
// registered; registering the same E again replaces the earlier handler in its place. A
// handler comes after the rule that a status error (one that has GRPCStatus, such as
// status.Error) is the status as it is, and before the other rules, so a handler for
// *fastapi.HTTPException or for fastapi.ValidationException changes what the table of
// docs/design/grpc.md §9.8 would answer.
//
// What h returns is mapped again by the table, from its first rule, without asking the same
// handler a second time, so it can return a status error (status.Error), a *fastapi.HTTPException
// or any error. Returning nil declines the error: the next handler or the table's own rule
// answers. A panic in h is Internal.
//
// E = error is not a type handler but the last resort: it is asked only for an error that no
// rule of the table matched (the ones that would be Unknown with their text), as
// fastapi.ExceptionHandler[error] is for the server-error layer.
//
// WARNING. Without a handler for E = error, an error that no rule matches reaches the client as
// Unknown with err.Error() as its message (what grpc-go does), so a plain error that a method
// returns (a failed connection with its address, a query with its text) is disclosed. The error
// is reported either way. To tell the client nothing of it, register the last resort handler:
//
//	grpcx.ErrorHandler(srv, func(ctx context.Context, err error) error {
//		return status.Error(codes.Internal, "internal error") // err was reported already
//	})
//

// Handlers are registered before the App is built; ErrorHandler panics for a nil server or
// handler and once the App has been built.
func ErrorHandler[E error](s *Server, h func(ctx context.Context, err E) error) {
	if s == nil {
		panic("grpcx: ErrorHandler: nil Server")
	}
	if h == nil {
		panic("grpcx: ErrorHandler: nil handler")
	}
	eh := &errorHandler{typ: reflect.TypeFor[E]()}
	eh.any = eh.typ == reflect.TypeFor[error]()
	eh.try = func(ctx context.Context, err error) (error, bool) {
		e, ok := err.(E)
		if !ok {
			return nil, false
		}
		return h(ctx, e), true
	}
	s.addErrorHandler(eh)
}

func (s *Server) addErrorHandler(eh *errorHandler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.built {
		panic("grpcx: ErrorHandler: the App has been built; register the handlers before the first Build")
	}
	for i, old := range s.errHandlers {
		if old.typ == eh.typ {
			s.errHandlers[i] = eh
			return
		}
	}
	s.errHandlers = append(s.errHandlers, eh)
}

// handlers returns the registered handlers. The list is not changed once the App has been
// built, so it is read without the lock then.
func (s *Server) handlers() []*errorHandler {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.errHandlers
}

// statusError is the status of the error that a method ended with, as an error (nil for nil).
// The table is docs/design/grpc.md §9.8.1.
func (s *Server) statusError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	return s.mapError(ctx, err, nil, 0)
}

// maxHandlerDepth bounds the handlers that return errors for other handlers (a cycle of
// handlers that hand the error to each other would otherwise not end).
const maxHandlerDepth = 8

func (s *Server) mapError(ctx context.Context, err error, asked []*errorHandler, depth int) error {
	// A request that is not valid is told to the observer when it is raised, whatever answers it.
	if depth == 0 {
		observeValidation(ctx, err)
	}
	// 1. an error that carries a status: the status of the link that has one, as it is. (Not
	// status.FromError: for a wrapped status it puts the text of the whole chain in the message,
	// and the text around the status is not for the client.)
	var gs interface{ GRPCStatus() *status.Status }
	if errors.As(err, &gs) {
		if st := gs.GRPCStatus(); st.Code() != codes.OK {
			return st.Err()
		}
	}
	// 2. the handlers of a type
	hs := s.handlers()
	if depth < maxHandlerDepth {
		for _, link := range errorChain(err) {
			for _, h := range hs {
				if h.any || contains(asked, h) {
					continue
				}
				res, ok, perr := callHandler(ctx, h, link)
				if perr != nil {
					reportError(ctx, perr)
					return status.Error(codes.Internal, internalMessage)
				}
				if !ok || res == nil {
					continue
				}
				return s.mapError(ctx, res, append(asked[:len(asked):len(asked)], h), depth+1)
			}
		}
	}
	// 3. fastapi.HTTPException
	var he *fastapi.HTTPException
	if errors.As(err, &he) && he != nil {
		setTrailers(ctx, he.Headers)
		return status.Error(CodeFromHTTPStatus(he.StatusCode), httpExceptionMessage(he))
	}
	// 5. a response that is not valid (before 4: it is a ValidationException too)
	var rve *fastapi.ResponseValidationError
	if errors.As(err, &rve) {
		reportError(ctx, err)
		return status.Error(codes.Internal, internalMessage)
	}
	// 4. a request that is not valid
	var ve fastapi.ValidationException
	if errors.As(err, &ve) {
		return validationStatus(err, ve)
	}
	// 6, 7. the context
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return status.FromContextError(context.DeadlineExceeded).Err()
	case errors.Is(err, context.Canceled):
		return status.FromContextError(context.Canceled).Err()
	case errors.Is(err, fastapi.ErrClientDisconnect):
		// a fixed text: that of err is the wrapper's and the Python-like prefix of the sentinel
		return status.Error(codes.Canceled, "client disconnected")
	}
	// 9. a panic
	var pe *srverr.PanicError
	if errors.As(err, &pe) {
		reportError(ctx, err)
		return status.Error(codes.Internal, internalMessage)
	}
	// 10. the rest: the last resort handler, else Unknown with the text of the error
	reportError(ctx, err)
	if depth < maxHandlerDepth {
		for _, h := range hs {
			if !h.any || contains(asked, h) {
				continue
			}
			res, ok, perr := callHandler(ctx, h, err)
			if perr != nil {
				reportError(ctx, perr)
				return status.Error(codes.Internal, internalMessage)
			}
			if !ok || res == nil {
				continue
			}
			return s.mapErrorReported(ctx, err, res, append(asked[:len(asked):len(asked)], h), depth+1)
		}
	}
	return status.Error(codes.Unknown, err.Error())
}

// mapErrorReported is mapError for the result of the last resort handler. orig, the error that
// the handler was asked about, was reported already: a result that wraps it and falls to the last
// rule is not reported a second time. Any other error that comes up while the result is mapped
// (a panic of another handler, an error that is a different one) is reported as usual.
func (s *Server) mapErrorReported(ctx context.Context, orig, res error, asked []*errorHandler, depth int) error {
	return s.mapError(context.WithValue(ctx, reportedKey{}, orig), res, asked, depth)
}

type reportedKey struct{}

func contains(list []*errorHandler, h *errorHandler) bool {
	for _, x := range list {
		if x == h {
			return true
		}
	}
	return false
}

// callHandler calls the handler for link if the type matches. A panic of the handler comes
// back as perr.
func callHandler(ctx context.Context, h *errorHandler, link error) (res error, ok bool, perr error) {
	defer func() {
		if v := recover(); v != nil {
			perr = srverr.NewPanicError(v)
		}
	}()
	res, ok = h.try(ctx, link)
	return res, ok, nil
}

// errorChain lists err and the errors it wraps, outermost first (depth first through
// errors.Join and fmt.Errorf with several %w).
func errorChain(err error) []error {
	var out []error
	var walk func(e error)
	walk = func(e error) {
		if e == nil || len(out) > 64 {
			return
		}
		out = append(out, e)
		switch u := e.(type) { //nolint:errorlint // walking the chain by hand
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		case interface{ Unwrap() []error }:
			for _, c := range u.Unwrap() {
				walk(c)
			}
		}
	}
	walk(err)
	return out
}

// internalMessage is what the client is told of an error that is the server's own business.
const internalMessage = "Internal Server Error"

// reportError reports an error that the client is not told about to the reporter in ctx (the
// log of the server, the failure of a test), or logs it.
func reportError(ctx context.Context, err error) {
	if orig, _ := ctx.Value(reportedKey{}).(error); orig != nil && errors.Is(err, orig) {
		return // the error that was reported already
	}
	observeException(ctx, err)
	if !srverr.Report(ctx, err) {
		slog.ErrorContext(ctx, "grpcx: error in a gRPC method", "error", err)
	}
}

// reportPanic reports a panic of a method to the reporter in ctx (the server's log, a test's
// failure), or logs it.
func reportPanic(ctx context.Context, v any) {
	// A panic that the core recovered in a goroutine of its own (ParallelDependencies) and raised
	// again is a *srverr.PanicError already, with the stack of the place where it happened.
	var pe *srverr.PanicError
	if e, ok := v.(error); !ok || !errors.As(e, &pe) {
		pe = srverr.NewPanicError(v)
	}
	observeException(ctx, pe)
	if !srverr.Report(ctx, pe) {
		slog.ErrorContext(ctx, "grpcx: panic in a gRPC method", "error", pe, "stack", string(pe.Stack))
	}
}

// panicStatus turns a recovered panic into the status of the call and reports it. A panic with
// http.ErrAbortHandler is net/http's way to abort a response: on the same port it is passed on
// (abort is true; the caller panics again), on the dedicated port there is no net/http to
// handle it and it would end the process, so it is an Internal error like any other panic.
func panicStatus(ctx context.Context, v any) (abort bool, err error) {
	if v == http.ErrAbortHandler && onSamePort(ctx) { //nolint:errorlint // http.ErrAbortHandler is compared by value on purpose
		return true, nil
	}
	reportPanic(ctx, v)
	return false, status.Error(codes.Internal, internalMessage)
}

// onSamePort reports whether the call is served by grpcx's own transport on the App's port.
func onSamePort(ctx context.Context) bool {
	_, ok := grpc.ServerTransportStreamFromContext(ctx).(*transport.Call)
	return ok
}

// httpExceptionMessage is the message of the status of an HTTPException: the detail if it is a
// string, the phrase of the status if there is none, else the JSON of the detail.
func httpExceptionMessage(he *fastapi.HTTPException) string {
	switch d := he.Detail.(type) {
	case nil:
		return fastapi.StatusPhrase(he.StatusCode)
	case string:
		return d
	default:
		if v, err := fastapi.JSONableEncoder(d); err == nil {
			if b, err := jsonx.Marshal(v); err == nil {
				return string(b)
			}
		}
		return fmt.Sprint(d)
	}
}

// noTrailer are the headers that are not sent as the trailers of a status: what the response of
// HTTP/2 does not carry (the framing and the hop-by-hop headers; with Trailers-Only the trailers
// are the HTTP headers of the response), and the cookies, which are no business of a gRPC reply.
// The keys that gRPC itself reserves (transport.IsReserved) and the "proxy-" ones are dropped as
// well.
var noTrailer = map[string]bool{
	"connection": true, "content-encoding": true, "content-length": true, "date": true,
	"expect": true, "host": true, "http2-settings": true, "keep-alive": true,
	"set-cookie": true, "trailer": true, "transfer-encoding": true, "upgrade": true,
	"grpc-status-details-bin": true, // the status writes its own
}

func isNoTrailer(k string) bool {
	return noTrailer[k] || strings.HasPrefix(k, "proxy-") || transport.IsReserved(k)
}

// setTrailers sends the headers of an HTTPException as trailing metadata, with lower case keys,
// on both transports alike (docs/design/grpc.md §9.8.4). The reserved and HTTP-only headers are
// dropped quietly. A header that is not valid metadata (a key with a character that gRPC does
// not allow, a value with a CR LF or a byte that is not printable ASCII) is dropped and
// reported, never together with its value; the valid ones are sent.
func setTrailers(ctx context.Context, headers map[string]string) {
	if len(headers) == 0 {
		return
	}
	keys := make([]string, 0, len(headers))
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys) // the same order for the report and for repeated keys
	md := metadata.MD{}
	for _, k := range keys {
		lk := strings.ToLower(k)
		if isNoTrailer(lk) {
			continue
		}
		v := headers[k]
		if err := transport.ValidateMetadata(metadata.MD{lk: {v}}); err != nil {
			reportError(ctx, fmt.Errorf("grpcx: a header of the HTTPException is not sent as a trailer: %v", err))
			continue
		}
		md[lk] = append(md[lk], v)
	}
	if len(md) == 0 {
		return
	}
	if err := grpc.SetTrailer(ctx, md); err != nil {
		reportError(ctx, fmt.Errorf("grpcx: the headers of the HTTPException are not sent as trailers: %w", err))
	}
}

// --- validation errors -----------------------------------------------------------------------

// inputError is the validation error of the input of a call: a *fastapi.RequestValidationError
// (errors.As finds it through Unwrap) that knows the message it belongs to, for the paths of the
// fields (a map key looks like a field name in a location, and only the descriptor tells).
type inputError struct {
	*fastapi.RequestValidationError
	// md is the request message; nil for errors that are not in a message.
	md protoreflect.MessageDescriptor
	// msg is the number (from 1) of the streamed message that the error is in, 0 for the one
	// message of a unary or server-streaming call or for the parameters of the call.
	msg int
	// cut: the decoder stopped at its limit of errors, so the list may be a part of more.
	cut bool
}

// newInputError makes the error of the errs; decoded is how many of them the decoder of the
// message found (the others come from the metadata and the dependencies).
func newInputError(md protoreflect.MessageDescriptor, errs []schema.ErrorDetail, msg, decoded int) *inputError {
	return &inputError{
		RequestValidationError: fastapi.NewRequestValidationError(errs, nil), md: md, msg: msg,
		cut: decoded >= wire.MaxErrors,
	}
}

// Unwrap returns the *fastapi.RequestValidationError.
func (e *inputError) Unwrap() error { return e.RequestValidationError }

// maxShownErrors is how many errors the message of the status lists.
const maxShownErrors = 10

// validationStatus is InvalidArgument with a google.rpc.BadRequest that has a field violation
// for every error (docs/design/grpc.md §9.8.3).
func validationStatus(err error, ve fastapi.ValidationException) error {
	var md protoreflect.MessageDescriptor
	msg, cut := 0, false
	var ie *inputError
	if errors.As(err, &ie) {
		md, msg, cut = ie.md, ie.msg, ie.cut
	}
	errs := ve.Errors()
	br := &errdetails.BadRequest{}
	var b strings.Builder
	b.WriteString("validation error")
	if msg > 0 {
		fmt.Fprintf(&b, " in message %d", msg)
	}
	b.WriteString(": ")
	for i, e := range errs {
		field := fieldPath(md, e.Loc)
		br.FieldViolations = append(br.FieldViolations, &errdetails.BadRequest_FieldViolation{
			Field: field, Description: e.Msg, Reason: strings.ToUpper(e.Type),
		})
		switch {
		case i < maxShownErrors:
			if i > 0 {
				b.WriteString("; ")
			}
			if field != "" {
				b.WriteString(field)
				b.WriteString(": ")
			}
			b.WriteString(e.Msg)
		case i == maxShownErrors:
			// The decoder stops at MaxErrors: that many may be a part of more.
			if cut {
				fmt.Fprintf(&b, "; and %d or more", len(errs)-maxShownErrors)
			} else {
				fmt.Fprintf(&b, "; and %d more", len(errs)-maxShownErrors)
			}
		}
	}
	st := status.New(codes.InvalidArgument, b.String())
	if withDetails, derr := st.WithDetails(br); derr == nil {
		st = withDetails
	}
	return st.Err()
}

// maxLocString is how many bytes of a string of a location (a key of a map, which the client
// chooses) the path of a field keeps.
const maxLocString = 256

// capLocString cuts p to maxLocString bytes (at the start of a character) and marks the cut
// with an ellipsis, so that a key of any size cannot make the status as big as the message.
func capLocString(p string) string {
	if len(p) <= maxLocString {
		return p
	}
	n := maxLocString
	for n > 0 && !utf8.RuneStart(p[n]) {
		n--
	}
	return p[:n] + "…"
}

// fieldPath writes the location of an error as the path of a field (AIP-193): the leading
// "message" is dropped, a repeated field's index is [i], a map's key is ["key"], the rest are
// joined by dots (items[0].price, attrs["color"].price, header.x-token).
func fieldPath(md protoreflect.MessageDescriptor, loc schema.Loc) string {
	var cur protoreflect.MessageDescriptor
	if len(loc) > 0 && loc[0] == wire.LocPrefix {
		loc = loc[1:]
		cur = md
	}
	var b strings.Builder
	expectKey := false
	for _, part := range loc {
		switch p := part.(type) {
		case string:
			p = capLocString(p)
			if expectKey {
				b.WriteString("[" + strconv.Quote(p) + "]")
				expectKey = false
				continue
			}
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(p)
			if cur != nil {
				switch fd := cur.Fields().ByName(protoreflect.Name(p)); {
				case fd == nil:
					cur = nil
				case fd.IsMap():
					expectKey = true
					cur = fd.MapValue().Message()
				default:
					cur = fd.Message()
				}
			}
		default:
			fmt.Fprintf(&b, "[%v]", p)
			expectKey = false
		}
	}
	return b.String()
}
