package fastapi

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// KeyValue is one name/value pair of a multi-valued collection such as
// [Headers], [QueryParams] and [FormData]. Pairs keep their order.
type KeyValue struct {
	Key   string
	Value string
}

// State is a bag of values (Starlette: State). The lifespan function returns the
// initial state; each request receives a shallow copy.
type State map[string]any

// Clone returns a shallow copy of s. The copy of a nil State is an empty, usable
// State. This is how each request receives the lifespan state.
func (s State) Clone() State {
	c := make(State, len(s))
	for k, v := range s {
		c[k] = v
	}
	return c
}

// Address is a network address (Starlette: Address, a (host, port) NamedTuple).
// The zero Address means "unknown" (Starlette: request.client is None).
type Address struct {
	Host string
	Port int
}

// String returns "host:port" (IPv6 hosts in brackets), or just the host when the
// port is 0. The zero Address gives "".
func (a Address) String() string {
	if a.Port == 0 {
		return a.Host
	}
	return net.JoinHostPort(a.Host, strconv.Itoa(a.Port))
}

// hasUpperASCII reports whether s contains an ASCII upper case letter.
func hasUpperASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 'A' && c <= 'Z' {
			return true
		}
	}
	return false
}

// equalLowerFold reports whether key equals lower ignoring ASCII case. lower
// must already be lower case.
func equalLowerFold(lower, key string) bool {
	if len(lower) != len(key) {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		if lower[i] != c {
			return false
		}
	}
	return true
}

// Headers is an immutable, case-insensitive multidict of request headers
// (Starlette: Headers). Names are lower case and values are decoded as latin-1
// like in ASGI, so a header byte >= 0x80 is the character with that code point
// (an UTF-8 encoded value shows up as mojibake, exactly as in FastAPI). Get
// returns the first value of a name. The zero Headers is empty and ready to use.
type Headers struct {
	items []KeyValue // lower case names
}

// NewHeaders builds Headers from pairs, lower-casing the names (Starlette:
// Headers(headers=...)). Values are used as they are.
func NewHeaders(pairs ...KeyValue) Headers {
	items := make([]KeyValue, len(pairs))
	for i, p := range pairs {
		items[i] = KeyValue{Key: strings.ToLower(p.Key), Value: p.Value}
	}
	return Headers{items: items}
}

// HeadersFromHTTP converts an http.Header (Starlette: Headers(scope=...)).
// net/http does not keep the wire order, so names come out sorted; values of one
// name keep their order. Values are decoded as latin-1.
func HeadersFromHTTP(h http.Header) Headers {
	return headersFromHTTP("", h, nil)
}

// headersFromHTTP is HeadersFromHTTP plus the Host header and the transfer
// encodings that net/http keeps outside the header map.
func headersFromHTTP(host string, h http.Header, transferEncoding []string) Headers {
	n := len(h)
	for _, vs := range h {
		n += len(vs) - 1
	}
	items := make([]KeyValue, 0, n+2)
	if host != "" {
		items = append(items, KeyValue{"host", host})
	}
	start := len(items)
	for k, vs := range h {
		k = lowerHeaderName(k)
		for _, v := range vs {
			items = append(items, KeyValue{k, urlx.Latin1(v)})
		}
	}
	// Stable: values of the same name stay in order. net/http canonicalises the
	// names, so names that differ only in case in a hand-built map are rare.
	slices.SortStableFunc(items[start:], func(a, b KeyValue) int { return strings.Compare(a.Key, b.Key) })
	if len(transferEncoding) > 0 {
		items = append(items, KeyValue{"transfer-encoding", strings.Join(transferEncoding, ", ")})
	}
	return Headers{items: items}
}

// commonHeaderNames maps frequent canonical header names to their lower case
// form, which avoids an allocation per header in headersFromHTTP.
var commonHeaderNames = map[string]string{
	"Accept": "accept", "Accept-Charset": "accept-charset", "Accept-Encoding": "accept-encoding",
	"Accept-Language": "accept-language", "Authorization": "authorization", "Cache-Control": "cache-control",
	"Connection": "connection", "Content-Encoding": "content-encoding", "Content-Length": "content-length",
	"Content-Type": "content-type", "Cookie": "cookie", "Origin": "origin", "Pragma": "pragma",
	"Referer": "referer", "User-Agent": "user-agent", "X-Forwarded-For": "x-forwarded-for",
	"X-Forwarded-Host": "x-forwarded-host", "X-Forwarded-Proto": "x-forwarded-proto",
	"X-Request-Id": "x-request-id", "Upgrade": "upgrade", "If-None-Match": "if-none-match",
	"If-Modified-Since": "if-modified-since", "Range": "range", "Sec-Websocket-Key": "sec-websocket-key",
	"Sec-Websocket-Version": "sec-websocket-version", "Sec-Websocket-Protocol": "sec-websocket-protocol",
	"Access-Control-Request-Method":  "access-control-request-method",
	"Access-Control-Request-Headers": "access-control-request-headers",
}

func lowerHeaderName(k string) string {
	if l, ok := commonHeaderNames[k]; ok {
		return l
	}
	return strings.ToLower(k)
}

// Get returns the first value of name (case-insensitive). ok is false if the
// header is absent (Starlette: headers.get(name)).
func (h Headers) Get(name string) (value string, ok bool) {
	if hasUpperASCII(name) {
		// Compare with folding instead of allocating a lower-cased copy.
		for i := range h.items {
			if equalLowerFold(h.items[i].Key, name) {
				return h.items[i].Value, true
			}
		}
		return "", false
	}
	for i := range h.items {
		if h.items[i].Key == name {
			return h.items[i].Value, true
		}
	}
	return "", false
}

// Has reports whether name is present.
func (h Headers) Has(name string) bool {
	_, ok := h.Get(name)
	return ok
}

// GetList returns every value of name in order (Starlette: getlist).
func (h Headers) GetList(name string) []string {
	var out []string
	for i := range h.items {
		if equalLowerFold(h.items[i].Key, name) {
			out = append(out, h.items[i].Value)
		}
	}
	return out
}

// Len returns the number of header lines (a repeated name counts each time).
func (h Headers) Len() int { return len(h.items) }

// Keys returns the names of all header lines, repeated names included.
func (h Headers) Keys() []string {
	out := make([]string, len(h.items))
	for i, it := range h.items {
		out[i] = it.Key
	}
	return out
}

// Values returns the values of all header lines.
func (h Headers) Values() []string {
	out := make([]string, len(h.items))
	for i, it := range h.items {
		out[i] = it.Value
	}
	return out
}

// Items returns every header line in order (Starlette: items()). The slice is a
// copy.
func (h Headers) Items() []KeyValue { return slices.Clone(h.items) }

// Map returns the first value of every name, like Python's dict(headers).
func (h Headers) Map() map[string]string {
	m := make(map[string]string, len(h.items))
	for _, it := range h.items {
		if _, dup := m[it.Key]; !dup {
			m[it.Key] = it.Value
		}
	}
	return m
}

func sortedPairs(items []KeyValue) []KeyValue {
	c := slices.Clone(items)
	sort.Slice(c, func(i, j int) bool {
		if c[i].Key != c[j].Key {
			return c[i].Key < c[j].Key
		}
		return c[i].Value < c[j].Value
	})
	return c
}

// Equal reports whether both hold the same header lines, ignoring the order
// (Starlette compares the sorted raw lists).
func (h Headers) Equal(o Headers) bool {
	return slices.Equal(sortedPairs(h.items), sortedPairs(o.items))
}

// QueryParams is an immutable multidict of query parameters (Starlette:
// QueryParams). Get returns the LAST value of a key, GetList all of them, and
// MultiItems keeps every pair in order. Names are case-sensitive. The zero value
// is empty.
type QueryParams struct {
	items []KeyValue
}

// NewQueryParams builds QueryParams from pairs.
func NewQueryParams(pairs ...KeyValue) QueryParams {
	return QueryParams{items: slices.Clone(pairs)}
}

// QueryParamsFromValues builds QueryParams from url.Values. The keys are sorted
// because a Go map has no order.
func QueryParamsFromValues(v url.Values) QueryParams {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var items []KeyValue
	for _, k := range keys {
		for _, val := range v[k] {
			items = append(items, KeyValue{k, val})
		}
	}
	return QueryParams{items: items}
}

// ParseQueryParams parses a query string like Starlette's QueryParams(str):
// urllib's parse_qsl with keep_blank_values. Pairs are separated by "&" only,
// "+" is a space, and percent escapes are decoded leniently (an invalid escape
// stays as it is, invalid UTF-8 becomes U+FFFD) where net/url would drop the
// pair.
func ParseQueryParams(query string) QueryParams {
	var items []KeyValue
	urlx.ParseQSL(query, true, func(k, v string) { items = append(items, KeyValue{k, v}) })
	return QueryParams{items: items}
}

// Get returns the last value of key (Starlette: query_params.get(key)).
func (q QueryParams) Get(key string) (value string, ok bool) {
	for i := len(q.items) - 1; i >= 0; i-- {
		if q.items[i].Key == key {
			return q.items[i].Value, true
		}
	}
	return "", false
}

// Has reports whether key is present.
func (q QueryParams) Has(key string) bool {
	_, ok := q.Get(key)
	return ok
}

// GetList returns all values of key in order (Starlette: getlist).
func (q QueryParams) GetList(key string) []string {
	var out []string
	for _, it := range q.items {
		if it.Key == key {
			out = append(out, it.Value)
		}
	}
	return out
}

// Keys returns the distinct keys in order of first appearance.
func (q QueryParams) Keys() []string {
	out := make([]string, 0, len(q.items))
	if len(q.items) <= 16 {
	next:
		for _, it := range q.items {
			for _, k := range out {
				if k == it.Key {
					continue next
				}
			}
			out = append(out, it.Key)
		}
		return out
	}
	seen := make(map[string]struct{}, len(q.items))
	for _, it := range q.items {
		if _, dup := seen[it.Key]; !dup {
			seen[it.Key] = struct{}{}
			out = append(out, it.Key)
		}
	}
	return out
}

// Len returns the number of distinct keys (Python: len(query_params)).
func (q QueryParams) Len() int { return len(q.Keys()) }

// Values returns the last value of every distinct key, in the order of Keys.
func (q QueryParams) Values() []string {
	keys := q.Keys()
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i], _ = q.Get(k)
	}
	return out
}

// Items returns the distinct keys with their last value, in the order of Keys.
func (q QueryParams) Items() []KeyValue {
	keys := q.Keys()
	out := make([]KeyValue, len(keys))
	for i, k := range keys {
		v, _ := q.Get(k)
		out[i] = KeyValue{k, v}
	}
	return out
}

// MultiItems returns every pair in order (Starlette: multi_items()). The slice is
// a copy.
func (q QueryParams) MultiItems() []KeyValue { return slices.Clone(q.items) }

// URLValues returns the parameters as url.Values (all values per key).
func (q QueryParams) URLValues() url.Values {
	v := make(url.Values, len(q.items))
	for _, it := range q.items {
		v[it.Key] = append(v[it.Key], it.Value)
	}
	return v
}

// String returns the urlencoded form (Starlette: str(query_params)): quote_plus
// on names and values, pairs joined by "&".
func (q QueryParams) String() string { return encodeQuery(q.items) }

// Equal compares like Starlette 1.10: the pairs are stably sorted by key and then
// compared, so the order of different keys does not matter but the order of
// values within a key does.
func (q QueryParams) Equal(o QueryParams) bool {
	return slices.Equal(stableByKey(q.items), stableByKey(o.items))
}

func stableByKey(items []KeyValue) []KeyValue {
	c := slices.Clone(items)
	sort.SliceStable(c, func(i, j int) bool { return c[i].Key < c[j].Key })
	return c
}

// encodeQuery is urllib.parse.urlencode (quote_plus for names and values).
func encodeQuery(pairs []KeyValue) string {
	if len(pairs) == 0 {
		return ""
	}
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(p.Key))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(p.Value))
	}
	return b.String()
}

// FormItem is one entry of a [FormData]: a text value, or an uploaded file when
// File is not nil.
type FormItem struct {
	Key   string
	Value string
	File  *UploadFile
}

// FormData is a parsed form (Starlette: FormData), an immutable multidict of text
// values and uploaded files in the order they were sent. The accessors follow
// Starlette's multidict: Get and Value return the LAST item of a key. A nil
// *FormData is empty.
type FormData struct {
	items []FormItem
	last  map[string]int // key -> index of the last item; built for larger forms
}

const formIndexThreshold = 16

// NewFormData builds a FormData from items.
func NewFormData(items ...FormItem) *FormData {
	f := &FormData{items: slices.Clone(items)}
	if len(f.items) > formIndexThreshold {
		f.last = make(map[string]int, len(f.items))
		for i, it := range f.items {
			f.last[it.Key] = i
		}
	}
	return f
}

func (f *FormData) lastIndex(key string) int {
	if f == nil {
		return -1
	}
	if f.last != nil {
		if i, ok := f.last[key]; ok {
			return i
		}
		return -1
	}
	for i := len(f.items) - 1; i >= 0; i-- {
		if f.items[i].Key == key {
			return i
		}
	}
	return -1
}

// Get returns the last item of key, text or file (Starlette: form.get(key)).
func (f *FormData) Get(key string) (FormItem, bool) {
	if i := f.lastIndex(key); i >= 0 {
		return f.items[i], true
	}
	return FormItem{}, false
}

// GetList returns every item of key in order (Starlette: getlist).
func (f *FormData) GetList(key string) []FormItem {
	if f == nil {
		return nil
	}
	var out []FormItem
	for _, it := range f.items {
		if it.Key == key {
			out = append(out, it)
		}
	}
	return out
}

// Has reports whether key is present, as text or as a file.
func (f *FormData) Has(key string) bool { return f.lastIndex(key) >= 0 }

// Value returns the last item of key if it is a text value. ok is false if the
// key is absent or its last item is a file.
func (f *FormData) Value(key string) (value string, ok bool) {
	if it, found := f.Get(key); found && it.File == nil {
		return it.Value, true
	}
	return "", false
}

// Values returns the text values of key in order; files are skipped.
func (f *FormData) Values(key string) []string {
	var out []string
	for _, it := range f.GetList(key) {
		if it.File == nil {
			out = append(out, it.Value)
		}
	}
	return out
}

// File returns the last item of key if it is an uploaded file.
func (f *FormData) File(key string) (*UploadFile, bool) {
	if it, found := f.Get(key); found && it.File != nil {
		return it.File, true
	}
	return nil, false
}

// Files returns the uploaded files of key in order; text values are skipped.
func (f *FormData) Files(key string) []*UploadFile {
	var out []*UploadFile
	for _, it := range f.GetList(key) {
		if it.File != nil {
			out = append(out, it.File)
		}
	}
	return out
}

// Keys returns the distinct keys in order of first appearance.
func (f *FormData) Keys() []string {
	if f == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(f.items))
	out := make([]string, 0, len(f.items))
	for _, it := range f.items {
		if _, dup := seen[it.Key]; !dup {
			seen[it.Key] = struct{}{}
			out = append(out, it.Key)
		}
	}
	return out
}

// Len returns the number of distinct keys.
func (f *FormData) Len() int { return len(f.Keys()) }

// Items returns every item in order (Starlette: multi_items()). The slice is a
// copy.
func (f *FormData) Items() []FormItem {
	if f == nil {
		return nil
	}
	return slices.Clone(f.items)
}

// Equal compares like Starlette: the items are stably sorted by key and then
// compared (files by identity).
func (f *FormData) Equal(o *FormData) bool {
	a, b := f.Items(), o.Items()
	sort.SliceStable(a, func(i, j int) bool { return a[i].Key < a[j].Key })
	sort.SliceStable(b, func(i, j int) bool { return b[i].Key < b[j].Key })
	return slices.Equal(a, b)
}

// Close closes every uploaded file and returns the joined errors (Starlette:
// await form.close()). It is idempotent.
func (f *FormData) Close() error {
	if f == nil {
		return nil
	}
	var errs []error
	for _, it := range f.items {
		if it.File != nil {
			if err := it.File.Close(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
