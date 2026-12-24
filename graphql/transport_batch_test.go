package graphql

// Tests of batching and automatic persisted queries (docs/design/graphql.md 8.6.4).

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func TestBatching(t *testing.T) {
	e := tpMount(t, Batching(3))
	t.Run("results in order", func(t *testing.T) {
		r := e.post(`[{"query":"{ user { name } }"},{"query":"{ hello(name: \"x\") }"},{"query":"{ user { age } }"}]`)
		wantBody(t, r, 200, `[{"data":{"user":{"name":"Patrick"}}},{"data":{"hello":"hello x"}},{"data":{"user":{"age":100}}}]`)
		wantHeader(t, r, "Content-Type", "application/json")
	})
	t.Run("a single object still works", func(t *testing.T) {
		wantBody(t, e.post(userQuery), 200, userData)
	})
	t.Run("always 200 application/json, errors inside", func(t *testing.T) {
		r := e.post(`[{"query":"{ nope }"},{"query":"{ user { name } }"},{"query":1},5,{}]`, "Accept", mtGR)
		wantBody(t, r, 400, "") // 5 elements > max 3
		r = e.post(`[{"query":"{ nope }"},{"query":1},5]`, "Accept", mtGR)
		wantBody(t, r, 200, "")
		wantHeader(t, r, "Content-Type", "application/json")
		if !strings.HasPrefix(r.Text(), `[{"errors":[{"message":"Cannot query field \"nope\"`) {
			t.Errorf("body = %s", r.Text())
		}
		for _, sub := range []string{`{"errors":[{"message":"Invalid query"}]}`, `{"errors":[{"message":"JSON body must be an object"}]}`} {
			if !strings.Contains(r.Text(), sub) {
				t.Errorf("body lacks %s: %s", sub, r.Text())
			}
		}
	})
	t.Run("a subscription is refused in the words of the single operation", func(t *testing.T) {
		r := e.post(`[{"query":"subscription { ticks }"},{"query":"{ user { name } }"}]`)
		wantBody(t, r, 200, `[{"errors":[{"message":"Subscriptions are only supported over WebSocket (graphql-transport-ws) and SSE (graphql-sse).","extensions":{"code":"BAD_REQUEST"}}]},{"data":{"user":{"name":"Patrick"}}}]`)
	})
	t.Run("too many", func(t *testing.T) {
		wantBody(t, e.post(`[{"query":"{ __typename }"},{"query":"{ __typename }"},{"query":"{ __typename }"},{"query":"{ __typename }"}]`),
			400, `{"errors":[{"message":"Too many operations in the batch (the maximum is 3)"}]}`)
	})
	t.Run("empty", func(t *testing.T) {
		wantBody(t, e.post(`[]`), 400, `{"errors":[{"message":"The batch must not be empty"}]}`)
	})
	t.Run("GET is never a batch", func(t *testing.T) {
		wantBody(t, e.get([]string{"query", "{ user { name } }"}), 200, `{"data":{"user":{"name":"Patrick"}}}`)
	})
}

func TestBatchingDisabledByDefault(t *testing.T) {
	e := tpMount(t)
	wantBody(t, e.post(`[{"query":"{ user { name } }"}]`), 400, `{"errors":[{"message":"JSON body must be an object"}]}`)
}

// Each operation of a batch has its own dependency session, ended with the request.
func TestBatchSessions(t *testing.T) {
	e := tpMount(t, Batching(4))
	r := e.post(`[{"query":"{ conn }"},{"query":"{ conn }"},{"query":"{ conn }"}]`)
	wantBody(t, r, 200, "")
	for _, id := range []string{"1", "2", "3"} {
		if !strings.Contains(r.Text(), `"conn":`+id) {
			t.Errorf("no operation got connection %s: %s", id, r.Text())
		}
	}
	for _, id := range []string{"open1", "open2", "open3", "close1", "close2", "close3"} {
		if !strings.Contains(e.ev.all(), id) {
			t.Errorf("events = %s, lacks %s", e.ev.all(), id)
		}
	}
}

// Mutations of a batch all run (their order is not defined: the operations are
// independent).
func TestBatchMutations(t *testing.T) {
	e := tpMount(t, Batching(4))
	r := e.post(`[{"query":"mutation { setName(name: \"a\") }"},{"query":"mutation { setName(name: \"b\") }"}]`)
	wantBody(t, r, 200, `[{"data":{"setName":"a"}},{"data":{"setName":"b"}}]`)
	if got := e.ev.all(); !strings.Contains(got, "setName:a") || !strings.Contains(got, "setName:b") {
		t.Errorf("events = %s", got)
	}
}

func sha(q string) string {
	h := sha256.Sum256([]byte(q))
	return hex.EncodeToString(h[:])
}

func apqExt(hash string) string {
	return `"extensions":{"persistedQuery":{"version":1,"sha256Hash":"` + hash + `"}}`
}

func TestAPQ(t *testing.T) {
	const q = `{ user { name } }`
	cache := NewAPQMemoryCache(10)
	e := tpMount(t, APQ(cache))
	h := sha(q)

	t.Run("not found, then registered, then hash only", func(t *testing.T) {
		r := e.post(`{`+apqExt(h)+`}`, "Accept", mtGR)
		wantBody(t, r, 400, `{"errors":[{"message":"PersistedQueryNotFound","extensions":{"code":"PERSISTED_QUERY_NOT_FOUND"}}]}`)
		r = e.post(`{"query":"` + q + `",` + apqExt(h) + `}`)
		wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
		r = e.post(`{` + apqExt(h) + `}`)
		wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
		if got, ok := cache.Get(t.Context(), h); !ok || got != q {
			t.Errorf("cache = %q, %v", got, ok)
		}
	})
	t.Run("not found is a 200 for application/json", func(t *testing.T) {
		wantBody(t, e.post(`{`+apqExt(sha("{ other }"))+`}`), 200,
			`{"errors":[{"message":"PersistedQueryNotFound","extensions":{"code":"PERSISTED_QUERY_NOT_FOUND"}}]}`)
	})
	t.Run("hash mismatch", func(t *testing.T) {
		r := e.post(`{"query":"{ user { age } }",`+apqExt(h)+`}`, "Accept", mtGR)
		wantBody(t, r, 400, `{"errors":[{"message":"provided sha does not match query","extensions":{"code":"BAD_REQUEST"}}]}`)
	})
	t.Run("upper case hash", func(t *testing.T) {
		wantBody(t, e.post(`{`+apqExt(strings.ToUpper(h))+`}`), 200, `{"data":{"user":{"name":"Patrick"}}}`)
	})
	t.Run("GET", func(t *testing.T) {
		r := e.get([]string{"extensions", `{"persistedQuery":{"version":1,"sha256Hash":"` + h + `"}}`})
		wantBody(t, r, 200, `{"data":{"user":{"name":"Patrick"}}}`)
	})
	t.Run("bad version", func(t *testing.T) {
		r := e.post(`{"extensions":{"persistedQuery":{"version":2,"sha256Hash":"` + h + `"}}}`)
		wantBody(t, r, 200, "")
		if !strings.Contains(r.Text(), `"errors"`) {
			t.Errorf("body = %s", r.Text())
		}
	})
	t.Run("bad hash", func(t *testing.T) {
		r := e.post(`{"extensions":{"persistedQuery":{"version":1,"sha256Hash":5}}}`, "Accept", mtGR)
		wantBody(t, r, 400, "")
	})
	t.Run("no query and no persistedQuery", func(t *testing.T) {
		wantBody(t, e.post(`{"extensions":{}}`), 400, `{"errors":[{"message":"Missing query"}]}`)
	})
	t.Run("a long query is not stored", func(t *testing.T) {
		long := "{ user { name } }" + strings.Repeat(" ", 70<<10)
		lh := sha(long)
		wantBody(t, e.post(`{"query":"`+long+`",`+apqExt(lh)+`}`), 200, `{"data":{"user":{"name":"Patrick"}}}`)
		if _, ok := cache.Get(t.Context(), lh); ok {
			t.Error("a query longer than the limit was stored")
		}
		short := "{ user { age } }" + strings.Repeat(" ", 60<<10)
		sh := sha(short)
		wantBody(t, e.post(`{"query":"`+short+`",`+apqExt(sh)+`}`), 200, `{"data":{"user":{"age":100}}}`)
		if _, ok := cache.Get(t.Context(), sh); !ok {
			t.Error("a query within the limit was not stored")
		}
	})
	t.Run("in a batch", func(t *testing.T) {
		e := tpMount(t, APQ(cache), Batching(2))
		wantBody(t, e.post(`[{`+apqExt(h)+`},{"query":"{ user { age } }"}]`), 200,
			`[{"data":{"user":{"name":"Patrick"}}},{"data":{"user":{"age":100}}}]`)
	})
}

func TestAPQNotConfigured(t *testing.T) {
	e := tpMount(t)
	h := sha("{ user { name } }")
	// Only the hash: the server does not support APQ.
	wantBody(t, e.post(`{`+apqExt(h)+`}`), 200,
		`{"errors":[{"message":"PersistedQueryNotSupported","extensions":{"code":"PERSISTED_QUERY_NOT_SUPPORTED"}}]}`)
	wantBody(t, e.post(`{`+apqExt(h)+`}`, "Accept", mtGR), 400, "")
	// A query with the extension: the extension is ignored.
	wantBody(t, e.post(`{"query":"{ user { name } }",`+apqExt(h)+`}`), 200, `{"data":{"user":{"name":"Patrick"}}}`)
}

func TestAPQMemoryCache(t *testing.T) {
	c := NewAPQMemoryCache(2)
	ctx := t.Context()
	c.Set(ctx, "a", "qa")
	c.Set(ctx, "b", "qb")
	if q, ok := c.Get(ctx, "a"); !ok || q != "qa" { // a is now the most recently used
		t.Fatalf("a = %q, %v", q, ok)
	}
	c.Set(ctx, "c", "qc") // evicts b
	if _, ok := c.Get(ctx, "b"); ok {
		t.Error("b was not evicted")
	}
	for _, k := range []string{"a", "c"} {
		if _, ok := c.Get(ctx, k); !ok {
			t.Errorf("%s was evicted", k)
		}
	}
	c.Set(ctx, "a", "qa2") // update in place
	if q, _ := c.Get(ctx, "a"); q != "qa2" {
		t.Errorf("a = %q", q)
	}
	// A cache of size 0 or less keeps nothing... but must not panic.
	z := NewAPQMemoryCache(0)
	z.Set(ctx, "x", "y")
	if _, ok := z.Get(ctx, "x"); ok {
		t.Error("zero size cache kept an entry")
	}
}

func TestAPQMemoryCacheConcurrent(t *testing.T) {
	c := NewAPQMemoryCache(8)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			for j := range 200 {
				k := string(rune('a' + (i+j)%12))
				c.Set(t.Context(), k, k)
				c.Get(t.Context(), k)
			}
		})
	}
	wg.Wait()
}

// Several operations of one request run in parallel and each reads the header, the
// cookie and the connection of the request: the lazily built caches of the request
// are warmed before the fan-out, so -race stays quiet.
func TestBatchReadsRequestInParallel(t *testing.T) {
	e := tpMount(t, Batching(16))
	var ops []string
	for range 12 {
		ops = append(ops, `{"query":"{ a: who b: who }"}`)
	}
	r := e.c.Post("/graphql", fastapitest.Body([]byte("["+strings.Join(ops, ",")+"]"), mtJSON),
		fastapitest.Header("X-User", "ann"), fastapitest.Cookie("sid", "s1"))
	wantBody(t, r, 200, "")
	if n := strings.Count(r.Text(), `"a":"ann/s1/`); n != 12 {
		t.Errorf("%d operations answered, want 12: %s", n, r.Text())
	}
}
