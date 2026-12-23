package middleware

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"math"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// SameSite is the value of the SameSite attribute of the session cookie.
type SameSite string

// The values Starlette's same_site accepts.
const (
	// SameSiteLax is "lax", the default: the cookie is sent with top-level navigations
	// and same-site requests.
	SameSiteLax SameSite = "lax"
	// SameSiteStrict is "strict": the cookie is sent with same-site requests only.
	SameSiteStrict SameSite = "strict"
	// SameSiteNone is "none": the cookie is sent with cross-site requests too. Browsers
	// accept it only with the Secure attribute, so SessionMiddleware requires [SessionHTTPSOnly].
	SameSiteNone SameSite = "none"
)

const (
	defaultSessionCookie = "session"
	defaultSessionMaxAge = 14 * 24 * time.Hour
)

type sessionConfig struct {
	cookie      string
	maxAge      int64
	hasMaxAge   bool
	path        string
	sameSite    SameSite
	httpsOnly   bool
	domain      string
	partitioned bool
	now         func() int64 // Unix seconds; replaced by the tests
}

// SessionOption configures [SessionMiddleware].
type SessionOption func(*sessionConfig)

// SessionCookieName sets the name of the session cookie (Starlette: session_cookie; the
// default is "session"). It must be a token (letters, digits and !#$%&'*+-.^_`|~), or
// SessionMiddleware panics.
func SessionCookieName(name string) SessionOption {
	return func(c *sessionConfig) { c.cookie = name }
}

// SessionMaxAge sets how long a session cookie is valid (Starlette: max_age; the default is
// 14 days). It is the Max-Age of the cookie and the age after which a cookie is no longer
// accepted, counted from when it was signed, in whole seconds (a fraction is cut off). Zero
// is a valid value, and a negative one makes every cookie that is made expired at once.
// See [SessionNoMaxAge] for no limit.
func SessionMaxAge(d time.Duration) SessionOption {
	return func(c *sessionConfig) { c.maxAge, c.hasMaxAge = int64(d/time.Second), true }
}

// SessionNoMaxAge makes the cookie a browser session cookie: it has no Max-Age and a signed
// value never expires on the server (Starlette: max_age=None). A value that someone has
// copied stays good for as long as the secret does.
func SessionNoMaxAge() SessionOption {
	return func(c *sessionConfig) { c.maxAge, c.hasMaxAge = 0, false }
}

// SessionPath sets the Path of the cookie (Starlette: path; the default is "/"). It
// must not contain ";" or a control character, or SessionMiddleware panics. When
// the app is mounted under a prefix, give the prefix, so that the cookie of one app is not sent to its
// siblings.
func SessionPath(path string) SessionOption {
	return func(c *sessionConfig) { c.path = path }
}

// SessionSameSite sets the SameSite attribute (Starlette: same_site; the default is
// [SameSiteLax]). Any other value makes SessionMiddleware panic.
func SessionSameSite(s SameSite) SessionOption {
	return func(c *sessionConfig) { c.sameSite = s }
}

// SessionHTTPSOnly sets the Secure attribute (Starlette: https_only; the default is
// false): the browser sends the cookie only over https. Turn it on in production; it is off
// by default only because Starlette's is, and a session cookie sent over plain http can be
// read and replayed by anyone on the path.
func SessionHTTPSOnly(secure bool) SessionOption {
	return func(c *sessionConfig) { c.httpsOnly = secure }
}

// SessionDomain sets the Domain attribute (Starlette: domain; the default is none, which
// ties the cookie to the host that set it). The empty string is no domain. It must not contain
// ";", a space or a control character, or SessionMiddleware panics.
func SessionDomain(domain string) SessionOption {
	return func(c *sessionConfig) { c.domain = domain }
}

// SessionPartitioned sets the Partitioned attribute (CHIPS; Starlette: partitioned; the
// default is false). It requires Secure: without [SessionHTTPSOnly] SessionMiddleware panics
// (Starlette accepts it, but browsers drop the cookie).
func SessionPartitioned(partitioned bool) SessionOption {
	return func(c *sessionConfig) { c.partitioned = partitioned }
}

// sessionClock replaces the clock; for the tests, which compare cookies byte for byte.
func sessionClock(now func() int64) SessionOption {
	return func(c *sessionConfig) { c.now = now }
}

type sessions struct {
	signer     *timestampSigner
	cookie     string
	maxAge     int64
	hasMaxAge  bool
	path       string
	flags      string // "httponly; samesite=lax; secure; ..."
	maxAgeText string // "Max-Age=1209600; " or ""
	now        func() int64
}

// SessionMiddleware returns the middleware that keeps a [Session] in a signed cookie
// (Starlette: starlette.middleware.sessions.SessionMiddleware, which FastAPI apps use as it is).
// The cookie is the one Starlette makes: the
// JSON of the session in base64, signed and time-stamped by itsdangerous.TimestampSigner
// (HMAC-SHA1 with a key derived from secret, "django-concat"), so a cookie made by Starlette
// with the same secret is read here and one made here is read by Starlette.
//
// The session is the data of the cookie, kept by the client: it is signed, so that the
// client cannot change it, but not encrypted, so the client can read it. Keep only what the
// user may see, and keep it small (a browser refuses a cookie of more than about 4 KiB, and
// then the session is silently not saved). It cannot be revoked before max-age.
//
// secret must be a long random value that only the server knows (at least 32 bytes); anyone who
// has it can make a session for any user. An empty secret panics. There is one secret: it
// cannot be rotated without logging everyone out (itsdangerous can take a list; this does
// not), and a cookie signed with a different secret is the empty session.
//
// Access it with [SessionOf]. The cookie is read, checked and decoded the first time the
// session is used, and a request that does not use it costs nothing. A request whose
// session was used gets "Vary: Cookie", and one whose session was changed and is not empty gets
// a Set-Cookie header with the new value. A session that was emptied (cleared, or its last key
// removed) after it had been read from a valid cookie gets a Set-Cookie that deletes the
// cookie (value "null", expired in 1970); one that has not been changed gets none. A cookie
// that is not valid (bad signature, expired, not JSON, not an object) is the empty session.
//
// The cookie is HttpOnly always; its Path is "/", SameSite lax, no Domain, not Secure (see
// [SessionHTTPSOnly]) and it lasts 14 days, unless set otherwise. The cookie is not renewed
// on a request that does not change the session, so it expires 14 days after it was last
// written, not after the last visit.
//
// A WebSocket handshake can use the session (read it) but gets no Set-Cookie.
func SessionMiddleware(secret string, opts ...SessionOption) fastapi.Middleware {
	if secret == "" {
		panic("middleware.SessionMiddleware: the secret is empty")
	}
	cfg := sessionConfig{
		cookie: defaultSessionCookie, hasMaxAge: true, maxAge: int64(defaultSessionMaxAge / time.Second),
		path: "/", sameSite: SameSiteLax, now: func() int64 { return time.Now().Unix() },
	}
	for _, o := range opts {
		o(&cfg)
	}
	switch cfg.sameSite {
	case SameSiteLax, SameSiteStrict, SameSiteNone:
	default:
		panic(fmt.Sprintf("middleware.SessionMiddleware: SameSite %q is not lax, strict or none", cfg.sameSite))
	}
	if cfg.sameSite == SameSiteNone && !cfg.httpsOnly {
		panic("middleware.SessionMiddleware: SameSite=none needs SessionHTTPSOnly(true): browsers drop a SameSite=None cookie that is not Secure")
	}
	if cfg.partitioned && !cfg.httpsOnly {
		panic("middleware.SessionMiddleware: SessionPartitioned(true) needs SessionHTTPSOnly(true): browsers drop a Partitioned cookie that is not Secure")
	}
	if !validCookieName(cfg.cookie) {
		panic(fmt.Sprintf("middleware.SessionMiddleware: %q is not a cookie name", cfg.cookie))
	}
	if !validCookieAttr(cfg.path, false) || !validCookieAttr(cfg.domain, true) {
		panic("middleware.SessionMiddleware: the path or the domain has a character that cannot be in a cookie attribute")
	}
	s := &sessions{
		signer: newTimestampSigner(secret), cookie: cfg.cookie, maxAge: cfg.maxAge, hasMaxAge: cfg.hasMaxAge,
		path: cfg.path, now: cfg.now,
	}
	var f strings.Builder
	f.WriteString("httponly; samesite=" + string(cfg.sameSite))
	if cfg.httpsOnly {
		f.WriteString("; secure")
	}
	if cfg.domain != "" {
		f.WriteString("; domain=" + cfg.domain)
	}
	if cfg.partitioned {
		f.WriteString("; partitioned")
	}
	s.flags = f.String()
	if cfg.hasMaxAge {
		s.maxAgeText = "Max-Age=" + strconv.FormatInt(cfg.maxAge, 10) + "; "
	}
	return func(next http.Handler) http.Handler { return &sessionHandler{s: s, next: next} }
}

// validCookieName reports whether name is an RFC 7230 token.
func validCookieName(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z', '0' <= c && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}

// validCookieAttr reports whether v can be written after "path=" or "domain=": no control
// character and no ";" (and, for a domain, no space).
func validCookieAttr(v string, noSpace bool) bool {
	for i := 0; i < len(v); i++ {
		c := v[i]
		if c < 0x20 || c == 0x7f || c == ';' || noSpace && c == ' ' {
			return false
		}
	}
	return true
}

type sessionKey struct{}

// SessionOf returns the session of the request (Starlette: request.session). Calling it
// counts as using the session: the response gets "Vary: Cookie". It panics if the request
// did not go through [SessionMiddleware], as Starlette's assert does. The same session is
// returned for the whole request, and by a copy of it that a layer made.
func SessionOf(r *http.Request) *Session {
	s, ok := SessionFromContext(r.Context())
	if !ok {
		panic("middleware.SessionOf: SessionMiddleware must be installed to access the session")
	}
	return s
}

// SessionFromContext is [SessionOf] for the context of a request, which is what a
// handler is given (the second result is false if there is no SessionMiddleware).
func SessionFromContext(ctx context.Context) (*Session, bool) {
	s, ok := ctx.Value(sessionKey{}).(*Session)
	if ok {
		s.mu.Lock()
		s.accessed = true
		s.mu.Unlock()
	}
	return s, ok
}

type sessionHandler struct {
	s    *sessions
	next http.Handler
}

func (h *sessionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s := &Session{m: h.s, cookies: r.Header["Cookie"]}
	r = r.WithContext(context.WithValue(r.Context(), sessionKey{}, s))
	if isWebSocketUpgrade(r) {
		h.next.ServeHTTP(w, r)
		return
	}
	sw := sessionWriterPool.Get().(*sessionWriter)
	sw.ResponseWriter, sw.s, sw.started = w, s, false
	defer sw.release()
	h.next.ServeHTTP(sw, r)
	// A handler that returns without writing anything gets net/http's implicit 200, with the
	// headers of the map at this point.
	sw.start()
}

// Session is the data of a session cookie (Starlette: starlette.middleware.sessions.Session,
// a dict). Keys keep the order in which they were added, as a dict's do, and a value is JSON:
// nil, bool, string, int64, *big.Int (an integer that does not fit in int64), float64, []any and
// map[string]any (what encoding/json and Python's json.loads give). A value that is set is
// converted to these (a struct becomes a map by its JSON form; an int becomes an int64) and
// copied, so that changing what was passed in afterwards does not change the session. The
// value that [Session.Get] (or [Session.Map]) returns is the session's own, not a copy, as in
// Starlette: changing a map or slice in it changes the session's content, and it is saved only
// if something else marks the session as changed, and it races with the response being
// started if another goroutine does it. So after changing such a value, put it back with
// [Session.Set], which marks the session as changed. The methods here are safe for
// concurrent use.
//
// The session knows whether it was used ([Session.Accessed]: obtained with [SessionOf],
// or changed) and whether it was changed ([Session.Modified]), which decide what the
// middleware sends. Reading a value does not change either.
type Session struct {
	m       *sessions
	cookies []string // the Cookie headers, until the session is loaded

	mu           sync.Mutex
	loaded       bool
	initialValid bool // a valid cookie was read: Starlette's "not initial_session_was_empty"
	accessed     bool
	modified     bool
	entries      []sessionEntry
}

type sessionEntry struct {
	key string
	val any
}

// load reads the cookie the first time. s.mu is held.
func (s *Session) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	cookies := s.cookies
	s.cookies = nil
	if s.m == nil {
		return
	}
	raw, ok := cookieValue(cookies, s.m.cookie)
	if !ok {
		return
	}
	payload, ok := s.m.signer.unsign(raw, s.m.maxAge, s.m.hasMaxAge, s.m.now())
	if !ok {
		return
	}
	entries, ok := decodeSession(payload)
	if !ok {
		return
	}
	s.entries, s.initialValid = entries, true
}

// cookieValue is request.cookies[name]: of all the Cookie headers, the last cookie of that name.
func cookieValue(headers []string, name string) (v string, ok bool) {
	for _, h := range headers {
		urlx.CookieParse(h, func(n, val string) {
			if n == name {
				v, ok = val, true
			}
		})
	}
	return v, ok
}

// decodeSession is json.loads(b64decode(data)) as a session: false if the data is not a
// JSON object.
func decodeSession(payload string) ([]sessionEntry, bool) {
	raw, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(payload); err != nil {
			return nil, false
		}
	}
	v, err := jsonx.ParseOrdered(raw)
	if err != nil {
		return nil, false
	}
	obj, ok := v.(*jsonx.Object)
	if !ok {
		return nil, false
	}
	entries := make([]sessionEntry, 0, obj.Len())
	for k, val := range obj.All() {
		val = fromParsed(val)
		if checkFinite(val) != nil {
			return nil, false // a value that cannot be written back
		}
		entries = append(entries, sessionEntry{k, val})
	}
	return entries, true
}

// fromParsed turns the ordered objects of jsonx.ParseOrdered into maps.
func fromParsed(v any) any {
	switch x := v.(type) {
	case *jsonx.Object:
		m := make(map[string]any, x.Len())
		for k, e := range x.All() {
			m[k] = fromParsed(e)
		}
		return m
	case []any:
		for i, e := range x {
			x[i] = fromParsed(e)
		}
	}
	return v
}

// maxSessionDepth is how deep a value that is set may nest (a value that contains itself is
// not JSON).
const maxSessionDepth = 100

// normalizeSessionValue copies v into the types a Session holds.
func normalizeSessionValue(v any, depth int) (any, error) {
	if depth > maxSessionDepth {
		return nil, errors.New("middleware: session value is nested too deep or contains itself")
	}
	switch x := v.(type) {
	case nil, bool, string, int64:
		return x, nil
	case int:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case uint:
		return normalizeUint(uint64(x)), nil
	case uint8:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint32:
		return int64(x), nil
	case uint64:
		return normalizeUint(x), nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil, fmt.Errorf("middleware: session value %v is not JSON", x)
		}
		return x, nil
	case float32:
		return normalizeSessionValue(float64(x), depth)
	case *big.Int:
		if x == nil {
			return nil, nil
		}
		return new(big.Int).Set(x), nil
	case json.Number:
		if i, err := x.Int64(); err == nil {
			return i, nil
		}
		b, err := jsonx.Parse([]byte(x))
		if err != nil {
			return nil, fmt.Errorf("middleware: session value: %w", err)
		}
		if err := checkFinite(b); err != nil {
			return nil, err
		}
		return b, nil
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			ne, err := normalizeSessionValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[i] = ne
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, e := range x {
			ne, err := normalizeSessionValue(e, depth+1)
			if err != nil {
				return nil, err
			}
			out[k] = ne
		}
		return out, nil
	}
	b, err := jsonx.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("middleware: session value of type %T is not JSON: %w", v, err)
	}
	out, err := jsonx.Parse(b)
	if err != nil {
		return nil, fmt.Errorf("middleware: session value of type %T: %w", v, err)
	}
	if err := checkFinite(out); err != nil {
		return nil, err
	}
	return out, nil
}

// checkFinite reports a number that is too big for a float64 (1e999 parses as +Inf, which is not
// JSON) anywhere in v, a value that jsonx.Parse made.
func checkFinite(v any) error {
	switch x := v.(type) {
	case float64:
		if math.IsInf(x, 0) || math.IsNaN(x) {
			return errors.New("middleware: session value is a number that is out of range")
		}
	case []any:
		for _, e := range x {
			if err := checkFinite(e); err != nil {
				return err
			}
		}
	case map[string]any:
		for _, e := range x {
			if err := checkFinite(e); err != nil {
				return err
			}
		}
	}
	return nil
}

func normalizeUint(x uint64) any {
	if x <= math.MaxInt64 {
		return int64(x)
	}
	return new(big.Int).SetUint64(x)
}

func (s *Session) index(key string) int {
	for i := range s.entries {
		if s.entries[i].key == key {
			return i
		}
	}
	return -1
}

// markModified is Session.mark_modified. s.mu is held.
func (s *Session) markModified() { s.accessed, s.modified = true, true }

// Get returns the value of key (dict.get). The value is the session's own, not a copy: a
// map or slice that is changed in place changes the session, without marking it as changed
// (and without any locking). Change a copy and [Session.Set] it, or call Set again after the
// change.
func (s *Session) Get(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if i := s.index(key); i >= 0 {
		return s.entries[i].val, true
	}
	return nil, false
}

// Set sets key to v (session[key] = v). An existing key keeps its place. It is a change
// even if the value is the same. It returns an error, and changes nothing, if v is not JSON
// (a channel, a NaN, a value that contains itself).
func (s *Session) Set(key string, v any) error {
	nv, err := normalizeSessionValue(v, 0)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.markModified()
	s.setLocked(key, nv)
	return nil
}

func (s *Session) setLocked(key string, nv any) {
	if i := s.index(key); i >= 0 {
		s.entries[i].val = nv
		return
	}
	s.entries = append(s.entries, sessionEntry{key, nv})
}

// Delete removes key (del session[key]) and reports whether it was there; the session is
// changed only if it was.
func (s *Session) Delete(key string) bool {
	_, ok := s.Pop(key)
	return ok
}

// Pop removes key and returns its value (session.pop(key, None)); the session is changed
// only if the key was there.
func (s *Session) Pop(key string) (any, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	i := s.index(key)
	if i < 0 {
		return nil, false
	}
	s.markModified()
	v := s.entries[i].val
	s.entries = slices.Delete(s.entries, i, i+1)
	return v, true
}

// PopItem removes the last key that was added and returns it with its value
// (session.popitem()); ok is false, and nothing changes, if the session is empty.
func (s *Session) PopItem() (key string, val any, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if len(s.entries) == 0 {
		return "", nil, false
	}
	e := s.entries[len(s.entries)-1]
	s.entries = s.entries[:len(s.entries)-1]
	s.markModified()
	return e.key, e.val, true
}

// Clear removes everything (session.clear()). It is a change even if the session was empty.
func (s *Session) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.markModified()
	s.entries = nil
}

// Update sets every key of m (session.update(m)); the keys that are new are added in sorted
// order, as a Go map has none. It is a change even if m is empty. If a value is not JSON the
// error is returned and nothing is changed.
func (s *Session) Update(m map[string]any) error {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	vals := make([]any, len(keys))
	for i, k := range keys {
		nv, err := normalizeSessionValue(m[k], 0)
		if err != nil {
			return fmt.Errorf("%q: %w", k, err)
		}
		vals[i] = nv
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.markModified()
	for i, k := range keys {
		s.setLocked(k, vals[i])
	}
	return nil
}

// SetDefault returns the value of key, setting it to v first if it is missing
// (session.setdefault(key, v)); the session is changed only if it was missing.
func (s *Session) SetDefault(key string, v any) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if i := s.index(key); i >= 0 {
		return s.entries[i].val, nil
	}
	nv, err := normalizeSessionValue(v, 0)
	if err != nil {
		return nil, err
	}
	s.markModified()
	s.entries = append(s.entries, sessionEntry{key, nv})
	return nv, nil
}

// Len is the number of keys.
func (s *Session) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return len(s.entries)
}

// Keys returns the keys in the order they were added.
func (s *Session) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	keys := make([]string, len(s.entries))
	for i, e := range s.entries {
		keys[i] = e.key
	}
	return keys
}

// All iterates over the keys and values in the order they were added, on a snapshot (the
// session may be changed in the loop).
func (s *Session) All() iter.Seq2[string, any] {
	s.mu.Lock()
	s.load()
	snap := slices.Clone(s.entries)
	s.mu.Unlock()
	return func(yield func(string, any) bool) {
		for _, e := range snap {
			if !yield(e.key, e.val) {
				return
			}
		}
	}
}

// Map returns the session as a new map (dict(request.session)), for a JSON response. The
// map is new; the values in it are the session's own (see [Session.Get]).
func (s *Session) Map() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	m := make(map[string]any, len(s.entries))
	for _, e := range s.entries {
		m[e.key] = e.val
	}
	return m
}

// MarshalJSON writes the session as a JSON object, in the order of the keys, so that it
// can be returned in a response.
func (s *Session) MarshalJSON() ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	o := jsonx.NewObject()
	for _, e := range s.entries {
		o.Set(e.key, e.val)
	}
	return o.MarshalJSON()
}

// Accessed reports whether the session was used: obtained with [SessionOf], or changed.
func (s *Session) Accessed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.accessed
}

// Modified reports whether the session was changed.
func (s *Session) Modified() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.modified
}

// sharedVaryCookie is the one-element slice that responses share (capacity 1, so that
// Header.Add reallocates; nothing may assign to an element).
var sharedVaryCookie = []string{"Cookie"}[:1:1]

const expiredDate = "expires=Thu, 01 Jan 1970 00:00:00 GMT; "

// commit is the send_wrapper of SessionMiddleware at the start of the response.
func (s *Session) commit(h http.Header) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.accessed {
		return
	}
	addVary(h, "Cookie", sharedVaryCookie)
	if !s.modified {
		return
	}
	m := s.m
	switch {
	case len(s.entries) > 0:
		var buf []byte
		buf = append(buf, '{')
		for i, e := range s.entries {
			if i > 0 {
				buf = append(buf, ", "...)
			}
			buf = appendPyString(buf, e.key)
			buf = append(buf, ": "...)
			var err error
			if buf, err = appendPyJSON(buf, e.val); err != nil {
				panic(fmt.Errorf("middleware: session cannot be saved: %w", err)) // values are checked when set
			}
		}
		buf = append(buf, '}')
		data := m.signer.sign(base64.StdEncoding.EncodeToString(buf), uint64(max(m.now(), 0)))
		h.Add("Set-Cookie", m.cookie+"="+data+"; path="+m.path+"; "+m.maxAgeText+m.flags)
	case s.initialValid:
		// The session has been cleared.
		h.Add("Set-Cookie", m.cookie+"=null; path="+m.path+"; "+expiredDate+m.flags)
	}
}

// sessionWriter commits the session when the response starts. It keeps Flush, ReadFrom,
// Hijack and Unwrap of the writer below.
type sessionWriter struct {
	http.ResponseWriter
	s       *Session
	started bool
}

var sessionWriterPool = sync.Pool{New: func() any { return new(sessionWriter) }}

func (w *sessionWriter) release() {
	*w = sessionWriter{}
	sessionWriterPool.Put(w)
}

func (w *sessionWriter) start() {
	if !w.started {
		w.started = true
		w.s.commit(w.Header())
	}
}

// WriteHeader implements http.ResponseWriter; interim responses pass untouched.
func (w *sessionWriter) WriteHeader(code int) {
	if !informational(code) {
		w.start()
	}
	w.ResponseWriter.WriteHeader(code)
}

// Write implements http.ResponseWriter.
func (w *sessionWriter) Write(p []byte) (int, error) {
	w.start()
	return w.ResponseWriter.Write(p)
}

// Flush implements http.Flusher.
func (w *sessionWriter) Flush() { _ = w.FlushError() }

// FlushError is used by http.ResponseController.
func (w *sessionWriter) FlushError() error {
	w.start()
	return flush(w.ResponseWriter)
}

// ReadFrom implements io.ReaderFrom (it keeps sendfile).
func (w *sessionWriter) ReadFrom(r io.Reader) (int64, error) {
	w.start()
	return readFrom(w.ResponseWriter, r)
}

// Hijack implements http.Hijacker.
func (w *sessionWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

// Unwrap returns the writer below, for http.ResponseController.
func (w *sessionWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
