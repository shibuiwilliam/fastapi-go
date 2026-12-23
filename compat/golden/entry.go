package golden

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Body kinds recorded in the golden files.
const (
	BodyEmpty  = "empty"  // zero-length body
	BodyJSON   = "json"   // Value is the JSON document
	BodyText   = "text"   // Value is a JSON string holding valid UTF-8
	BodyBase64 = "base64" // Value is a JSON string holding standard base64
)

// Body is a recorded response body.
type Body struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value,omitempty"`
}

// Entry is one recorded response, the same shape on the Python side (written
// by gen.py) and the Go side (produced by Do).
type Entry struct {
	// Raw is the body as the handler wrote it (Do only; never in a golden file).
	Raw     []byte              `json:"-"`
	Name    string              `json:"name"`
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    Body                `json:"body"`
}

// Request is one step of a scenario.
type Request struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	// Path is the request target including the query string, or an absolute
	// URL ("https://example.com/x") to choose the scheme and the host.
	Path string `json:"path"`
	// Headers are the request headers. A value is a string or, to send the
	// header once per element, a list of strings.
	Headers map[string]HeaderValue `json:"headers,omitempty"`
	// JSON, if set, is sent as the body with Content-Type: application/json
	// (unless Headers sets a Content-Type).
	JSON json.RawMessage `json:"json,omitempty"`
	// Text, if set, is sent verbatim as the body.
	Text *string `json:"text,omitempty"`
	// BodyParts, if set, is sent as the body: the parts concatenated, each a
	// text, a base64 string or a text repeated count times. It builds multipart
	// bodies with binary and very large contents (a request over a size limit)
	// in a scenario file of a few lines. A multipart request sets its own
	// Content-Type with the boundary in Headers.
	BodyParts []BodyPart `json:"body_parts,omitempty"`
	// Skip, if not empty, marks a known difference between FastAPI Go and
	// FastAPI: the request stays in the scenario (gen.py records FastAPI's
	// answer), Check does not compare it, and RunPage logs the reason.
	Skip string `json:"skip,omitempty"`
	// Unordered, if set, compares the response body without the key order of
	// its objects. It is for the one place where FastAPI's order is an accident
	// of the server (a model that echoes the request headers: net/http does not
	// keep their arrival order).
	Unordered bool `json:"unordered,omitempty"`
	// UnorderedPaths is the narrow form of Unordered: the key order of the
	// objects at or below these paths of the body ("$.detail[*].input") is not
	// compared, everything else is (the keys of an error object included).
	UnorderedPaths []string `json:"unordered_paths,omitempty"`
}

// testClientHeaders are the default request headers of Starlette's TestClient
// (the host header is r.Host: net/http does not keep it in the header map).
var testClientHeaders = map[string]string{
	"Accept":          "*/*",
	"Accept-Encoding": "gzip, deflate",
	"Connection":      "keep-alive",
	"User-Agent":      "testclient",
}

// BodyPart is one piece of Request.BodyParts: exactly one of Text, Base64 and
// Repeat.
type BodyPart struct {
	Text   *string     `json:"text,omitempty"`
	Base64 *string     `json:"base64,omitempty"`
	Repeat *BodyRepeat `json:"repeat,omitempty"`
}

// BodyRepeat is Text written Count times.
type BodyRepeat struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

// BodyBytes returns the body that the parts describe.
func BodyBytes(parts []BodyPart) ([]byte, error) {
	var b []byte
	for i, p := range parts {
		switch n := btoi(p.Text != nil) + btoi(p.Base64 != nil) + btoi(p.Repeat != nil); {
		case n != 1:
			return nil, fmt.Errorf("body part %d: want exactly one of text, base64, repeat", i)
		case p.Text != nil:
			b = append(b, *p.Text...)
		case p.Base64 != nil:
			raw, err := base64.StdEncoding.DecodeString(*p.Base64)
			if err != nil {
				return nil, fmt.Errorf("body part %d: %w", i, err)
			}
			b = append(b, raw...)
		default:
			b = append(b, strings.Repeat(p.Repeat.Text, p.Repeat.Count)...)
		}
	}
	return b, nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// HeaderValue is the value of a request header in a scenario: a JSON string,
// or a JSON array of strings for a repeated header.
type HeaderValue []string

// UnmarshalJSON accepts a string or an array of strings.
func (v *HeaderValue) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*v = HeaderValue{one}
		return nil
	}
	var many []string
	if err := json.Unmarshal(b, &many); err != nil {
		return fmt.Errorf("a header value must be a string or a list of strings: %w", err)
	}
	*v = many
	return nil
}

// MarshalJSON writes a single value as a string and several as an array.
func (v HeaderValue) MarshalJSON() ([]byte, error) {
	if len(v) == 1 {
		return json.Marshal(v[0])
	}
	return json.Marshal([]string(v))
}

// volatileHeaders are dropped from both sides before comparison: they differ
// between servers and runs without being part of the application's behaviour.
var volatileHeaders = []string{"date", "server", "connection", "keep-alive", "transfer-encoding"}

// NormalizeHeaders lower-cases header names and drops the volatile headers
// (date, server, connection, keep-alive, transfer-encoding) and any names in
// extraIgnored. Values and their order per name are kept.
func NormalizeHeaders(h map[string][]string, extraIgnored ...string) map[string][]string {
	out := make(map[string][]string, len(h))
	for k, v := range h {
		name := strings.ToLower(k)
		if slices.Contains(volatileHeaders, name) || slices.Contains(extraIgnored, name) {
			continue
		}
		if len(v) == 0 {
			continue // h["Content-Type"] = nil: net/http sends no header
		}
		out[name] = append(out[name], v...)
	}
	return out
}

// Do replays req against h in-process and records the response in the golden
// format. A Content-Length header is added when the handler did not set one
// and the body is not empty, as net/http's server does for small responses; a
// handler that flushed (a streaming response) gets none, as net/http's server
// sends such a response chunked, like Starlette's StreamingResponse. The body of
// a HEAD response is dropped, as net/http's server drops it.
func Do(h http.Handler, req Request) (entry Entry, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("request %q: %v", req.Name, r)
		}
	}()
	var body []byte
	switch {
	case req.Text != nil:
		body = []byte(*req.Text)
	case len(req.BodyParts) > 0:
		var berr error
		if body, berr = BodyBytes(req.BodyParts); berr != nil {
			return Entry{}, fmt.Errorf("request %q: %w", req.Name, berr)
		}
	case len(req.JSON) > 0:
		body = req.JSON
	}
	r := httptest.NewRequest(req.Method, HTTPXTarget(req.Path), bytes.NewReader(body))
	if !strings.Contains(req.Path, "://") {
		r.Host = "testserver" // an absolute URL names its own scheme and host (https://example.com/)
	}
	r.RemoteAddr = "testclient:50000"
	// The headers Starlette's TestClient (httpx) adds to every request; a
	// handler that reads user-agent or accept sees the same on both sides.
	for k, v := range testClientHeaders {
		r.Header.Set(k, v)
	}
	if len(req.JSON) > 0 && req.Text == nil && len(req.BodyParts) == 0 {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, vs := range req.Headers {
		if strings.EqualFold(k, "Host") && len(vs) > 0 {
			r.Host = vs[len(vs)-1] // net/http moves Host out of the header map
			continue
		}
		r.Header.Del(k)
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	res := rec.Result()
	defer res.Body.Close()
	data := rec.Body.Bytes()
	hdr := res.Header.Clone()
	if len(data) > 0 && hdr.Get("Content-Length") == "" && !rec.Flushed {
		hdr.Set("Content-Length", strconv.Itoa(len(data)))
	}
	if strings.EqualFold(hdr.Get("Content-Encoding"), "gzip") && len(data) > 0 {
		// httpx (the TestClient) decodes a gzip body and keeps the headers: so does the
		// recording, so that two compressors that do not produce the same bytes still
		// compare equal (Content-Length is then listed in volatile_headers).
		if zr, err := gzip.NewReader(bytes.NewReader(data)); err == nil {
			if plain, err := io.ReadAll(zr); err == nil {
				data = plain
			}
		}
	}
	if req.Method == http.MethodHead {
		// net/http's server sends no body for HEAD (the handler's writes are
		// counted for Content-Length and dropped), and nor does the client.
		data = nil
	}
	return Entry{
		Raw:     data,
		Name:    req.Name,
		Status:  res.StatusCode,
		Headers: NormalizeHeaders(hdr),
		Body:    ClassifyBody(hdr.Get("Content-Type"), data),
	}, nil
}

// ClassifyBody turns raw response bytes into a Body. gen.py applies the same
// rules: empty, then JSON when the media type is application/json or +json and
// the bytes parse, then UTF-8 text, otherwise base64.
func ClassifyBody(contentType string, data []byte) Body {
	if len(data) == 0 {
		return Body{Type: BodyEmpty}
	}
	if mt, _, err := mime.ParseMediaType(contentType); err == nil &&
		(mt == "application/json" || strings.HasSuffix(mt, "+json")) && json.Valid(data) {
		var buf bytes.Buffer
		if json.Compact(&buf, data) == nil {
			return Body{Type: BodyJSON, Value: buf.Bytes()}
		}
	}
	if utf8.Valid(data) {
		v, _ := json.Marshal(string(data))
		return Body{Type: BodyText, Value: v}
	}
	v, _ := json.Marshal(base64.StdEncoding.EncodeToString(data))
	return Body{Type: BodyBase64, Value: v}
}

// CompareEntry returns one message per difference between the golden entry
// want and the actual entry got (status, headers, body). Names are not
// compared.
func CompareEntry(want, got Entry) []string { return compareEntry(want, got, true, nil) }

// CompareEntryUnordered is CompareEntry without the check of the key order of
// a JSON body (Request.Unordered).
func CompareEntryUnordered(want, got Entry) []string { return compareEntry(want, got, false, nil) }

// CompareEntryUnorderedAt is CompareEntry without the check of the key order of
// the objects at or below the paths (Request.UnorderedPaths).
func CompareEntryUnorderedAt(want, got Entry, paths []string) []string {
	return compareEntry(want, got, true, paths)
}

func compareEntry(want, got Entry, ordered bool, unorderedPaths []string) []string {
	var diffs []string
	if want.Status != got.Status {
		diffs = append(diffs, fmt.Sprintf("status: want %d, got %d", want.Status, got.Status))
	}
	wh, gh := NormalizeHeaders(want.Headers), NormalizeHeaders(got.Headers)
	names := map[string]struct{}{}
	for k := range wh {
		names[k] = struct{}{}
	}
	for k := range gh {
		names[k] = struct{}{}
	}
	for _, k := range sortedKeys(names) {
		wv, wok := wh[k]
		gv, gok := gh[k]
		switch {
		case !gok:
			diffs = append(diffs, fmt.Sprintf("header %q: want %q, got none", k, wv))
		case !wok:
			diffs = append(diffs, fmt.Sprintf("header %q: unexpected in got (%q)", k, gv))
		case !slices.Equal(wv, gv):
			diffs = append(diffs, fmt.Sprintf("header %q: want %q, got %q", k, wv, gv))
		}
	}
	if want.Body.Type != got.Body.Type {
		return append(diffs, fmt.Sprintf("body: want type %q, got %q", want.Body.Type, got.Body.Type))
	}
	switch want.Body.Type {
	case BodyJSON:
		// Key order is compared too: FastAPI writes the keys of a response in
		// the order the model (or the dict) declares them.
		compare := CompareJSON
		if ordered {
			compare = func(w, g []byte) []string { return CompareOrderedExcept(w, g, unorderedPaths) }
		}
		for _, d := range compare(want.Body.Value, got.Body.Value) {
			diffs = append(diffs, "body"+strings.TrimPrefix(d, "$"))
		}
	case BodyText, BodyBase64:
		// The values are JSON strings; compare the decoded text, because the
		// writers escape differently (Go writes \u003c for "<", Python does not).
		var ws, gs string
		werr, gerr := json.Unmarshal(want.Body.Value, &ws), json.Unmarshal(got.Body.Value, &gs)
		if werr != nil || gerr != nil || ws != gs {
			diffs = append(diffs, fmt.Sprintf("body: %s differs: want %s, got %s",
				want.Body.Type, clip([]byte(strconv.Quote(ws))), clip([]byte(strconv.Quote(gs)))))
		}
	}
	return diffs
}

func clip(b []byte) string {
	if len(b) > 80 {
		return string(b[:77]) + "..."
	}
	return string(b)
}

// HTTPXTarget is the request target httpx (the TestClient) sends for path: the dot
// segments of the path are removed on the client side (RFC 3986 section 5.2.4, also for
// "%2e"), so the server never sees "/static/../x". A target that is not a plain path
// (an absolute URL) is sent as it is.
func HTTPXTarget(target string) string {
	if !strings.HasPrefix(target, "/") {
		return target
	}
	p, q, hasQuery := strings.Cut(target, "?")
	segs := strings.Split(p, "/") // "" first, for the leading slash
	var out []string
	for i, seg := range segs {
		switch strings.ToLower(seg) {
		case ".", "%2e":
			if i == len(segs)-1 {
				out = append(out, "")
			}
		case "..", ".%2e", "%2e.", "%2e%2e":
			if len(out) > 1 {
				out = out[:len(out)-1]
			}
			if i == len(segs)-1 {
				out = append(out, "")
			}
		default:
			out = append(out, seg)
		}
	}
	p = strings.Join(out, "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	if hasQuery {
		return p + "?" + q
	}
	return p
}
