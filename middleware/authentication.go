package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// AuthenticationError is the error that a backend returns for credentials that were
// given and are wrong (Starlette: starlette.authentication.AuthenticationError). The
// middleware answers it with [AuthenticationOnError] (by default 400 with the message as a
// plain text body). Any other error of a backend is not a client's mistake and is raised
// as it is (a server error).
type AuthenticationError struct {
	// Message is the text of the error, which the default answer sends to the client:
	// do not put anything in it that the client must not see.
	Message string
}

// NewAuthenticationError returns an AuthenticationError with the message msg.
func NewAuthenticationError(msg string) *AuthenticationError {
	return &AuthenticationError{Message: msg}
}

// Error implements error (str(exc) in Starlette).
func (e *AuthenticationError) Error() string { return e.Message }

// AuthCredentials is what an authenticated request may do (Starlette:
// starlette.authentication.AuthCredentials): the names of its scopes.
type AuthCredentials struct {
	Scopes []string
}

// NewAuthCredentials returns credentials with a copy of scopes (AuthCredentials(scopes)).
// No scopes gives an empty, not nil, list.
func NewAuthCredentials(scopes ...string) *AuthCredentials {
	return &AuthCredentials{Scopes: append([]string{}, scopes...)}
}

// User is the user of a request (Starlette: starlette.authentication.BaseUser).
type User interface {
	// IsAuthenticated reports whether the user is a known one.
	IsAuthenticated() bool
	// DisplayName is the name to show; empty for an anonymous user.
	DisplayName() string
	// Identity is the unique identifier; empty for an anonymous user.
	Identity() string
}

// SimpleUser is an authenticated user that has only a name (Starlette: SimpleUser).
type SimpleUser struct {
	Username string
}

// IsAuthenticated implements [User]: always true.
func (SimpleUser) IsAuthenticated() bool { return true }

// DisplayName implements [User]: the user name.
func (u SimpleUser) DisplayName() string { return u.Username }

// Identity implements [User]: the user name.
func (u SimpleUser) Identity() string { return u.Username }

// UnauthenticatedUser is the user of a request that was not authenticated (Starlette:
// UnauthenticatedUser).
type UnauthenticatedUser struct{}

// IsAuthenticated implements [User]: always false.
func (UnauthenticatedUser) IsAuthenticated() bool { return false }

// DisplayName implements [User]: empty.
func (UnauthenticatedUser) DisplayName() string { return "" }

// Identity implements [User]: empty.
func (UnauthenticatedUser) Identity() string { return "" }

// Authentication is what a backend found out about a request: who it is and what it may do
// (the tuple (AuthCredentials, BaseUser) of Starlette's backend). A nil User is an
// [UnauthenticatedUser] and nil credentials are empty ones.
type Authentication struct {
	Credentials *AuthCredentials
	User        User
}

// AuthenticationBackend decides who a request is (Starlette:
// starlette.authentication.AuthenticationBackend). Authenticate returns nil, nil for a
// request with no credentials (it is then anonymous), an *[AuthenticationError] (it may be
// wrapped) for credentials that are not good, and any other error for a failure of the server
// itself. conn is the HTTP request, or the handshake of a WebSocket. It runs once per request
// and may be called concurrently.
type AuthenticationBackend interface {
	Authenticate(ctx context.Context, conn *fastapi.Request) (*Authentication, error)
}

// AuthenticationBackendFunc is an [AuthenticationBackend] that is a function.
type AuthenticationBackendFunc func(ctx context.Context, conn *fastapi.Request) (*Authentication, error)

// Authenticate implements [AuthenticationBackend].
func (f AuthenticationBackendFunc) Authenticate(ctx context.Context, conn *fastapi.Request) (*Authentication, error) {
	return f(ctx, conn)
}

type authConfig struct {
	onError func(r *fastapi.Request, err *AuthenticationError) fastapi.Responder
}

// AuthenticationOption configures [AuthenticationMiddleware].
type AuthenticationOption func(*authConfig)

// AuthenticationOnError sets the answer to an *[AuthenticationError] (Starlette: on_error).
// The default is 400 with the message of the error as a plain text body. It is not used for a
// WebSocket handshake, which is refused with 403 whatever the answer would be (Starlette
// closes the connection before accepting it, and calls on_error although it discards the
// result).
func AuthenticationOnError(f func(r *fastapi.Request, err *AuthenticationError) fastapi.Responder) AuthenticationOption {
	return func(c *authConfig) { c.onError = f }
}

type authKey struct{}

type authState struct {
	creds *AuthCredentials
	user  User
}

// AuthenticationMiddleware returns the middleware that authenticates every request with
// backend and makes the result available to the handlers (Starlette:
// starlette.middleware.authentication.AuthenticationMiddleware; FastAPI apps use it as it is).
// Read it with [UserOf] and [AuthOf]; protect handlers with [Requires].
//
// A request that the backend does not know (nil, nil) is anonymous: [UnauthenticatedUser] and no
// scopes. It is not refused here: refusing is what [Requires] is for. A backend error that is
// not an *[AuthenticationError] is not handled: the middleware panics with it, which the
// server-error layer of the App answers with 500 (the message is not sent to the client).
// A nil backend panics.
//
// It does not look at the Authorization header itself; the backend does, and it is the backend
// that must compare secrets in constant time (crypto/subtle) and must not answer with more
// than "invalid credentials".
func AuthenticationMiddleware(backend AuthenticationBackend, opts ...AuthenticationOption) fastapi.Middleware {
	if backend == nil {
		panic("middleware.AuthenticationMiddleware: backend is nil")
	}
	cfg := authConfig{}
	for _, o := range opts {
		o(&cfg)
	}
	return func(next http.Handler) http.Handler {
		return &authHandler{backend: backend, onError: cfg.onError, next: next}
	}
}

type authHandler struct {
	backend AuthenticationBackend
	onError func(r *fastapi.Request, err *AuthenticationError) fastapi.Responder
	next    http.Handler
}

func (h *authHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	conn := fastapi.NewRequest(r)
	res, err := h.backend.Authenticate(r.Context(), conn)
	if err != nil {
		var ae *AuthenticationError
		if !errors.As(err, &ae) {
			panic(err)
		}
		if isWebSocketUpgrade(r) {
			closeBeforeAccept(w)
			return
		}
		var resp fastapi.Responder
		if h.onError != nil {
			resp = h.onError(conn, ae)
		}
		if resp == nil {
			resp = fastapi.NewPlainTextResponse(http.StatusBadRequest, ae.Error())
		}
		_ = resp.WriteResponse(w, r)
		return
	}
	st := &authState{creds: &AuthCredentials{Scopes: []string{}}, user: UnauthenticatedUser{}}
	if res != nil {
		if res.Credentials != nil {
			st.creds = res.Credentials
		}
		if res.User != nil {
			st.user = res.User
		}
	}
	h.next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), authKey{}, st)))
}

// closeBeforeAccept answers the handshake of a WebSocket that the server closes before it
// accepts it: 403, no body.
func closeBeforeAccept(w http.ResponseWriter) {
	w.Header()["Content-Length"] = []string{"0"}
	w.WriteHeader(http.StatusForbidden)
}

// AuthFromContext returns the credentials and the user of the request whose context is ctx; ok is false if
// there is no [AuthenticationMiddleware].
func AuthFromContext(ctx context.Context) (creds *AuthCredentials, user User, ok bool) {
	st, ok := ctx.Value(authKey{}).(*authState)
	if !ok {
		return nil, nil, false
	}
	return st.creds, st.user, true
}

func mustAuth(r *http.Request, what string) *authState {
	st, ok := r.Context().Value(authKey{}).(*authState)
	if !ok {
		panic("middleware." + what + ": AuthenticationMiddleware must be installed to access the user and the credentials of a request")
	}
	return st
}

// UserOf returns the user of the request (Starlette: request.user). It panics if the request
// did not go through [AuthenticationMiddleware], as Starlette's assert does.
func UserOf(r *http.Request) User { return mustAuth(r, "UserOf").user }

// AuthOf returns the credentials of the request (Starlette: request.auth). It panics if the
// request did not go through [AuthenticationMiddleware].
func AuthOf(r *http.Request) *AuthCredentials { return mustAuth(r, "AuthOf").creds }

// HasRequiredScope reports whether the credentials of the request have every one of scopes
// (starlette.authentication.has_required_scope). No scopes is true. It panics if the request
// did not go through [AuthenticationMiddleware]. Use it in a handler that has to answer
// with its own error (an HTTPException that goes through the exception handlers of the App),
// where [Requires] answers on its own.
func HasRequiredScope(r *http.Request, scopes ...string) bool {
	have := mustAuth(r, "HasRequiredScope").creds.Scopes
	for _, s := range scopes {
		if !slices.Contains(have, s) {
			return false
		}
	}
	return true
}

type requiresConfig struct {
	status   int
	redirect string
}

// RequiresOption configures [Requires].
type RequiresOption func(*requiresConfig)

// RequiresStatus sets the status of the answer to a request that lacks a scope (Starlette:
// status_code; the default is 403). It must be from 100 to 599, or Requires panics.
func RequiresStatus(code int) RequiresOption {
	return func(c *requiresConfig) { c.status = code }
}

// RequiresRedirect makes a request that lacks a scope be redirected, with 303, to the route
// called name (Starlette: redirect; Request.url_for), with the address that was asked for as
// "?next=..." (the whole URL, query string included, so the target must check where it sends
// the user next: an open redirect otherwise). It takes the place of the status. An unknown
// route name is an error that surfaces on the first request that is refused.
func RequiresRedirect(name string) RequiresOption {
	return func(c *requiresConfig) { c.redirect = name }
}

// Requires returns the middleware that lets a request through only if its credentials have
// all of scopes (Starlette: starlette.authentication.requires). Wrap the handler that
// needs them: Requires(scopes)(handler), or mount that, as Starlette puts the
// decorator on an endpoint. A request that lacks a scope is answered with the status of
// [RequiresStatus] (403) and the body {"detail": "<reason phrase>"} (Python's phrase, see
// [fastapi.StatusPhrase]; 204 and 304 have no body), which is what FastAPI's
// HTTPException(status) gives (this answer is written by the middleware and does not go through
// the exception handlers of the App), or redirected (see [RequiresRedirect]). A WebSocket
// handshake that lacks a scope is refused with 403 (the connection is closed before it
// is accepted). It panics for a request that did not go through [AuthenticationMiddleware].
func Requires(scopes []string, opts ...RequiresOption) fastapi.Middleware {
	cfg := requiresConfig{status: http.StatusForbidden}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.status < 100 || cfg.status > 599 {
		panic("middleware.Requires: status " + strconv.Itoa(cfg.status) + " is not an HTTP status code")
	}
	scopes = slices.Clone(scopes)
	// HTTPException(status): the phrase is Python's, and 204 and 304 have no body.
	detail := map[string]string{"detail": fastapi.StatusPhrase(cfg.status)}
	noBody := cfg.status == http.StatusNoContent || cfg.status == http.StatusNotModified
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if HasRequiredScope(r, scopes...) {
				next.ServeHTTP(w, r)
				return
			}
			if isWebSocketUpgrade(r) {
				closeBeforeAccept(w)
				return
			}
			if cfg.redirect != "" {
				req := fastapi.NewRequest(r)
				target, err := req.URLFor(cfg.redirect, nil)
				if err != nil {
					panic(err)
				}
				q := url.Values{"next": {req.AbsoluteURL().String()}}
				resp := fastapi.NewRedirectResponse(target.String() + "?" + q.Encode())
				resp.StatusCode = http.StatusSeeOther
				_ = resp.WriteResponse(w, r)
				return
			}
			if noBody {
				w.WriteHeader(cfg.status)
				return
			}
			_ = fastapi.NewJSONResponse(cfg.status, detail).WriteResponse(w, r)
		})
	}
}
