package core

import (
	"maps"
	"reflect"
	"slices"

	"github.com/shibuiwilliam/fastapi-go/core/di"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/openapi"
)

// Option levels.
//
// FastAPI accepts many of the same keyword arguments on FastAPI(), APIRouter(),
// include_router() and the path-operation decorators. FastAPI Go models each level
// as its own sealed interface, so passing an option to a level that does not
// accept it is a compile-time error. An option that is valid at several levels is
// a single value whose type implements several of these interfaces (see Option,
// GroupOption and DocOption).

// AppOption configures an App (keyword arguments of FastAPI()).
type AppOption interface{ applyApp(c *appConfig) }

// RouterOption configures an APIRouter (keyword arguments of APIRouter()).
type RouterOption interface{ applyRouter(c *routerConfig) }

// RouteOption configures a single path operation (keyword arguments of
// @app.get() and friends, and of add_api_route()).
type RouteOption interface{ applyRoute(c *routeConfig) }

// IncludeOption configures one inclusion of a router (keyword arguments of
// include_router()).
type IncludeOption interface{ applyInclude(c *includeConfig) }

// Option is accepted at every level: New, NewRouter, IncludeRouter and route
// registration. Values from several levels are merged with FastAPI's rules
// (docs/reference/fastapi-core.md §2).
type Option interface {
	AppOption
	RouterOption
	RouteOption
	IncludeOption
}

// GroupOption is accepted by NewRouter and IncludeRouter.
type GroupOption interface {
	RouterOption
	IncludeOption
}

// DocOption is accepted by New (OpenAPI info) and by route registration
// (OpenAPI operation).
type DocOption interface {
	AppOption
	RouteOption
}

// ---------------------------------------------------------------------------
// Configuration records (unexported; filled in by the options).

// commonConfig holds the settings that exist at every level.
type commonConfig struct {
	tags         []string
	dependencies []di.Dependency
	responses    map[string]ResponseSpec
	// responseOrder lists the keys of responses in insertion order, as a Python
	// dict ({**app, **router, **include, **child, **route}) keeps them: a key set
	// again by a more specific level keeps its first position. Use setResponse and
	// responseKeys; a commonConfig built without an order (a map literal in a test)
	// falls back to the sorted keys.
	responseOrder        []string
	callbacks            []*APIRouter
	generateUniqueID     func(rc RouteContext) string
	responseClass        reflect.Type
	deprecated           *bool
	includeInSchema      *bool
	strictContentType    *bool
	parallelDependencies *bool
	maxBodySize          *int64
	maxFormFields        *int
	maxFormFiles         *int
	maxFormPartSize      *int64
}

type groupConfig struct {
	prefix string
}

type docConfig struct {
	summary     string
	description string
}

type appConfig struct {
	common                     commonConfig
	doc                        docConfig
	title                      string
	version                    string
	termsOfService             string
	openAPIURL                 string
	docsURL                    string
	redocURL                   string
	swaggerUIOAuth2RedirectURL string
	swaggerUIInitOAuth         map[string]any
	swaggerUIParameters        map[string]any
	debug                      bool
	backgroundWorkers          int
	// instr observes the requests (the Telemetry option); nil when there is none.
	instr                      Instrumentation
	redirectSlashes            bool
	rootPathInServers          bool
	separateInputOutputSchemas bool
	lifespan                   LifespanFunc
	// OpenAPI info and servers (FastAPI: contact, license_info, servers,
	// openapi_tags, openapi_external_docs). The App owns copies.
	contact      *openapi.Contact
	license      *openapi.License
	servers      []openapi.Server
	openAPITags  []openapi.Tag
	externalDocs *openapi.ExternalDocumentation
	// webhooks is the router given to Webhooks, or nil.
	webhooks *APIRouter
}

type routerConfig struct {
	common commonConfig
	group  groupConfig
	// lifespan is the router lifespan (APIRouter(lifespan=)); see lifespan.go.
	lifespan LifespanFunc
}

type includeConfig struct {
	common commonConfig
	group  groupConfig
}

type routeConfig struct {
	common              commonConfig
	doc                 docConfig
	name                string
	operationID         string
	status              int
	responseDescription string
	openAPIExtra        map[string]any
	// paramExamples and bodyExamples are the openapi_examples of parameters and of
	// the body (ParameterExamples, BodyExamples).
	paramExamples   []paramExamples
	bodyExamples    *openapi.Map[*openapi.Example]
	responseModel   reflect.Type
	excludeUnset    bool
	excludeDefaults bool
	excludeNone     bool
	include         []string
	exclude         []string
	// ext is the extension input set of the route (WithExtInputs, export_ext.go).
	ext *ExtInputs
}

// ---------------------------------------------------------------------------
// Option implementations.

type commonOption func(c *commonConfig)

func (o commonOption) applyApp(c *appConfig)         { o(&c.common) }
func (o commonOption) applyRouter(c *routerConfig)   { o(&c.common) }
func (o commonOption) applyRoute(c *routeConfig)     { o(&c.common) }
func (o commonOption) applyInclude(c *includeConfig) { o(&c.common) }

type groupOption func(c *groupConfig)

func (o groupOption) applyRouter(c *routerConfig)   { o(&c.group) }
func (o groupOption) applyInclude(c *includeConfig) { o(&c.group) }

type docOption func(c *docConfig)

func (o docOption) applyApp(c *appConfig)     { o(&c.doc) }
func (o docOption) applyRoute(c *routeConfig) { o(&c.doc) }

type appOption func(c *appConfig)

func (o appOption) applyApp(c *appConfig) { o(c) }

type routeOption func(c *routeConfig)

func (o routeOption) applyRoute(c *routeConfig) { o(c) }

func ptr[T any](v T) *T { return &v }

// ---------------------------------------------------------------------------
// Options valid at every level (Option).

// Tags adds OpenAPI tags (FastAPI: tags=). Tags from the app, the parent router,
// the include call, the router and the route are concatenated in that order.
// FastAPI() has no tags parameter; at app level FastAPI Go applies the tags to
// every route of the app (an extension).
func Tags(tags ...string) Option {
	return commonOption(func(c *commonConfig) { c.tags = append(c.tags, tags...) })
}

// Dependencies adds dependencies that run for their side effects only and whose
// values are not passed to the handler (FastAPI: dependencies=[Depends(...)]).
// They run in the order app, parent router, include, router, route.
func Dependencies(deps ...di.Dependency) Option {
	return commonOption(func(c *commonConfig) { c.dependencies = append(c.dependencies, deps...) })
}

// Responses documents additional responses (FastAPI: responses=). Keys are a
// status code ("404"), a range ("4XX") or "default". More specific levels win
// on key clashes. To order the responses as you like, call Responses once per key:
// the keys of one call are sorted, while the calls are applied in order.
//
// A Go map has no order, so the keys of one call are taken in sorted order; the
// responses of the levels (App, router, include, route) are ordered outermost
// first, and a key that an inner level sets again keeps its position, as in the
// dict merge of FastAPI. The OpenAPI document lists the responses in that order.
func Responses(m map[string]ResponseSpec) Option {
	return commonOption(func(c *commonConfig) {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			c.setResponse(k, m[k])
		}
	})
}

// setResponse sets the response for key, keeping the position of a key that was
// already set.
func (c *commonConfig) setResponse(key string, spec ResponseSpec) {
	if c.responses == nil {
		c.responses = map[string]ResponseSpec{}
	}
	if _, ok := c.responses[key]; !ok {
		c.responseOrder = append(c.responseOrder, key)
	}
	c.responses[key] = spec
}

// responseKeys returns the keys of responses in insertion order.
func (c commonConfig) responseKeys() []string {
	if len(c.responseOrder) == len(c.responses) {
		return c.responseOrder
	}
	return slices.Sorted(maps.Keys(c.responses))
}

// ResponseSpec is one entry of Responses (FastAPI: the value of a responses=
// dict entry).
type ResponseSpec struct {
	// Description is the OpenAPI response description.
	Description string
	// Model is the type documented as the response body, for example
	// reflect.TypeFor[Message](). It is used for OpenAPI only.
	Model reflect.Type
	// Content is deep-merged into the OpenAPI "content" object, keyed by media type.
	Content map[string]any
	// Extra is deep-merged into the OpenAPI response object (headers, links, ...).
	Extra map[string]any
}

// Callbacks documents OpenAPI callbacks with the routes of the given routers
// (FastAPI: callbacks=).
func Callbacks(routers ...*APIRouter) Option {
	return commonOption(func(c *commonConfig) { c.callbacks = append(c.callbacks, routers...) })
}

// Deprecated marks operations as deprecated (FastAPI: deprecated=). Levels are
// combined with OR.
func Deprecated(deprecated bool) Option {
	return commonOption(func(c *commonConfig) { c.deprecated = ptr(deprecated) })
}

// IncludeInSchema controls whether operations appear in OpenAPI (FastAPI:
// include_in_schema=). Levels are combined with AND.
func IncludeInSchema(include bool) Option {
	return commonOption(func(c *commonConfig) { c.includeInSchema = ptr(include) })
}

// StrictContentType controls whether a body without a Content-Type header is
// parsed as JSON (FastAPI: strict_content_type=, default true). FastAPI's
// include_router has no such parameter; FastAPI Go accepts it there too and
// places it in the same precedence slot that FastAPI uses internally.
func StrictContentType(strict bool) Option {
	return commonOption(func(c *commonConfig) { c.strictContentType = ptr(strict) })
}

// MaxBodySize limits the request body size in bytes (FastAPI: max_body_size=). It is
// accepted by New, NewRouter, IncludeRouter and the routes (AddRoute included); the
// innermost one that is set wins, a mounted App inherits the one of its parent, and 0
// allows only an empty body. Without it the size is not limited.
//
// The limit is the whole body, counted as it is read (all the files and fields of a
// multipart form together) whatever Content-Length says. A read that goes over it fails
// with an error that is an *http.MaxBytesError and an HTTPException(413), which the
// exception layer answers with 413 {"detail":"Content Too Large"}; it works for
// Request.BodyBytes, Stream, FormData and the body of the *http.Request. A declared
// Content-Length above the limit is rejected before the body is read, and when the
// response starts, whatever the handler wrote, it is replaced by the plain text
// "Content Too Large" (413), as in FastAPI.
func MaxBodySize(n int64) Option {
	return commonOption(func(c *commonConfig) { c.maxBodySize = ptr(n) })
}

// MaxFormFields limits the number of non-file form fields (FastAPI:
// form_limits={"max_fields": n}). Each form limit is inherited independently.
func MaxFormFields(n int) Option {
	return commonOption(func(c *commonConfig) { c.maxFormFields = ptr(n) })
}

// MaxFormFiles limits the number of uploaded files (FastAPI:
// form_limits={"max_files": n}).
func MaxFormFiles(n int) Option {
	return commonOption(func(c *commonConfig) { c.maxFormFiles = ptr(n) })
}

// MaxFormPartSize limits the size of one multipart part in bytes (FastAPI:
// form_limits={"max_part_size": n}).
func MaxFormPartSize(n int64) Option {
	return commonOption(func(c *commonConfig) { c.maxFormPartSize = ptr(n) })
}

// The values SafeLimits sets, for what the App does not set itself.
const (
	safeMaxBodySize     = 100 << 20 // 100 MiB
	safeMaxFormFiles    = 100
	safeMaxFormFields   = 1000
	safeMaxFormPartSize = 1 << 20 // 1 MiB
)

// SafeLimits sets request limits that suit a public Go server, for the ones that the App
// does not set itself (FastAPI Go extension; FastAPI has no such option). Without it the
// defaults stay FastAPI's: no limit on the body, and Starlette's 1000 files, 1000 fields and
// 1 MiB per text part for a form.
//
// What it sets, and what each value protects:
//
//   - MaxBodySize 100 MiB: the whole body of every route, files and fields together
//     (the only limit on the size of an uploaded file, which has no limit of its own).
//     An over-limit Content-Length is answered with 413 "Content Too Large" and a body that
//     grows over it while it is read with 413 {"detail":"Content Too Large"}. A route or a
//     router that expects larger bodies sets its own MaxBodySize.
//   - MaxFormFiles 100 (Starlette: 1000): an uploaded file is spooled, in memory up to 1 MiB
//     and then in a temporary file that holds an open file descriptor until the request
//     ends, and the form is parsed before the dependencies run, so even an unauthenticated
//     client makes the server hold up to this many descriptors per request (with files
//     larger than 1 MiB); 1000 is the whole default descriptor limit of a typical Linux
//     process. More files is 400 "Too many files. Maximum number of files is 100.".
//   - MaxFormFields 1000 (the same as Starlette, made explicit): the number of non-file
//     fields of a form, which bounds the CPU and memory of parsing a form of tiny fields.
//     More is 400 "Too many fields. Maximum number of fields is 1000.".
//   - MaxFormPartSize 1 MiB (the same as Starlette, made explicit): the size of one text
//     part of a form, which is held in memory. More is 400 "Part exceeded maximum size of
//     1024KB.". It does not apply to files.
//
// 100 MiB is a limit for uploads. A JSON or urlencoded body is read into memory whole, so
// the same value is also what one request may make the server buffer: 100 concurrent
// requests are up to 10 GiB. A route or router that does not take uploads should set a
// small MaxBodySize of its own (a JSON API: a few hundred KiB at most), and a server that
// holds many connections should do so as the rule, not the exception.
//
// To go back to no practical limit after SafeLimits, write MaxBodySize(math.MaxInt64) at
// the App level (0 allows only an empty body and a negative value is a Build error; there
// is no "unset"). The same goes for the form limits: give a large value.
//
// A limit that the App sets itself (MaxBodySize, MaxFormFiles, MaxFormFields,
// MaxFormPartSize given to New, in any order relative to SafeLimits) is kept, a router, an
// include or a route that sets one overrides it as usual, and a mounted App inherits the
// body limit. Only the App level is affected: a form limit of a router or a route is
// resolved from its own settings, then the App's.
func SafeLimits() AppOption {
	return appOption(func(c *appConfig) {
		// The options are applied in order and a limit option assigns unconditionally, so
		// filling in only what is unset keeps an earlier setting, and a later one replaces
		// the value set here.
		cm := &c.common
		if cm.maxBodySize == nil {
			cm.maxBodySize = ptr(int64(safeMaxBodySize))
		}
		if cm.maxFormFiles == nil {
			cm.maxFormFiles = ptr(safeMaxFormFiles)
		}
		if cm.maxFormFields == nil {
			cm.maxFormFields = ptr(safeMaxFormFields)
		}
		if cm.maxFormPartSize == nil {
			cm.maxFormPartSize = ptr(int64(safeMaxFormPartSize))
		}
	})
}

// ResponseClass selects the response class R (FastAPI: response_class= on a
// route, default_response_class= elsewhere). The class decides how a handler
// result that is not a Responder is rendered and which media type OpenAPI
// documents. For example ResponseClass[HTMLResponse]() renders a string result
// as text/html, and ResponseClass[EventSourceResponse]() streams an iter.Seq
// result as Server-Sent Events.
func ResponseClass[R responses.ResponseClassType]() Option {
	t := reflect.TypeFor[R]()
	return commonOption(func(c *commonConfig) { c.responseClass = t })
}

// GenerateUniqueID replaces the operationId generator (FastAPI:
// generate_unique_id_function=).
func GenerateUniqueID(fn func(rc RouteContext) string) Option {
	return commonOption(func(c *commonConfig) { c.generateUniqueID = fn })
}

// ParallelDependencies resolves independent sibling dependencies concurrently
// (a FastAPI Go extension; FastAPI resolves them one after the other, which stays
// the default). The response, the 422 details, the error that is
// reported (the first failure in declaration order) and the order of the cleanups
// are those of the sequential order; what changes is that the providers of
// siblings overlap in time, so their side effects have no fixed order, and a
// sibling after a failed one may already have run (its context is cancelled and it
// is cleaned up). Dependencies that use the shared *Response or *BackgroundTasks,
// a nocache use, and limited (ProvideMaxConcurrency) dependencies with a Cleanup keep
// their place in the sequence. Request.State is safe for concurrent use; code that
// touches other state shared by the request (your own variables) must synchronize
// it. It pays off when the
// dependencies wait for I/O; for dependencies that only compute, the goroutines
// cost more than they save. See docs/design/api.md §5.2.6.
//
// Risk of opting in for the whole App: the providers of siblings run in separate
// goroutines, so a provider that takes a *Request must not call BodyBytes, FormData
// or JSON, and the values that two of them put into Request.State are visible to the
// request in no fixed order. Prefer marking the I/O-bound providers that do not share
// request state with Concurrent(true). The
// context a provider gets lives as long as the request; only an earlier sibling's
// failure cancels it. ParallelDependencies(false) does not turn off the providers that
// are Concurrent: they overlap when the route option is false too.
func ParallelDependencies(enabled bool) Option {
	return commonOption(func(c *commonConfig) { c.parallelDependencies = ptr(enabled) })
}

// ---------------------------------------------------------------------------
// Options for routers and includes (GroupOption).

// Prefix sets a path prefix (FastAPI: APIRouter(prefix=), include_router(prefix=)).
// It must start with "/" and must not end with "/".
func Prefix(prefix string) GroupOption {
	return groupOption(func(c *groupConfig) { c.prefix = prefix })
}

// ---------------------------------------------------------------------------
// Options for the app and routes (DocOption).

// Summary sets the OpenAPI info summary (on New) or the operation summary (on a
// route). The default operation summary is derived from the route name
// ("read_item" -> "Read Item").
func Summary(s string) DocOption {
	return docOption(func(c *docConfig) { c.summary = s })
}

// Description sets the OpenAPI info description (on New) or the operation
// description (on a route). Go has no docstrings, so there is no implicit
// operation description. As in FastAPI, an operation description stops at the first
// form feed ("\f") and is stripped.
func Description(s string) DocOption {
	return docOption(func(c *docConfig) { c.description = s })
}

// ---------------------------------------------------------------------------
// App-only options (AppOption).

// Title sets the OpenAPI info title (FastAPI: title=, default "FastAPI").
func Title(title string) AppOption {
	return appOption(func(c *appConfig) { c.title = title })
}

// Version sets the OpenAPI info version (FastAPI: version=, default "0.1.0").
func Version(version string) AppOption {
	return appOption(func(c *appConfig) { c.version = version })
}

// TermsOfService sets the OpenAPI info termsOfService (FastAPI: terms_of_service=).
func TermsOfService(url string) AppOption {
	return appOption(func(c *appConfig) { c.termsOfService = url })
}

// OpenAPIURL sets the path of the OpenAPI document (FastAPI: openapi_url=,
// default "/openapi.json"). An empty string disables the document and the docs
// pages.
func OpenAPIURL(path string) AppOption {
	return appOption(func(c *appConfig) { c.openAPIURL = path })
}

// DocsURL sets the Swagger UI path (FastAPI: docs_url=, default "/docs"). An
// empty string disables it.
func DocsURL(path string) AppOption {
	return appOption(func(c *appConfig) { c.docsURL = path })
}

// RedocURL sets the ReDoc path (FastAPI: redoc_url=, default "/redoc"). An empty
// string disables it.
func RedocURL(path string) AppOption {
	return appOption(func(c *appConfig) { c.redocURL = path })
}

// SwaggerUIOAuth2RedirectURL sets the OAuth2 redirect page path (FastAPI:
// swagger_ui_oauth2_redirect_url=, default "/docs/oauth2-redirect").
func SwaggerUIOAuth2RedirectURL(path string) AppOption {
	return appOption(func(c *appConfig) { c.swaggerUIOAuth2RedirectURL = path })
}

// SwaggerUIInitOAuth passes initOAuth settings to Swagger UI (FastAPI:
// swagger_ui_init_oauth=). The values are written into the page as HTML-safe JSON (see
// SwaggerUIHTML); a value that cannot be written as JSON is a Build error.
func SwaggerUIInitOAuth(m map[string]any) AppOption {
	return appOption(func(c *appConfig) { c.swaggerUIInitOAuth = m })
}

// SwaggerUIParameters overrides Swagger UI parameters (FastAPI:
// swagger_ui_parameters=). They are merged over SwaggerUIDefaultParameters: a default that
// is given keeps its place in the page, the other keys follow in sorted order (a Go map has
// no order; give an *openapi.Map[any] as a value to order its members). The values are
// written into the page as HTML-safe JSON (see SwaggerUIHTML); a value that cannot be
// written as JSON is a Build error.
func SwaggerUIParameters(m map[string]any) AppOption {
	return appOption(func(c *appConfig) { c.swaggerUIParameters = m })
}

// Debug enables debug mode (FastAPI: debug=): unhandled errors render a
// traceback page instead of a plain 500, a failed Build is shown to the client,
// and Startup logs the route table. It is for development only: the pages expose
// the panic value, file paths and source code, so never enable it in production.
// See App.Debug for the details.
func Debug(debug bool) AppOption {
	return appOption(func(c *appConfig) { c.debug = debug })
}

// BackgroundWorkers limits how many BackgroundTasks lists run at the same time (FastAPI
// Go extension; FastAPI runs every task as soon as its response is sent, without a
// limit). The tasks of one response still run one after the other, in the order they
// were added; the limit is on the number of responses whose tasks are running. A
// response that finds all n workers busy waits for a free one, so its tasks, and the
// request-scoped cleanups of its dependencies, run later. Shutdown waits for the queued
// ones as well, and when the wait is given up the tasks still queued start with an
// already cancelled context. Only task lists are limited: the cleanups of a request
// that has no background tasks (dependencies with yield) are never queued behind them.
// n <= 0 means no limit, which is the default.
func BackgroundWorkers(n int) AppOption {
	return appOption(func(c *appConfig) { c.backgroundWorkers = n })
}

// RedirectSlashes controls the 307 redirect between "/path" and "/path/"
// (Starlette: redirect_slashes=, default true).
func RedirectSlashes(enabled bool) AppOption {
	return appOption(func(c *appConfig) { c.redirectSlashes = enabled })
}

// RootPathInServers controls whether the request root_path is prepended to the
// OpenAPI servers list (FastAPI: root_path_in_servers=, default true).
func RootPathInServers(enabled bool) AppOption {
	return appOption(func(c *appConfig) { c.rootPathInServers = enabled })
}

// SeparateInputOutputSchemas controls the -Input/-Output schema split (FastAPI:
// separate_input_output_schemas=, default true).
func SeparateInputOutputSchemas(enabled bool) AppOption {
	return appOption(func(c *appConfig) { c.separateInputOutputSchemas = enabled })
}

// Contact sets the OpenAPI info contact (FastAPI: contact=).
func Contact(c openapi.Contact) AppOption {
	return appOption(func(cfg *appConfig) { cfg.contact = &c })
}

// License sets the OpenAPI info license (FastAPI: license_info=).
func License(l openapi.License) AppOption {
	return appOption(func(cfg *appConfig) { cfg.license = &l })
}

// Servers appends OpenAPI servers (FastAPI: servers=). Repeated calls append.
func Servers(servers ...openapi.Server) AppOption {
	return appOption(func(c *appConfig) { c.servers = append(c.servers, servers...) })
}

// OpenAPITags appends OpenAPI tag metadata (FastAPI: openapi_tags=). The order
// given here is the order in the document. Repeated calls append.
func OpenAPITags(tags ...openapi.Tag) AppOption {
	return appOption(func(c *appConfig) { c.openAPITags = append(c.openAPITags, tags...) })
}

// OpenAPIExternalDocs sets the OpenAPI top-level externalDocs (FastAPI:
// openapi_external_docs=).
func OpenAPIExternalDocs(d openapi.ExternalDocumentation) AppOption {
	return appOption(func(c *appConfig) { c.externalDocs = &d })
}

// Webhooks makes r the router whose routes are documented as OpenAPI webhooks
// (FastAPI: webhooks=). Without it the App creates its own router, available
// from App.Webhooks.
func Webhooks(r *APIRouter) AppOption {
	return appOption(func(c *appConfig) { c.webhooks = r })
}

// ---------------------------------------------------------------------------
// Route-only options (RouteOption).

// Name sets the route name used for url_path_for and for the default summary
// and operationId (FastAPI: name=). Without it the name is derived from the
// handler's function name ("readItem" -> "read_item"). Use it for closures.
func Name(name string) RouteOption {
	return routeOption(func(c *routeConfig) { c.name = name })
}

// OperationID sets the OpenAPI operationId (FastAPI: operation_id=).
func OperationID(id string) RouteOption {
	return routeOption(func(c *routeConfig) { c.operationID = id })
}

// Status sets the default response status code (FastAPI: status_code=). Use the
// net/http constants, for example Status(http.StatusCreated).
func Status(code int) RouteOption {
	return routeOption(func(c *routeConfig) { c.status = code })
}

// ResponseDescription sets the description of the success response (FastAPI:
// response_description=, default "Successful Response").
func ResponseDescription(s string) RouteOption {
	return routeOption(func(c *routeConfig) { c.responseDescription = s })
}

// OpenAPIExtra is deep-merged into the OpenAPI operation (FastAPI: openapi_extra=):
// dicts are merged recursively, lists are concatenated and any other value replaces.
// The keys of a Go map are taken in sorted order; give an *openapi.Map[any] as a value
// to control the order of the keys in the document.
func OpenAPIExtra(m map[string]any) RouteOption {
	return routeOption(func(c *routeConfig) { c.openAPIExtra = m })
}

type paramExamples struct {
	in       openapi.ParameterIn
	name     string
	examples *openapi.Map[*openapi.Example]
}

// ParameterExamples documents named examples of a path, query, header or cookie
// parameter (FastAPI: openapi_examples= of Path(), Query(), Header() and Cookie()). The
// parameter is found by its location and its external name, the one in the OpenAPI
// document ("x-token" for a header). The examples appear as the parameter's "examples"
// in the order of the map. A parameter that comes from a dependency or a param model
// member is found the same way. FastAPI Go has no struct tag for this: the examples are
// given with this option, next to the route.
func ParameterExamples(in openapi.ParameterIn, name string, examples *openapi.Map[*openapi.Example]) RouteOption {
	return routeOption(func(c *routeConfig) {
		c.paramExamples = append(c.paramExamples, paramExamples{in: in, name: name, examples: examples})
	})
}

// BodyExamples documents named examples of the request body (FastAPI: openapi_examples=
// of Body()). They appear as the "examples" of the body's media type, and only when the
// body is a single field: FastAPI builds a new field for an embedded body and loses them.
func BodyExamples(examples *openapi.Map[*openapi.Example]) RouteOption {
	return routeOption(func(c *routeConfig) { c.bodyExamples = examples })
}

// ResponseModel declares T as the response model when it differs from the
// handler's Out type, for example when Out is any or a Responder (FastAPI:
// response_model=). The result is validated and filtered through T.
func ResponseModel[T any]() RouteOption {
	t := reflect.TypeFor[T]()
	return routeOption(func(c *routeConfig) { c.responseModel = t })
}

// ResponseModelExcludeUnset omits fields that were never set (FastAPI:
// response_model_exclude_unset=). Unset tracking needs Opt[T] fields.
func ResponseModelExcludeUnset(enabled bool) RouteOption {
	return routeOption(func(c *routeConfig) { c.excludeUnset = enabled })
}

// ResponseModelExcludeDefaults omits fields equal to their default (FastAPI:
// response_model_exclude_defaults=).
func ResponseModelExcludeDefaults(enabled bool) RouteOption {
	return routeOption(func(c *routeConfig) { c.excludeDefaults = enabled })
}

// ResponseModelExcludeNone omits fields whose value is null (FastAPI:
// response_model_exclude_none=).
func ResponseModelExcludeNone(enabled bool) RouteOption {
	return routeOption(func(c *routeConfig) { c.excludeNone = enabled })
}

// ResponseModelInclude keeps only the listed fields (FastAPI:
// response_model_include=). Nested fields use dotted JSON names ("owner.name").
func ResponseModelInclude(fields ...string) RouteOption {
	return routeOption(func(c *routeConfig) { c.include = append(c.include, fields...) })
}

// ResponseModelExclude drops the listed fields (FastAPI: response_model_exclude=).
func ResponseModelExclude(fields ...string) RouteOption {
	return routeOption(func(c *routeConfig) { c.exclude = append(c.exclude, fields...) })
}

// RouteContext is the effective, merged view of one route after all router and
// include levels are applied (FastAPI: fastapi.routing.RouteContext). It is
// passed to GenerateUniqueID and returned by App.Routes.
type RouteContext struct {
	// Name is the route name: the Name option, or the snake_case handler name.
	Name string
	// Path is the full path as written, with convertors
	// ("/files/{file_path:path}"), after the router and include prefixes.
	Path string
	// PathFormat is Path with the convertors removed ("/files/{file_path}"). The
	// default operationId is derived from it.
	PathFormat string
	// Methods are the upper-case HTTP methods; the first one gives the default
	// operationId. Empty for a WebSocket route.
	Methods []string
	// Tags are the tags of every level, outermost first.
	Tags []string
	// OperationID is the effective operationId. GenerateUniqueID functions receive
	// it empty: they are called only when none was given with the OperationID
	// option.
	OperationID string
	// Summary is the summary given with the Summary option, or empty when the
	// default derived from Name applies.
	Summary string
	// Deprecated is true if the route, its router, an include call or the App
	// marked it deprecated (the levels are OR-ed).
	Deprecated bool
	// IncludeInSchema is false if any level excluded the route from the OpenAPI
	// document (the levels are AND-ed).
	IncludeInSchema bool
}
