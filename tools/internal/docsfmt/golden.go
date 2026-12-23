package docsfmt

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
)

// HeaderKV is a header in file order.
type HeaderKV struct {
	Name   string
	Values []string
}

// ScenarioRequest is one request of a compat scenario.json (the fields the
// documentation needs; compat/golden/entry.go is the authority for the format).
type ScenarioRequest struct {
	Name, Method, Path string
	Headers            []HeaderKV
	JSON               any
	HasJSON            bool
	Text               *string
	BodyParts          []any // raw parts of body_parts
	Skip               string
}

// KnownDiff is an entry of known_openapi_diffs.
type KnownDiff struct {
	Path, Reason string
}

// Scenario is a parsed scenario.json.
type Scenario struct {
	Requests   []ScenarioRequest
	KnownDiffs []KnownDiff
}

// GoldenResponse is one entry of responses.json.
type GoldenResponse struct {
	Name      string
	Status    int
	Headers   []HeaderKV
	BodyType  string // empty, json, text or base64
	BodyValue any
}

// ParseScenario parses compat/cases/.../scenario.json.
func ParseScenario(data []byte) (*Scenario, error) {
	v, err := ParseJSON(data)
	if err != nil {
		return nil, err
	}
	root, ok := v.(*JSONObject)
	if !ok {
		return nil, fmt.Errorf("scenario.json is not a JSON object")
	}
	sc := &Scenario{}
	if kd, ok := root.Get("known_openapi_diffs"); ok {
		arr, _ := kd.([]any)
		for _, e := range arr {
			o, _ := e.(*JSONObject)
			if o == nil {
				continue
			}
			p, _ := stringField(o, "path")
			r, _ := stringField(o, "reason")
			sc.KnownDiffs = append(sc.KnownDiffs, KnownDiff{Path: p, Reason: r})
		}
	}
	reqs, _ := root.Get("requests")
	arr, ok := reqs.([]any)
	if !ok {
		return nil, fmt.Errorf("scenario.json has no requests array")
	}
	for i, e := range arr {
		o, ok := e.(*JSONObject)
		if !ok {
			return nil, fmt.Errorf("scenario request %d is not an object", i)
		}
		r := ScenarioRequest{}
		r.Name, _ = stringField(o, "name")
		r.Method, _ = stringField(o, "method")
		r.Path, _ = stringField(o, "path")
		r.Skip, _ = stringField(o, "skip")
		if h, ok := o.Get("headers"); ok {
			if ho, ok := h.(*JSONObject); ok {
				for _, k := range ho.Keys {
					r.Headers = append(r.Headers, HeaderKV{Name: k, Values: stringList(ho.Vals[k])})
				}
			}
		}
		if j, ok := o.Get("json"); ok {
			r.JSON, r.HasJSON = j, true
		}
		if t, ok := o.Get("text"); ok {
			if s, ok := t.(string); ok {
				r.Text = &s
			}
		}
		if bp, ok := o.Get("body_parts"); ok {
			r.BodyParts, _ = bp.([]any)
		}
		sc.Requests = append(sc.Requests, r)
	}
	return sc, nil
}

func stringField(o *JSONObject, k string) (string, bool) {
	v, ok := o.Get(k)
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func stringList(v any) []string {
	switch x := v.(type) {
	case string:
		return []string{x}
	case []any:
		var out []string
		for _, e := range x {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// ParseResponses parses compat/testdata/golden/.../responses.json.
func ParseResponses(data []byte) ([]GoldenResponse, error) {
	v, err := ParseJSON(data)
	if err != nil {
		return nil, err
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, fmt.Errorf("responses.json is not a JSON array")
	}
	var out []GoldenResponse
	for i, e := range arr {
		o, ok := e.(*JSONObject)
		if !ok {
			return nil, fmt.Errorf("responses.json entry %d is not an object", i)
		}
		r := GoldenResponse{}
		r.Name, _ = stringField(o, "name")
		if s, ok := o.Get("status"); ok {
			if n, ok := s.(interface{ Int64() (int64, error) }); ok {
				if x, err := n.Int64(); err == nil {
					r.Status = int(x)
				}
			}
		}
		if h, ok := o.Get("headers"); ok {
			if ho, ok := h.(*JSONObject); ok {
				for _, k := range ho.Keys {
					r.Headers = append(r.Headers, HeaderKV{Name: k, Values: stringList(ho.Vals[k])})
				}
			}
		}
		if b, ok := o.Get("body"); ok {
			if bo, ok := b.(*JSONObject); ok {
				r.BodyType, _ = stringField(bo, "type")
				r.BodyValue, _ = bo.Get("value")
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// ScenarioPathFor returns the scenario.json that belongs to a golden file:
// "<prefix>testdata/golden/<page>/<variant>/responses.json" has its scenario at
// "<prefix>cases/<page>/<variant>/scenario.json" (prefix is "compat/" or, for
// the golden files that predate the move into compat, "examples/_compat/").
// The second result is the fallback, a scenario.json next to the golden file
// (for golden files that an example's test writes under examples/<x>/testdata).
func ScenarioPathFor(goldenRel string) (primary, fallback string, ok bool) {
	const marker = "testdata/golden/"
	i := strings.Index(goldenRel, marker)
	if i < 0 {
		return "", "", false
	}
	prefix, rest := goldenRel[:i], goldenRel[i+len(marker):]
	dir := path.Dir(rest)
	return prefix + "cases/" + dir + "/scenario.json", path.Dir(goldenRel) + "/scenario.json", true
}

// OverlapsKnownDiff reports the known difference that the selected subtree of
// an OpenAPI document contains (or equals): a known difference is a leaf path
// and the subtree overlaps it when the leaf is the selected path or below it.
func OverlapsKnownDiff(selected string, diffs []KnownDiff) (KnownDiff, bool) {
	for _, d := range diffs {
		if d.Path == selected || strings.HasPrefix(d.Path, selected+".") || strings.HasPrefix(d.Path, selected+"[") {
			return d, true
		}
	}
	return KnownDiff{}, false
}

// Suggest returns the candidate closest to name (edit distance at most 3 and
// less than the length of name), or "".
func Suggest(name string, candidates []string) string {
	best, bestD := "", 4
	for _, c := range candidates {
		if d := editDistance(name, c); d < bestD && d < len(name) {
			best, bestD = c, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// CodeBlock is one fenced block that an expansion produces.
type CodeBlock struct {
	Lang  string
	Title string
	Text  string
}

// ShowOptions selects what RenderCase prints.
type ShowOptions struct {
	Request, Response bool
	// Headers are the lower-case names of the response headers to print; "*"
	// prints all. The default is content-type only.
	Headers []string
}

// ParseShow parses show[...] and headers[...] option values (empty means the
// defaults: both blocks, content-type only).
func ParseShow(show, headers string, hasShow, hasHeaders bool) (ShowOptions, error) {
	o := ShowOptions{Request: true, Response: true, Headers: []string{"content-type"}}
	if hasShow {
		o.Request, o.Response = false, false
		for _, s := range List(show) {
			switch s {
			case "request":
				o.Request = true
			case "response":
				o.Response = true
			default:
				return o, fmt.Errorf("show[%s]: want request and/or response", s)
			}
		}
		if !o.Request && !o.Response {
			return o, fmt.Errorf("show[] is empty")
		}
	}
	if hasHeaders {
		o.Headers = nil
		for _, h := range List(headers) {
			o.Headers = append(o.Headers, strings.ToLower(h))
		}
		if len(o.Headers) == 0 {
			return o, fmt.Errorf("headers[] is empty")
		}
	}
	return o, nil
}

// Strings used in the blocks' titles; see Strings.
const (
	keyRequestTitle  = "golden.request"
	keyResponseTitle = "golden.response"
	keyBinaryBody    = "golden.binary"
)

// RenderCase renders the request and response of one scenario step as "http"
// code blocks (docs/design/public-docs.md section 4.4).
func RenderCase(req *ScenarioRequest, resp *GoldenResponse, show ShowOptions, s Strings) []CodeBlock {
	var out []CodeBlock
	if show.Request {
		out = append(out, CodeBlock{Lang: "http", Title: s.Get(keyRequestTitle), Text: renderRequest(req)})
	}
	if show.Response {
		out = append(out, CodeBlock{Lang: "http", Title: s.Get(keyResponseTitle), Text: renderResponse(resp, show.Headers, s)})
	}
	return out
}

var (
	partNameRE = regexp.MustCompile(`(?mi)^content-disposition:\s*form-data;\s*name="([^"]*)"(?:;\s*filename="([^"]*)")?`)
)

func renderRequest(r *ScenarioRequest) string {
	var b strings.Builder
	method := r.Method
	if method == "" {
		method = "GET"
	}
	fmt.Fprintf(&b, "%s %s", method, r.Path)
	hasCT := false
	for _, h := range r.Headers {
		if strings.EqualFold(h.Name, "content-type") {
			hasCT = true
		}
	}
	var headers []HeaderKV
	if r.HasJSON && !hasCT {
		headers = append(headers, HeaderKV{Name: "content-type", Values: []string{"application/json"}})
	}
	headers = append(headers, r.Headers...)
	for _, h := range headers {
		for _, v := range h.Values {
			fmt.Fprintf(&b, "\n%s: %s", h.Name, v)
		}
	}
	var body string
	switch {
	case r.HasJSON:
		body = CompactJSON(r.JSON)
	case r.Text != nil:
		body = *r.Text
	case len(r.BodyParts) > 0:
		body = multipartSummary(r.BodyParts)
	}
	if body != "" {
		b.WriteString("\n\n")
		b.WriteString(strings.TrimRight(body, "\r\n"))
	}
	return b.String()
}

// multipartSummary lists the name (and file name) of each part of a multipart
// body described by body_parts.
func multipartSummary(parts []any) string {
	var text strings.Builder
	for _, p := range parts {
		o, ok := p.(*JSONObject)
		if !ok {
			continue
		}
		if t, ok := stringField(o, "text"); ok {
			text.WriteString(t)
		}
	}
	var lines []string
	for _, m := range partNameRE.FindAllStringSubmatch(text.String(), -1) {
		if m[2] != "" {
			lines = append(lines, fmt.Sprintf("%s (file: %s)", m[1], m[2]))
		} else {
			lines = append(lines, m[1])
		}
	}
	return strings.Join(lines, "\n")
}

func renderResponse(r *GoldenResponse, headers []string, s Strings) string {
	var b strings.Builder
	fmt.Fprintf(&b, "HTTP/1.1 %d %s", r.Status, http.StatusText(r.Status))
	all := len(headers) == 1 && headers[0] == "*"
	for _, h := range r.Headers {
		if !all && !containsFold(headers, h.Name) {
			continue
		}
		for _, v := range h.Values {
			fmt.Fprintf(&b, "\n%s: %s", strings.ToLower(h.Name), v)
		}
	}
	var body string
	switch r.BodyType {
	case "json":
		body = FormatJSON(r.BodyValue)
	case "text":
		body, _ = r.BodyValue.(string)
		body = strings.TrimRight(body, "\r\n")
	case "base64":
		enc, _ := r.BodyValue.(string)
		n := 0
		if raw, err := base64.StdEncoding.DecodeString(enc); err == nil {
			n = len(raw)
		}
		body = strings.ReplaceAll(s.Get(keyBinaryBody), "{n}", fmt.Sprint(n))
	}
	if body != "" {
		b.WriteString("\n\n")
		b.WriteString(body)
	}
	return b.String()
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// ResponseNames lists the entry names of responses.json.
func ResponseNames(rs []GoldenResponse) []string {
	names := make([]string, len(rs))
	for i, r := range rs {
		names[i] = r.Name
	}
	sort.Strings(names)
	return names
}
