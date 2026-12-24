package graphql

import (
	"context"
	"net/http"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

// MountOption configures [Mount]: the transports, the limits on a query and the
// handling of errors. The interface is sealed.
type MountOption interface{ applyMount(*mountConfig) }

type mountConfig struct {
	// transport
	graphiql         *bool // nil: on unless introspection is off
	graphiqlJS       string
	graphiqlCSS      string
	allowGET         bool
	websocket        bool
	sse              bool
	initTimeout      time.Duration
	sseKeepAlive     time.Duration // 0: 15 s (tests shorten it)
	onConnect        func(ctx context.Context, conn fastapi.HTTPConnection, payload map[string]any) (map[string]any, error)
	maxOps           int
	checkOrigin      func(origin string, r *http.Request) bool // nil: the same origin only
	wsMaxMessage     int64                                     // 0: the server's limit
	writeTimeout     time.Duration                             // <= 0: none
	closeWait        time.Duration                             // tests shorten it
	uploadCSRF       bool
	batching         int
	apq              APQCache
	sdlEndpoint      bool
	routeOpts        []fastapi.RouteOption
	introspectionOff bool

	// execution
	limits     exec.Limits
	maxPar     int
	docCache   int
	maskErrors *bool
	presenter  ErrorPresenter

	// observability
	traceFields bool
}

func defaultMountConfig() mountConfig {
	return mountConfig{
		allowGET:     true,
		websocket:    true,
		sse:          true,
		initTimeout:  3 * time.Second,
		uploadCSRF:   true,
		writeTimeout: wsWriteTimeout,
		closeWait:    wsCloseWait,
	}
}

// bridgeConfig is what the bridge (and through it the executor) is configured with.
func (c *mountConfig) bridgeConfig() bridgeConfig {
	return bridgeConfig{
		exec: exec.Config{
			MaxParallelism:       c.maxPar,
			Limits:               c.limits,
			DisableIntrospection: c.introspectionOff,
			DocumentCacheSize:    c.docCache,
		},
		maskErrors:  c.maskErrors,
		presenter:   c.presenter,
		traceFields: c.traceFields,
	}
}

type mountOption func(*mountConfig)

func (f mountOption) applyMount(c *mountConfig) { f(c) }

// GraphiQL turns the GraphiQL page of a GET (Accept: text/html, no query) on or off.
// The default is on, and off when [Introspection] is off (an explicit true is
// kept, whatever the order of the options). The page loads GraphiQL and React from
// jsdelivr at exact versions with Subresource Integrity hashes (see [GraphiQLAssets]
// to host the files yourself), talks to the URL it was loaded from (and to the same URL
// over ws:// for subscriptions while [WebSocketTransport] is on), and contains nothing
// from the request. Turn it off in production. Strawberry: graphql_ide.
//
// The page is answered with X-Frame-Options: DENY and Content-Security-Policy:
// frame-ancestors 'none', so it cannot be put in a frame. No other CSP is added, and the
// page needs script and style from cdn.jsdelivr.net, its own inline script and the inline
// style that GraphiQL writes: under a strict site-wide CSP (script-src 'self', say) it
// shows "GraphiQL could not be loaded". Take its path out of that policy, or host the
// files yourself with [GraphiQLAssets] and give that path a CSP of its own.
func GraphiQL(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.graphiql = &enabled })
}

// GraphiQLAssets replaces the CDN URLs of the GraphiQL script (graphiql.min.js of
// GraphiQL 3.x, the UMD build that sets window.GraphiQL) and style sheet (graphiql.min.css)
// of the GraphiQL page, so that the page can be served from your own host (see
// [GraphiQL]); an empty argument keeps the CDN file. A URL must be http(s) or relative
// (a path): the page is an html/template, which replaces any other scheme (javascript:,
// data:) with #ZgotmplZ, a URL that loads nothing. The files you name are loaded
// without an integrity hash, since their content is not known here, so serve them from a
// place you trust and, if the site has a CSP, allow them in it. React and ReactDOM
// 18 (UMD) are still loaded from the CDN, which GraphiQL needs as window.React and
// window.ReactDOM.
func GraphiQLAssets(jsURL, cssURL string) MountOption {
	return mountOption(func(c *mountConfig) { c.graphiqlJS, c.graphiqlCSS = jsURL, cssURL })
}

// AllowGET turns queries over GET on or off (default on). Off, a GET answers 404
// (unless it asks for GraphiQL). A mutation over GET is always refused with 405.
// Strawberry: allow_queries_via_get.
func AllowGET(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.allowGET = enabled })
}

// WebSocketTransport turns the graphql-transport-ws WebSocket route on or off
// (default on). With it, queries, mutations and subscriptions can run over a WebSocket
// at the path of the mount; a client that does not offer the graphql-transport-ws
// subprotocol is closed with 4406. Strawberry: subscription_protocols.
//
// Security: a WebSocket is not protected by the browser's same-origin policy or by a CORS
// preflight, so it is the one way for a page of another site to send operations
// (mutations included) with the cookies of a logged in user (cross-site WebSocket
// hijacking). The handshake is therefore refused with 403 unless its Origin header is
// absent (a client that is not a browser), is the host of the request, or is allowed by
// [WebSocketAllowedOrigins] or [WebSocketCheckOrigin]. Behind a proxy that rewrites the
// Host header the default refuses your own pages: list their origins with
// [WebSocketAllowedOrigins]. The route does not take [RouteOptions] (a Dependencies
// option does not guard it): authenticate in [OnConnect].
//
// An unbounded connection is also a way to use up a server: see
// [MaxOperationsPerConnection], [WebSocketMaxMessageSize] and [WebSocketWriteTimeout]
// ([SafeLimits] sets the first two; the write timeout has a default).
func WebSocketTransport(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.websocket = enabled })
}

// SSETransport turns graphql-sse (distinct connections mode: text/event-stream over GET
// and POST) on or off (default on). A request whose Accept header prefers
// text/event-stream is answered as an event stream: a "next" event for each result
// and a final "complete". With it off such a request is answered 406.
func SSETransport(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.sse = enabled })
}

// ConnectionInitTimeout is how long a WebSocket client has to send connection_init
// (default 3 s; graphql-ws: connectionInitWaitTimeout). A client that is slower is
// closed with 4408. Zero or less turns the limit off. The time of the [OnConnect]
// callback is not counted: the clock stops when connection_init arrives, and a callback
// that does not return is ended only with the connection.
func ConnectionInitTimeout(d time.Duration) MountOption {
	return mountOption(func(c *mountConfig) { c.initTimeout = d })
}

// OnConnect runs when a WebSocket client sends connection_init (graphql-ws: onConnect),
// with the payload of the message (connectionParams; nil when there is none). Use it
// to authenticate the connection once: returning an error closes the connection with
// 4403 Forbidden (the error is logged at warning level, and not sent to the client), and
// a non-empty ack becomes the payload of connection_ack. conn is the *fastapi.WebSocket
// (its handshake headers, cookies and query are readable), and the context carries the
// payload for the callback. The operations of the connection see the same payload with
// [InitPayloadFromContext].
//
// This is the place to authenticate: the WebSocket route takes no [RouteOptions], so a
// Dependencies option of the mount does not guard it. The callback can also check the
// Origin of the page, for a rule that [WebSocketAllowedOrigins] cannot express:
// conn.Headers().Get("origin"). A callback that panics ends the connection with 1011 and
// the panic goes to the server error layer; its running time is not bounded by
// [ConnectionInitTimeout].
func OnConnect(fn func(ctx context.Context, conn fastapi.HTTPConnection, payload map[string]any) (ack map[string]any, err error)) MountOption {
	return mountOption(func(c *mountConfig) { c.onConnect = fn })
}

// MaxOperationsPerConnection limits the operations that run at once on one WebSocket
// connection (default 0: unlimited; [SafeLimits] sets 32). A subscribe message over the
// limit is answered with an error message for its id (code TOO_MANY_OPERATIONS) and
// does not run; the connection stays open and the client can retry once an operation
// has completed.
func MaxOperationsPerConnection(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.maxOps = n })
}

// WebSocketAllowedOrigins sets the Origin headers that may open the WebSocket route, as
// scheme://host[:port] (compared without regard to case; no path). A handshake without an
// Origin header (a client that is not a browser) and one from the host of the request are
// always allowed, and every origin is with "*" (not for an API that authenticates with
// cookies). Any other origin is refused with 403 before the handshake is accepted. The
// default is the same origin only. It replaces [WebSocketCheckOrigin] and the other way
// round: the last of the two wins. See [WebSocketTransport] for why.
func WebSocketAllowedOrigins(origins ...string) MountOption {
	return mountOption(func(c *mountConfig) { c.checkOrigin = allowedOrigins(origins) })
}

// WebSocketCheckOrigin decides which Origin headers may open the WebSocket route: fn is
// called with the Origin header (empty when there is none, as for a client that is not a
// browser) and the handshake request, and a false answer refuses the handshake with 403
// before it is accepted. It replaces the default (the same origin only) completely, so fn
// decides about an empty Origin and about the host of the request as well. See
// [WebSocketTransport] for why. gorilla/websocket: Upgrader.CheckOrigin.
func WebSocketCheckOrigin(fn func(origin string, r *http.Request) bool) MountOption {
	return mountOption(func(c *mountConfig) { c.checkOrigin = fn })
}

// WebSocketMaxMessageSize limits the size of a message that a client sends over the
// WebSocket, in bytes (a larger one closes the connection with 1009). The default is the
// limit of the server (16 MiB with uvicorn.Run), which also applies before
// connection_init, so a client that has not authenticated can send that much; [SafeLimits]
// sets 1 MiB. Zero keeps the limit of the server, a negative number removes it.
// Uvicorn: ws_max_size.
func WebSocketMaxMessageSize(n int64) MountOption {
	return mountOption(func(c *mountConfig) { c.wsMaxMessage = n })
}

// WebSocketWriteTimeout is how long one message may take to write to a WebSocket client
// (default 30 s). A client that takes more, because it reads nothing, is cut off and its
// operations are cancelled: without the limit such a client would hold the connection,
// its goroutines and the dependency sessions of its operations for as long as the TCP
// connection lasts. Zero or less turns the limit off.
func WebSocketWriteTimeout(d time.Duration) MountOption {
	return mountOption(func(c *mountConfig) { c.writeTimeout = d })
}

// UploadCSRFPrevention makes a multipart upload carry one of the headers
// GraphQL-Require-Preflight, Apollo-Require-Preflight or X-Apollo-Operation-Name
// (default on). A browser cannot send them in a cross-site "simple" request without a
// CORS preflight, so a page of another origin cannot post an upload with the user's
// cookies (Apollo Server: csrfPrevention). JSON posts need no header because
// Content-Type: application/json already forces a preflight.
func UploadCSRFPrevention(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.uploadCSRF = enabled })
}

// Batching lets a POST send an array of operations, at most n of them (default 0:
// off; Apollo Server: allowBatchedHttpRequests). Each operation runs on its own, with
// its own dependency session, and the response is the array of the results in the same
// order, always 200 with application/json.
func Batching(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.batching = n })
}

// APQ turns on Apollo's Automatic Persisted Queries with the cache (default off): a
// client sends the SHA-256 of a query in extensions.persistedQuery, the server
// answers PersistedQueryNotFound for a hash it does not know, and the client then
// sends the query with the hash once. Over GET the hash alone is enough, so the response
// can be cached by a CDN. Apollo Server: persistedQueries.
func APQ(cache APQCache) MountOption {
	return mountOption(func(c *mountConfig) { c.apq = cache })
}

// SDLEndpoint serves the schema as SDL (text/plain, the format of graphql-js
// printSchema) at GET <path>/schema.graphql (default off). The route is not in the
// OpenAPI document, is named graphql_sdl, takes the [RouteOptions] (a Dependencies
// option can require a login) and answers 404 while [Introspection] is off.
// Strawberry: strawberry export-schema; graphql-core: print_schema.
func SDLEndpoint(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.sdlEndpoint = enabled })
}

// RouteOptions passes route options to the GET and POST routes: Tags, Dependencies,
// MaxBodySize, MaxFormFiles and so on. A Dependencies option runs before the GraphQL
// request is read, like a dependency of any route. FastAPI: the parameters of
// include_router / the route decorator.
//
// Warning: the options reach the GET route (queries, the GraphiQL page), the POST route
// (the HTTP transport, graphql-sse included) and the SDL endpoint, but NOT the WebSocket
// route. A login that a Dependencies option requires here is not required to run a
// query, a mutation or a subscription over a WebSocket: authenticate there in
// [OnConnect], or turn the transport off with WebSocketTransport(false).
func RouteOptions(opts ...fastapi.RouteOption) MountOption {
	return mountOption(func(c *mountConfig) { c.routeOpts = append(c.routeOpts, opts...) })
}

// Introspection turns __schema and __type on or off (default on;
// graphql-js: NoSchemaIntrospectionCustomRule). A query that asks for them while it is
// off is a request error (GRAPHQL_VALIDATION_FAILED). Turn it off in production: it also
// turns the GraphiQL page (unless [GraphiQL](true) is given) and the SDL endpoint off.
//
// While it is on, __schema and __type are outside [MaxDepth] (their depth is fixed by the
// schema, not by the query), so a query can ask for the whole schema. With [MaxComplexity]
// set, every root introspection field costs the number of types of the schema, so
// repeating it with aliases is stopped by the limit; without it nothing is counted
// (graphql-js does the same). Off is the safe choice for a public API.
func Introspection(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.introspectionOff = !enabled })
}

// MaxDepth rejects a query nested deeper than n levels (default 0: unlimited).
func MaxDepth(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.limits.MaxDepth = n })
}

// MaxComplexity rejects a query whose cost is above n (default 0: unlimited). A field
// costs 1 (see [Cost]) and its children are multiplied by the size of a list (see
// [ListSizeArg], [DefaultListSize]).
func MaxComplexity(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.limits.MaxComplexity = n })
}

// DefaultListSize is the multiplier of the children of a list field that has no
// [ListSizeArg] (default 1).
func DefaultListSize(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.limits.DefaultListSize = n })
}

// MaxTokens rejects a document with more than n tokens before it is parsed into a
// tree (default 0: unlimited). It bounds the work of a hostile query text.
func MaxTokens(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.limits.MaxTokens = n })
}

// SafeLimits sets MaxTokens, MaxDepth and MaxComplexity to values that suit a public
// API (15000, 12 and 5000), the operations that run at once on one WebSocket connection
// to 32 ([MaxOperationsPerConnection]) and the size of a WebSocket message to 1 MiB
// ([WebSocketMaxMessageSize]), like fastapi.SafeLimits does for the body. An individual
// option given after it replaces its value (and one given before it is replaced).
// Recommended for production, together with Introspection(false).
func SafeLimits() MountOption {
	return mountOption(func(c *mountConfig) {
		l := exec.SafeLimits()
		c.limits.MaxTokens, c.limits.MaxDepth, c.limits.MaxComplexity = l.MaxTokens, l.MaxDepth, l.MaxComplexity
		c.maxOps, c.wsMaxMessage = safeMaxOperations, safeWSMaxMessage
		if l.DefaultListSize != 0 {
			c.limits.DefaultListSize = l.DefaultListSize
		}
	})
}

// MaxParallelism bounds the resolver code that runs at the same time in one operation
// (default 64; 1 runs one at a time, in order).
func MaxParallelism(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.maxPar = n })
}

// DocumentCacheSize is the number of parsed and validated documents kept (default
// 1000; a negative number turns the cache off).
func DocumentCacheSize(n int) MountOption {
	return mountOption(func(c *mountConfig) { c.docCache = n })
}

// MaskErrors hides the message of an error that a resolver returned and that is not a
// *[Error] or an HTTPException, answering "Internal Server Error" instead (default:
// hide unless the App is in debug mode). The error is still reported to the
// server like the 500 of a REST route. Strawberry: MaskErrors.
func MaskErrors(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.maskErrors = &enabled })
}

// WithErrorPresenter sets the function that turns the error of a resolver into the error
// the client sees (Apollo Server: formatError; Strawberry: process_errors). A nil
// result leaves the error to the default mapping.
func WithErrorPresenter(p ErrorPresenter) MountOption {
	return mountOption(func(c *mountConfig) { c.presenter = p })
}

// FieldSpans makes every resolver call a span of its own, below the span of the operation
// (default off). The operation itself is always traced when the App has telemetry (see the
// telemetry package: the span is named "{type} {name}" and has the attributes
// graphql.operation.type and graphql.operation.name); a field that only reads a struct
// member has no span either way, as it runs no code of yours. The span of a field covers the
// call of the resolver, not the wait for a free slot of [MaxParallelism] or the solving of
// its dependencies, and its name is the schema coordinate ("Query.item"). Tracing the
// resolvers costs a span for every call, and a list of 1000 elements whose items have a
// resolver makes 1000 of them, so turn it on to look into a slow operation, not for good.
// An observer that does not implement [TraceObserver] gets no field spans.
func FieldSpans(enabled bool) MountOption {
	return mountOption(func(c *mountConfig) { c.traceFields = enabled })
}

// Mount serves the schema at path on r, an App or a router: a GET route (queries over
// GET), a POST route (JSON, application/graphql and multipart uploads) and, with the
// subscription transport, a WebSocket route (Strawberry:
// strawberry.fastapi.GraphQLRouter; Apollo Server: expressMiddleware).
//
// Unlike App.Mount, which hands a path to another http.Handler, Mount registers API
// routes: they are in the OpenAPI document (as Strawberry's router writes them), and
// the route options of the router, its dependencies, the middleware and the exception
// handlers apply. The resolvers use the providers of the App that is built. Mount does
// not build the schema: fields may be registered after it, and the App's Build reports
// the definition errors. One schema can be mounted several times, for example with
// different limits for a public and an internal path.
//
// The requests follow GraphQL over HTTP (2024 version): a request that cannot be
// executed (malformed, a syntax or validation error) is 400 for a client that accepts
// application/graphql-response+json and 200 with an "errors" list for one that
// accepts only application/json; a request that ran is 200.
//
// The WebSocket route is the exception to "the route options apply": it takes none of the
// [RouteOptions] (so no Dependencies option guards it), and it has its own checks: the Origin
// of the handshake ([WebSocketTransport], [WebSocketAllowedOrigins]) and [OnConnect], where
// a WebSocket client is authenticated. Turn it off with WebSocketTransport(false) if
// subscriptions are not needed.
//
// The names of the WebSocket options follow one rule. [ConnectionInitTimeout],
// [MaxOperationsPerConnection] and [OnConnect] are named after concepts of the
// graphql-ws protocol (connection_init, onConnect), which exists only on a
// WebSocket, so they carry no prefix. [WebSocketMaxMessageSize],
// [WebSocketWriteTimeout], [WebSocketAllowedOrigins], [WebSocketCheckOrigin] and
// [WebSocketTransport] are general names (message size, write timeout, Origin), so
// the prefix tells them from the options of the HTTP routes.
//
// For production set [Introspection](false), [SafeLimits] and fastapi.SafeLimits.
func Mount(r fastapi.Registrar, path string, s *Schema, opts ...MountOption) {
	cfg := defaultMountConfig()
	for _, o := range opts {
		o.applyMount(&cfg)
	}
	b := newBridge(s, cfg.bridgeConfig())
	m := &mount{b: b, s: s, cfg: cfg}
	m.graphiql = newGraphiQL(&m.cfg)
	m.addExport()

	common := append([]fastapi.RouteOption{b.routeOption()}, cfg.routeOpts...)
	fastapi.Get(r, path, m.handleGET, append([]fastapi.RouteOption{
		fastapi.Name("handle_http_get"),
		fastapi.ResponseDescription("The GraphiQL integrated development environment."),
		fastapi.Responses(map[string]fastapi.ResponseSpec{
			"404": {Description: "Not found if GraphiQL or query via GET are not enabled."},
		}),
	}, common...)...)
	fastapi.Post(r, path, m.handlePOST, append([]fastapi.RouteOption{
		fastapi.Name("handle_http_post"),
	}, common...)...)
	if cfg.websocket {
		// The WebSocket route takes the bridge (the operations solve their dependencies in
		// the providers that the route sees), not the RouteOptions: a WebSocket route accepts
		// only a Name and Dependencies. It is not in the OpenAPI document.
		fastapi.WebSocketRoute(r, path, m.serveWebSocket, fastapi.Name("handle_websocket"), b.routeOption())
	}
	m.mountSDL(r, path)
}

// NewRouter returns a router with the schema mounted at "" (Strawberry:
// GraphQLRouter). Include it with a prefix:
//
//	app.IncludeRouter(graphql.NewRouter(s), fastapi.Prefix("/graphql"))
func NewRouter(s *Schema, opts ...MountOption) *fastapi.APIRouter {
	r := fastapi.NewRouter()
	Mount(r, "", s, opts...)
	return r
}
