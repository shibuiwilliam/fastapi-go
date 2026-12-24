package graphql

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The parsing of GraphQL over HTTP requests (docs/design/graphql.md 8.6.2 and 8.6.3):
// the parameters of GET and POST, the Accept header, and the map of a multipart upload.
// The functions are pure so that they can be fuzzed; the wording of the messages
// follows graphql-http.

// httpError is a failure of the HTTP request itself (as opposed to a GraphQL request
// error): it is answered with its status and {"errors":[{"message":...}]}.
type httpError struct {
	status int
	msg    string
	header http.Header
}

func (e *httpError) Error() string { return e.msg }

func badRequest(msg string) *httpError { return &httpError{status: http.StatusBadRequest, msg: msg} }

// gqlParams are the parameters of one GraphQL request.
type gqlParams struct {
	query string
	// hasQuery reports that the request carries a query text (GET: a non-empty "query").
	hasQuery      bool
	operationName string
	// variables is a *jsonx.Object, or nil.
	variables  any
	extensions *jsonx.Object
}

// parseGetParams reads the query string of a GET (an empty parameter is "not given").
// A parameter that is given twice is refused: Starlette's QueryParams (which Strawberry
// reads) answers with the last value, url.Values with the first, and a proxy or a WAF in
// front may pick either, so the request would mean different things to different parties.
func parseGetParams(q url.Values) (gqlParams, *httpError) {
	for _, name := range [...]string{"query", "operationName", "variables", "extensions"} {
		if len(q[name]) > 1 {
			return gqlParams{}, badRequest("Duplicate parameter " + name)
		}
	}
	p := gqlParams{query: q.Get("query"), operationName: q.Get("operationName")}
	p.hasQuery = p.query != ""
	if s := q.Get("variables"); s != "" {
		o, herr := jsonObjectParam(s, "Invalid variables")
		if herr != nil {
			return p, herr
		}
		if o != nil {
			p.variables = o
		}
	}
	if s := q.Get("extensions"); s != "" {
		o, herr := jsonObjectParam(s, "Invalid extensions")
		if herr != nil {
			return p, herr
		}
		p.extensions = o
	}
	return p, nil
}

// jsonObjectParam parses s, which must be a JSON object or null (nil result).
func jsonObjectParam(s, msg string) (*jsonx.Object, *httpError) {
	v, err := jsonx.ParseOrdered([]byte(s))
	if err != nil {
		return nil, badRequest(msg)
	}
	switch o := v.(type) {
	case nil:
		return nil, nil
	case *jsonx.Object:
		return o, nil
	}
	return nil, badRequest(msg)
}

// parseJSONBody parses a request body (or the "operations" of a multipart request).
func parseJSONBody(data []byte) (any, *httpError) {
	v, err := jsonx.ParseOrdered(data)
	if err != nil {
		return nil, badRequest("Unparsable JSON body")
	}
	return v, nil
}

// decodeOperations accepts the parsed body: one object, or with batching an array of
// at most batching elements.
func decodeOperations(v any, batching int) (ops []any, batch bool, herr *httpError) {
	switch b := v.(type) {
	case *jsonx.Object:
		return []any{b}, false, nil
	case []any:
		if batching <= 0 {
			break
		}
		if len(b) == 0 {
			return nil, false, badRequest("The batch must not be empty")
		}
		if len(b) > batching {
			return nil, false, badRequest(fmt.Sprintf("Too many operations in the batch (the maximum is %d)", batching))
		}
		return b, true, nil
	}
	return nil, false, badRequest("JSON body must be an object")
}

// paramsFromValue reads the parameters of one operation of a JSON body. A missing or
// null query is not an error here: an APQ request has none, and the caller reports
// "Missing query" when that applies.
func paramsFromValue(v any) (gqlParams, *httpError) {
	o, ok := v.(*jsonx.Object)
	if !ok {
		return gqlParams{}, badRequest("JSON body must be an object")
	}
	var p gqlParams
	if q, _ := o.Get("query"); q != nil {
		s, ok := q.(string)
		if !ok {
			return p, badRequest("Invalid query")
		}
		p.query, p.hasQuery = s, true
	}
	if n, _ := o.Get("operationName"); n != nil {
		s, ok := n.(string)
		if !ok {
			return p, badRequest("Invalid operationName")
		}
		p.operationName = s
	}
	if vars, _ := o.Get("variables"); vars != nil {
		vo, ok := vars.(*jsonx.Object)
		if !ok {
			return p, badRequest("Invalid variables")
		}
		p.variables = vo
	}
	if ext, _ := o.Get("extensions"); ext != nil {
		eo, ok := ext.(*jsonx.Object)
		if !ok {
			return p, badRequest("Invalid extensions")
		}
		p.extensions = eo
	}
	return p, nil
}

// ---- Accept ---------------------------------------------------------------------

type mediaType int

const (
	mediaNone    mediaType = iota // nothing the server can produce is acceptable: 406
	mediaJSON                     // application/json
	mediaGraphQL                  // application/graphql-response+json
	mediaSSE                      // text/event-stream (graphql-sse)
)

const (
	mimeJSON    = "application/json"
	mimeGraphQL = "application/graphql-response+json"
	mimeSSE     = "text/event-stream"
	mimeHTML    = "text/html"
)

type acceptRange struct {
	typ, sub string
	q        float64
}

// parseAccept reads the media ranges of an Accept header; a range that is not
// type/subtype is dropped, a q that is not a number counts as 1.
func parseAccept(h string) []acceptRange {
	var out []acceptRange
	for part := range strings.SplitSeq(h, ",") {
		media, params, _ := strings.Cut(part, ";")
		typ, sub, ok := strings.Cut(strings.ToLower(strings.TrimSpace(media)), "/")
		if !ok || typ == "" || sub == "" {
			continue
		}
		r := acceptRange{typ: typ, sub: sub, q: 1}
		for param := range strings.SplitSeq(params, ";") {
			name, val, ok := strings.Cut(param, "=")
			if ok && strings.EqualFold(strings.TrimSpace(name), "q") {
				if q, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil {
					r.q = min(max(q, 0), 1)
				}
				break
			}
		}
		out = append(out, r)
	}
	return out
}

// qOf is the quality of typ/sub: that of the most specific range that matches it
// (exact, then type/*, then */*), 0 when none does. With exactOnly only a range that
// names the type counts.
func qOf(rs []acceptRange, typ, sub string, exactOnly bool) float64 {
	best, spec := 0.0, -1
	for _, r := range rs {
		s := -1
		switch {
		case r.typ == typ && r.sub == sub:
			s = 2
		case !exactOnly && r.typ == typ && r.sub == "*":
			s = 1
		case !exactOnly && r.typ == "*" && r.sub == "*":
			s = 0
		}
		if s > spec {
			best, spec = r.q, s
		}
	}
	return best
}

// chooseMedia picks the media type of the response (docs/design/graphql.md 8.6.2):
// application/graphql-response+json only when the client names it and prefers it to
// application/json at least as much, application/json for everything that accepts it
// (a wildcard included, and a request without Accept), graphql-sse when the client
// names text/event-stream and likes it at least as much as the others (and the
// transport serves it).
func chooseMedia(accept string, sse bool) mediaType {
	if strings.TrimSpace(accept) == "" {
		return mediaJSON
	}
	rs := parseAccept(accept)
	qGR := qOf(rs, "application", "graphql-response+json", true)
	qJSON := qOf(rs, "application", "json", false)
	if sse {
		if qSSE := qOf(rs, "text", "event-stream", true); qSSE > 0 && qSSE >= qGR && qSSE >= qJSON {
			// On a tie the range that is listed first wins: a client that lists JSON before
			// event-stream gets the conservative answer (one response, not a stream).
			if qSSE > max(qGR, qJSON) || sseListedFirst(rs) {
				return mediaSSE
			}
		}
	}
	switch {
	case qGR > 0 && qGR >= qJSON:
		return mediaGraphQL
	case qJSON > 0:
		return mediaJSON
	}
	return mediaNone
}

// sseListedFirst reports that text/event-stream comes before every range that covers
// application/json or application/graphql-response+json (a wildcard included).
func sseListedFirst(rs []acceptRange) bool {
	for _, r := range rs {
		switch {
		case r.typ == "text" && r.sub == "event-stream":
			return true
		case r.typ == "*" && r.sub == "*", r.typ == "application" && (r.sub == "*" || r.sub == "json" || r.sub == "graphql-response+json"):
			if r.q > 0 {
				return false
			}
		}
	}
	return true
}

// acceptsHTML reports that the client names text/html (a browser asking for the page).
func acceptsHTML(accept string) bool {
	return qOf(parseAccept(accept), "text", "html", true) > 0
}

// ---- multipart ------------------------------------------------------------------

// applyUploadMap puts the uploaded files at the places that the map names
// (graphql-multipart-request-spec): the key is the name of a file part, the value the
// paths ("variables.file", "variables.files.0"; with a batch "0.variables.file") of the
// operations, each of which must hold null. A part is mapped to one place only: an
// *UploadFile has one read position and is not safe for concurrent use, while the
// resolvers of a list, the fields of a query and the operations of a batch run in
// parallel, so a part that is put in two places would be read in pieces and raced on.
// (The spec allows several paths; copying the part for each would let a small map
// multiply the memory of an upload, so the request is refused.)
func applyUploadMap(ops, m any, file func(name string) (*fastapi.UploadFile, bool)) *httpError {
	mo, ok := m.(*jsonx.Object)
	if !ok {
		return badRequest("Invalid map: must be an object")
	}
	for name, v := range mo.All() {
		paths, ok := v.([]any)
		if !ok {
			return badRequest(fmt.Sprintf("Invalid map: the value of %q must be an array of paths", name))
		}
		if len(paths) > 1 {
			return badRequest(fmt.Sprintf("Invalid map: the file part %q is mapped to %d places; map each part to one place", name, len(paths)))
		}
		f, ok := file(name)
		if !ok {
			return badRequest(fmt.Sprintf("Missing file part %q of the map", name))
		}
		for _, pv := range paths {
			path, ok := pv.(string)
			if !ok {
				return badRequest(fmt.Sprintf("Invalid map: the value of %q must be an array of paths", name))
			}
			if !setUpload(ops, strings.Split(path, "."), f) {
				shown := path
				if path == "" {
					shown = `""`
				}
				return badRequest(fmt.Sprintf("Invalid map: %s does not point to a null in operations", shown))
			}
		}
	}
	return nil
}

// setUpload stores f at the path, which must exist and hold null.
func setUpload(root any, segs []string, f *fastapi.UploadFile) bool {
	cur := root
	for _, seg := range segs[:len(segs)-1] {
		var ok bool
		if cur, ok = childOf(cur, seg); !ok {
			return false
		}
	}
	last := segs[len(segs)-1]
	switch c := cur.(type) {
	case *jsonx.Object:
		if v, ok := c.Get(last); ok && v == nil {
			c.Set(last, f)
			return true
		}
	case []any:
		if i, ok := indexOf(last, len(c)); ok && c[i] == nil {
			c[i] = f
			return true
		}
	}
	return false
}

func childOf(parent any, seg string) (any, bool) {
	switch c := parent.(type) {
	case *jsonx.Object:
		return c.Get(seg)
	case []any:
		if i, ok := indexOf(seg, len(c)); ok {
			return c[i], true
		}
	}
	return nil, false
}

// indexOf reads a list index (digits only) below n.
func indexOf(seg string, n int) (int, bool) {
	if seg == "" || strings.IndexFunc(seg, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return 0, false
	}
	i, err := strconv.Atoi(seg)
	return i, err == nil && i < n
}
