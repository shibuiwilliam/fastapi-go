package graphql

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// APQCache stores the queries of Apollo's Automatic Persisted Queries by the hex
// SHA-256 of their text (Apollo Server: PersistedQueryCache). The keys are lower case.
// Implement it to share the cache between servers (for example in Redis); it must be
// safe for concurrent use.
type APQCache interface {
	// Get returns the query registered for the hash.
	Get(ctx context.Context, sha256Hex string) (query string, ok bool)
	// Set registers the query for the hash.
	Set(ctx context.Context, sha256Hex, query string)
}

// NewAPQMemoryCache returns an in-memory APQCache that keeps at most maxEntries
// queries and drops the least recently used one. A size of 0 or less keeps nothing.
func NewAPQMemoryCache(maxEntries int) APQCache {
	return &apqMemory{max: maxEntries, order: list.New(), items: map[string]*list.Element{}}
}

type apqMemory struct {
	mu    sync.Mutex
	max   int
	order *list.List // front = most recently used; values are *apqEntry
	items map[string]*list.Element
}

type apqEntry struct{ hash, query string }

func (c *apqMemory) Get(_ context.Context, h string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[h]
	if !ok {
		return "", false
	}
	c.order.MoveToFront(el)
	return el.Value.(*apqEntry).query, true
}

func (c *apqMemory) Set(_ context.Context, h, q string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.max <= 0 {
		return
	}
	if el, ok := c.items[h]; ok {
		el.Value.(*apqEntry).query = q
		c.order.MoveToFront(el)
		return
	}
	c.items[h] = c.order.PushFront(&apqEntry{h, q})
	for c.order.Len() > c.max {
		last := c.order.Back()
		c.order.Remove(last)
		delete(c.items, last.Value.(*apqEntry).hash)
	}
}

// maxAPQQueryLen is the longest query text that is stored (the executor caches the
// documents of queries up to the same length). The hash of a longer query is checked and
// the query runs, but it is not registered: a client could otherwise fill a cache that
// counts entries, not bytes, with huge texts. The client then gets PersistedQueryNotFound
// for the hash alone, and keeps sending the text.
const maxAPQQueryLen = 64 << 10

// Codes of the request errors of APQ (Apollo Server).
const (
	codePersistedQueryNotFound     = "PERSISTED_QUERY_NOT_FOUND"
	codePersistedQueryNotSupported = "PERSISTED_QUERY_NOT_SUPPORTED"
)

func requestErr(code, msg string) *exec.Response {
	return &exec.Response{Errors: []*exec.ResponseError{{Message: msg, Extensions: map[string]any{"code": code}}}}
}

// resolveQuery settles the query text of one operation: the APQ protocol when the
// request carries extensions.persistedQuery, else the query as it is. It returns a
// request error (a *exec.Response without data) or an HTTP error when the operation
// cannot run.
func (m *mount) resolveQuery(ctx context.Context, p *gqlParams) (*exec.Response, *httpError) {
	var pq *jsonx.Object
	if p.extensions != nil {
		if v, ok := p.extensions.Get("persistedQuery"); ok {
			pq, _ = v.(*jsonx.Object)
			if pq == nil && !p.hasQuery {
				return requestErr(exec.CodeBadRequest, "Invalid persisted query"), nil
			}
		}
	}
	if pq == nil {
		if !p.hasQuery {
			return nil, badRequest("Missing query")
		}
		return nil, nil
	}
	given := p.query != ""
	if m.cfg.apq == nil {
		if given {
			return nil, nil // APQ is off: the extension is ignored
		}
		return requestErr(codePersistedQueryNotSupported, "PersistedQueryNotSupported"), nil
	}
	if v, _ := pq.Get("version"); !isOne(v) {
		return requestErr(exec.CodeBadRequest, "Unsupported persisted query version"), nil
	}
	hash, ok := pqHash(pq)
	if !ok {
		return requestErr(exec.CodeBadRequest, "Invalid persisted query: sha256Hash must be a string"), nil
	}
	if given {
		sum := sha256.Sum256([]byte(p.query))
		if hex.EncodeToString(sum[:]) != hash {
			return requestErr(exec.CodeBadRequest, "provided sha does not match query"), nil
		}
		if len(p.query) <= maxAPQQueryLen {
			m.cfg.apq.Set(ctx, hash, p.query)
		}
		return nil, nil
	}
	q, found := m.cfg.apq.Get(ctx, hash)
	if !found {
		return requestErr(codePersistedQueryNotFound, "PersistedQueryNotFound"), nil
	}
	p.query, p.hasQuery = q, true
	return nil, nil
}

func isOne(v any) bool {
	switch n := v.(type) {
	case int64:
		return n == 1
	case float64:
		return n == 1
	}
	return false
}

func pqHash(pq *jsonx.Object) (string, bool) {
	v, _ := pq.Get("sha256Hash")
	s, ok := v.(string)
	return strings.ToLower(s), ok
}
