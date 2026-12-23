package golden

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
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
	Name    string              `json:"name"`
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    Body                `json:"body"`
}

// Request is one step of a scenario.
type Request struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	// Path is the request target including the query string.
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers,omitempty"`
	// JSON, if set, is sent as the body with Content-Type: application/json
	// (unless Headers sets a Content-Type).
	JSON json.RawMessage `json:"json,omitempty"`
	// Text, if set, is sent verbatim as the body.
	Text *string `json:"text,omitempty"`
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
		out[name] = append(out[name], v...)
	}
	return out
}

// Do replays req against h in-process and records the response in the golden
// format. A Content-Length header is added when the handler did not set one
// and the body is not empty, as net/http's server does for small responses.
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
	case len(req.JSON) > 0:
		body = req.JSON
	}
	r := httptest.NewRequest(req.Method, req.Path, bytes.NewReader(body))
	r.Host = "testserver"
	if len(req.JSON) > 0 && req.Text == nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range req.Headers {
		r.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	res := rec.Result()
	defer res.Body.Close()
	data := rec.Body.Bytes()
	hdr := res.Header.Clone()
	if len(data) > 0 && hdr.Get("Content-Length") == "" {
		hdr.Set("Content-Length", strconv.Itoa(len(data)))
	}
	return Entry{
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
func CompareEntry(want, got Entry) []string {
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
		for _, d := range CompareJSON(want.Body.Value, got.Body.Value) {
			diffs = append(diffs, "body"+strings.TrimPrefix(d, "$"))
		}
	case BodyText, BodyBase64:
		if !bytes.Equal(want.Body.Value, got.Body.Value) {
			diffs = append(diffs, fmt.Sprintf("body: %s differs: want %s, got %s",
				want.Body.Type, clip(want.Body.Value), clip(got.Body.Value)))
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
