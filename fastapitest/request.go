package fastapitest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"path"
	"strconv"
	"strings"
)

type pair struct{ k, v string }

type filePart struct {
	field, filename string
	content         []byte
	contentType     string
}

type rawBody struct {
	content     []byte
	contentType string
}

// requestConfig collects the options of one request (or, in config.req, the
// defaults of the client).
type requestConfig struct {
	query    []pair
	headers  []pair
	cookies  []pair
	auth     string
	follow   *bool
	ctx      context.Context
	jsonBody []any
	form     []pair
	files    []filePart
	raw      []rawBody
}

// body is an encoded request body.
type body struct {
	data        []byte
	contentType string
	present     bool
}

var errConflictingBodies = errors.New("conflicting request body options: JSON, Form/File and Body cannot be combined, and JSON and Body can be given once")

// encode builds the body from the options.
func (r *requestConfig) encode() (body, error) {
	kinds := 0
	if len(r.jsonBody) > 0 {
		kinds++
	}
	if len(r.form) > 0 || len(r.files) > 0 {
		kinds++
	}
	if len(r.raw) > 0 {
		kinds++
	}
	if kinds > 1 || len(r.jsonBody) > 1 || len(r.raw) > 1 {
		return body{}, errConflictingBodies
	}
	switch {
	case len(r.jsonBody) == 1:
		data, err := marshalJSON(r.jsonBody[0])
		if err != nil {
			return body{}, fmt.Errorf("cannot encode the JSON request body: %w", err)
		}
		return body{data, "application/json", true}, nil
	case len(r.raw) == 1:
		return body{r.raw[0].content, r.raw[0].contentType, true}, nil
	case len(r.files) > 0:
		return encodeMultipart(r.form, r.files)
	case len(r.form) > 0:
		return body{[]byte(encodePairs(r.form)), "application/x-www-form-urlencoded", true}, nil
	}
	return body{}, nil
}

// marshalJSON encodes v like httpx's json= (compact, no ASCII escaping), and
// without the HTML escaping encoding/json does by default.
func marshalJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// encodePairs encodes pairs in order, with "+" for a space (urllib.parse.urlencode).
func encodePairs(ps []pair) string {
	var sb strings.Builder
	for i, p := range ps {
		if i > 0 {
			sb.WriteByte('&')
		}
		sb.WriteString(url.QueryEscape(p.k))
		sb.WriteByte('=')
		sb.WriteString(url.QueryEscape(p.v))
	}
	return sb.String()
}

// formEscape is httpx's escaping of multipart header values (the HTML5 form
// encoding): a double quote is %22, a backslash is doubled and a control
// character is %XX (httpx leaves ESC alone; it is escaped here because a header
// cannot carry it).
func formEscape(s string) string {
	const hex = "0123456789ABCDEF"
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			sb.WriteString("%22")
		case c == '\\':
			sb.WriteString(`\\`)
		case c < 0x20 || c == 0x7f:
			sb.WriteByte('%')
			sb.WriteByte(hex[c>>4])
			sb.WriteByte(hex[c&15])
		default:
			sb.WriteByte(c)
		}
	}
	return sb.String()
}

func encodeMultipart(fields []pair, files []filePart) (body, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range fields {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+formEscape(f.k)+`"`)
		part, err := w.CreatePart(h)
		if err != nil {
			return body{}, err
		}
		if _, err := part.Write([]byte(f.v)); err != nil {
			return body{}, err
		}
	}
	for _, f := range files {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", `form-data; name="`+formEscape(f.field)+`"; filename="`+formEscape(f.filename)+`"`)
		ct := f.contentType
		if ct == "" {
			ct = guessType(f.filename)
		}
		h.Set("Content-Type", ct)
		part, err := w.CreatePart(h)
		if err != nil {
			return body{}, err
		}
		if _, err := part.Write(f.content); err != nil {
			return body{}, err
		}
	}
	if err := w.Close(); err != nil {
		return body{}, err
	}
	return body{buf.Bytes(), "multipart/form-data; boundary=" + w.Boundary(), true}, nil
}

func guessType(filename string) string {
	if t := mime.TypeByExtension(path.Ext(filename)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// mergeURL builds the URL of a request: p relative to base (a path of the base
// is a prefix), or p itself when it is absolute, plus the query options.
func mergeURL(base *url.URL, p string, query []pair) (*url.URL, error) {
	ref, err := url.Parse(quoteURL(p))
	if err != nil {
		return nil, fmt.Errorf("invalid request path %q: %w", p, err)
	}
	var u url.URL
	if ref.IsAbs() || ref.Host != "" {
		if ref.Scheme != "http" && ref.Scheme != "https" {
			return nil, fmt.Errorf("invalid request URL %q: only http and https are supported", p)
		}
		if ref.Hostname() == "" || ref.Opaque != "" {
			return nil, fmt.Errorf("invalid request URL %q: the host is missing", p)
		}
		u = *ref
	} else {
		u = *base
		prefix := strings.TrimRight(base.EscapedPath(), "/")
		rel := ref.EscapedPath()
		if rel == "" {
			rel = "/"
		} else if rel[0] != '/' {
			rel = "/" + rel
		}
		joined := prefix + rel
		decoded, err := url.PathUnescape(joined)
		if err != nil {
			return nil, fmt.Errorf("invalid request path %q: %w", p, err)
		}
		u.Path, u.RawPath = decoded, joined
		if (&url.URL{Path: decoded}).EscapedPath() == joined {
			u.RawPath = "" // the default encoding of Path: nothing to remember
		}
		u.RawQuery = ref.RawQuery
		u.ForceQuery = ref.ForceQuery
	}
	u.Fragment, u.RawFragment, u.User = "", "", nil
	if len(query) > 0 {
		u.RawQuery, u.ForceQuery = encodePairs(query), false // params= replaces the query (httpx)
	}
	normalizeHost(&u)
	return &u, nil
}

// normalizeHost drops the default port of the scheme from u.Host, as httpx does
// for the Host header.
func normalizeHost(u *url.URL) {
	port := u.Port()
	if port == "" || port != defaultPort(u.Scheme) {
		return
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	u.Host = host
}

func defaultPort(scheme string) string {
	if scheme == "https" {
		return "443"
	}
	return "80"
}

// parseBase checks and normalises a base URL.
func parseBase(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("the scheme must be http or https")
	}
	if u.Hostname() == "" {
		return nil, fmt.Errorf("the host is missing")
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 0 || n > 65535 {
			return nil, fmt.Errorf("invalid port %q", p)
		}
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.User = "", "", "", nil
	normalizeHost(u)
	return u, nil
}

// quoteURL percent-encodes the bytes of a request path that a URL cannot
// carry (spaces, non-ASCII, control characters), keeping existing escapes such
// as %2F and the reserved characters, so that url.Parse keeps the raw path.
func quoteURL(p string) string {
	const hex = "0123456789ABCDEF"
	clean := true
	for i := 0; i < len(p); i++ {
		if needsQuote(p, i) {
			clean = false
			break
		}
	}
	if clean {
		return p
	}
	var sb strings.Builder
	for i := 0; i < len(p); i++ {
		if needsQuote(p, i) {
			sb.WriteByte('%')
			sb.WriteByte(hex[p[i]>>4])
			sb.WriteByte(hex[p[i]&15])
			continue
		}
		sb.WriteByte(p[i])
	}
	return sb.String()
}

func needsQuote(p string, i int) bool {
	c := p[i]
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return false
	case strings.IndexByte("-._~!$&'()*+,;=:@/?#[]", c) >= 0:
		return false
	case c == '%':
		return i+2 >= len(p) || !isHex(p[i+1]) || !isHex(p[i+2])
	}
	return true
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
