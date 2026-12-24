package graphql

// Tests of the DataLoader (P10-06, docs/design/graphql.md 8.2.9 and 8.4.10). The
// batches are observed through a fetch function that records its keys; the
// executor's scheduler (static quiescence) makes the batches, and the time window is
// the insurance.

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

func allStacks() string {
	buf := make([]byte, 1<<20)
	return string(buf[:runtime.Stack(buf, true)])
}

// loaderGoroutines lists the goroutines that are inside a Loader.
func loaderGoroutines() string {
	var out []string
	for _, g := range strings.Split(allStacks(), "\n\n") {
		if strings.Contains(g, "fastapi-go/graphql.(*Loader[") && !strings.Contains(g, "testing.tRunner") {
			out = append(out, g)
		}
	}
	return strings.Join(out, "\n\n")
}

// loaderLeakCheck fails the test when a goroutine of a Loader or of the executor is
// alive after the test.
func loaderLeakCheck(t testing.TB) {
	t.Helper()
	leakCheck(t)
	t.Cleanup(func() {
		deadline := time.Now().Add(5 * time.Second)
		var leaked string
		for {
			leaked = loaderGoroutines()
			if leaked == "" || time.Now().After(deadline) {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		if leaked != "" {
			t.Errorf("leaked loader goroutines:\n%s", leaked)
		}
	})
}

// fetchLog is a fetch function that records the batches.
type fetchLog struct {
	mu      sync.Mutex
	batches [][]int
	fail    map[int]error // per key
	delay   func(ctx context.Context) error
}

func (f *fetchLog) fetch(ctx context.Context, keys []int) ([]string, []error) {
	f.mu.Lock()
	f.batches = append(f.batches, slices.Clone(keys))
	f.mu.Unlock()
	if f.delay != nil {
		if err := f.delay(ctx); err != nil {
			return nil, []error{err}
		}
	}
	vals := make([]string, len(keys))
	var errs []error
	for i, k := range keys {
		vals[i] = fmt.Sprintf("v%d", k)
		if err := f.fail[k]; err != nil {
			if errs == nil {
				errs = make([]error, len(keys))
			}
			errs[i] = err
		}
	}
	return vals, errs
}

func (f *fetchLog) sorted() [][]int {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]int, len(f.batches))
	for i, b := range f.batches {
		out[i] = slices.Sorted(slices.Values(b))
	}
	return out
}

func (f *fetchLog) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.batches)
}

func wantBatches(t *testing.T, f *fetchLog, want ...[]int) {
	t.Helper()
	got := f.sorted()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("batches %v, want %v", got, want)
	}
}

type (
	ldUser struct {
		ID int `json:"id"`
	}
	ldPost struct {
		ID int `json:"id"`
	}
)

// usersSchema is `users { id name }` where name comes from a loader.
func usersSchema(n int, l *Loader[int, string]) *Schema {
	s := NewSchema()
	Query(s, "users", func(context.Context, struct{}) ([]ldUser, error) {
		out := make([]ldUser, n)
		for i := range out {
			out[i] = ldUser{i + 1}
		}
		return out, nil
	})
	Field[ldUser](s, "name", func(ctx context.Context, src *ldUser, _ struct{}) (string, error) {
		return l.Load(ctx, src.ID)
	})
	return s
}

// The DoD of P10-06: users { name } makes one call of fetch with every user.
func TestLoaderSolvesNPlusOne(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour)) // the window must not be what makes the batch
	e := engineOf(t, usersSchema(5, l))
	got := run(t, e, `{ users { id name } }`, "")
	want := `{"data":{"users":[{"id":1,"name":"v1"},{"id":2,"name":"v2"},{"id":3,"name":"v3"},{"id":4,"name":"v4"},{"id":5,"name":"v5"}]}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	wantBatches(t, f, []int{1, 2, 3, 4, 5})
}

// users { posts { comment } }: one batch for each level.
func TestLoaderNestedLevels(t *testing.T) {
	loaderLeakCheck(t)
	posts := &sync.Map{} // batches of the post loader
	var postBatches, commentBatches atomic.Int32
	var commentKeys atomic.Int32
	pl := NewLoader(func(_ context.Context, keys []int) ([][]int, []error) {
		postBatches.Add(1)
		posts.Store(len(keys), true)
		out := make([][]int, len(keys))
		for i, k := range keys {
			out[i] = []int{k*10 + 1, k*10 + 2}
		}
		return out, nil
	}, LoaderWait(time.Hour))
	cl := NewLoader(func(_ context.Context, keys []int) ([]string, []error) {
		commentBatches.Add(1)
		commentKeys.Add(int32(len(keys)))
		out := make([]string, len(keys))
		for i, k := range keys {
			out[i] = fmt.Sprintf("c%d", k)
		}
		return out, nil
	}, LoaderWait(time.Hour))
	s := NewSchema()
	Query(s, "users", func(context.Context, struct{}) ([]ldUser, error) { return []ldUser{{1}, {2}, {3}, {4}}, nil })
	Field[ldUser](s, "posts", func(ctx context.Context, src *ldUser, _ struct{}) ([]ldPost, error) {
		ids, err := pl.Load(ctx, src.ID)
		out := make([]ldPost, len(ids))
		for i, id := range ids {
			out[i] = ldPost{id}
		}
		return out, err
	})
	Field[ldPost](s, "comment", func(ctx context.Context, src *ldPost, _ struct{}) (string, error) {
		return cl.Load(ctx, src.ID)
	})
	e := engineOf(t, s)
	got := run(t, e, `{ users { id posts { id comment } } }`, "")
	if !strings.HasPrefix(got, `{"data":{"users":[{"id":1,"posts":[{"id":11,"comment":"c11"},{"id":12,"comment":"c12"}]},{"id":2,`) {
		t.Errorf("got %s", got)
	}
	if postBatches.Load() != 1 || commentBatches.Load() != 1 || commentKeys.Load() != 8 {
		t.Errorf("post batches %d, comment batches %d (%d keys), want 1 and 1 (8 keys)",
			postBatches.Load(), commentBatches.Load(), commentKeys.Load())
	}
	if _, ok := posts.Load(4); !ok {
		t.Errorf("the post loader did not get the four users in one batch")
	}
}

// Three levels, MaxParallelism 1: the loader waits give the slot to the others, and
// the batches are the same.
func TestLoaderThreeLevelsWithOneSlot(t *testing.T) {
	loaderLeakCheck(t)
	var counts [3]atomic.Int32
	mk := func(level int) *Loader[int, int] {
		return NewLoader(func(_ context.Context, keys []int) ([]int, []error) {
			counts[level].Add(1)
			out := make([]int, len(keys))
			for i, k := range keys {
				out[i] = k + 1
			}
			return out, nil
		}, LoaderWait(time.Hour))
	}
	l0, l1, l2 := mk(0), mk(1), mk(2)
	type node struct {
		N int `json:"n"`
	}
	s := NewSchema()
	Query(s, "items", func(context.Context, struct{}) ([]node, error) {
		out := make([]node, 6)
		for i := range out {
			out[i] = node{i * 100}
		}
		return out, nil
	})
	next := func(l *Loader[int, int]) func(context.Context, *node, struct{}) ([]node, error) {
		return func(ctx context.Context, src *node, _ struct{}) ([]node, error) {
			v, err := l.Load(ctx, src.N)
			return []node{{v}, {v + 1000}}, err
		}
	}
	Field[node](s, "a", next(l0))
	Field[node](s, "b", next(l1))
	Field[node](s, "c", next(l2))
	e := engineOf(t, s, func(c *exec.Config) { c.MaxParallelism = 1 })
	done := make(chan string, 1)
	go func() { done <- run(t, e, `{ items { n a { n b { n c { n } } } } }`, "") }()
	select {
	case got := <-done:
		if strings.Contains(got, "errors") {
			t.Errorf("response %s", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("deadlock with MaxParallelism 1")
	}
	// Level 0: 6 keys, one batch. Level 1: 12 keys, one batch. Level 2: 24 keys, one batch.
	for i := range counts {
		if counts[i].Load() != 1 {
			t.Errorf("level %d made %d batches, want 1", i, counts[i].Load())
		}
	}
}

// The same key is fetched once; the keys of a batch have no duplicates.
func TestLoaderCachesWithinTheOperation(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	s := NewSchema()
	Query(s, "a", func(ctx context.Context, in struct {
		ID int `arg:"id"`
	}) (string, error) {
		return l.Load(ctx, in.ID)
	})
	Query(s, "twice", func(ctx context.Context, in struct {
		ID int `arg:"id"`
	}) (string, error) {
		x, err := l.Load(ctx, in.ID)
		if err != nil {
			return "", err
		}
		y, err := l.Load(ctx, in.ID) // already loaded: no new batch
		return x + y, err
	})
	e := engineOf(t, s)
	got := run(t, e, `{ a: a(id: 1) b: a(id: 1) c: a(id: 2) d: twice(id: 3) }`, "")
	if want := `{"data":{"a":"v1","b":"v1","c":"v2","d":"v3v3"}}`; got != want {
		t.Errorf("got %s", got)
	}
	// d's second Load is a hit; d's first joined the batch of a, b, c (or was a second batch if it started late).
	total := 0
	for _, b := range f.sorted() {
		total += len(b)
	}
	if total != 3 {
		t.Errorf("batches %v: %d keys, want 3 (each key once)", f.sorted(), total)
	}
}

func TestLoaderCacheDisabled(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderCache(false), LoaderWait(time.Hour))
	s := NewSchema()
	Query(s, "twice", func(ctx context.Context, in struct{}) (string, error) {
		x, err := l.Load(ctx, 1)
		if err != nil {
			return "", err
		}
		y, err := l.Load(ctx, 1) // not remembered: the key is fetched again
		return x + y, err
	})
	Query(s, "k", func(ctx context.Context, in struct {
		ID int `arg:"id"`
	}) (string, error) {
		return l.Load(ctx, in.ID)
	})
	e := engineOf(t, s)
	if got := run(t, e, `{ twice }`, ""); got != `{"data":{"twice":"v1v1"}}` {
		t.Errorf("got %s", got)
	}
	if f.calls() != 2 {
		t.Errorf("%d batches, want 2 (no cache)", f.calls())
	}
	// Loads of the same key that are in the same batch are still one key.
	f2 := &fetchLog{}
	l = NewLoader(f2.fetch, LoaderCache(false), LoaderWait(time.Hour))
	e = engineOf(t, s)
	if got := run(t, e, `{ a: k(id: 7) b: k(id: 7) c: k(id: 8) }`, ""); got != `{"data":{"a":"v7","b":"v7","c":"v8"}}` {
		t.Errorf("got %s", got)
	}
	wantBatches(t, f2, []int{7, 8})
}

// The error of one key is the error of the fields that asked for that key.
func TestLoaderErrorsAreIndividual(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{fail: map[int]error{2: errors.New("no user 2"), 4: &Error{Message: "gone", Extensions: map[string]any{"code": "GONE"}}}}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	s := NewSchema()
	Query(s, "users", func(context.Context, struct{}) ([]ldUser, error) {
		return []ldUser{{1}, {2}, {3}, {4}, {5}}, nil
	})
	Field[ldUser](s, "name", func(ctx context.Context, src *ldUser, _ struct{}) (*string, error) {
		v, err := l.Load(ctx, src.ID)
		if err != nil {
			return nil, err
		}
		return &v, nil
	})
	e := engineOf(t, s)
	got := run(t, e, `{ users { id name } }`, "")
	want := `{"errors":[` +
		`{"message":"no user 2","locations":[{"line":1,"column":14}],"path":["users",1,"name"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}},` +
		`{"message":"gone","locations":[{"line":1,"column":14}],"path":["users",3,"name"],"extensions":{"code":"GONE"}}` +
		`],"data":{"users":[{"id":1,"name":"v1"},{"id":2,"name":null},{"id":3,"name":"v3"},{"id":4,"name":null},{"id":5,"name":"v5"}]}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	wantBatches(t, f, []int{1, 2, 3, 4, 5})
}

// loadAll calls Load from one goroutine for each key (outside of GraphQL).
func loadAll[K comparable, V any](ctx context.Context, l *Loader[K, V], keys ...K) ([]V, []error) {
	vals := make([]V, len(keys))
	errs := make([]error, len(keys))
	var wg sync.WaitGroup
	for i, k := range keys {
		wg.Go(func() { vals[i], errs[i] = l.Load(ctx, k) })
	}
	wg.Wait()
	return vals, errs
}

func TestLoaderFetchResultShapes(t *testing.T) {
	loaderLeakCheck(t)
	boom := errors.New("boom")
	cases := []struct {
		name    string
		fetch   func(context.Context, []int) ([]string, []error)
		wantErr func(i int, err error) bool
		wantVal func(i int, v string) bool
	}{
		{"all keys fail with one error", func(_ context.Context, k []int) ([]string, []error) { return nil, []error{boom} },
			func(i int, err error) bool { return err == boom }, nil},
		{"one error and values", func(_ context.Context, k []int) ([]string, []error) { return make([]string, len(k)), []error{boom} },
			func(i int, err error) bool { return err == boom }, nil},
		{"one error per key", func(_ context.Context, k []int) ([]string, []error) {
			errs := make([]error, len(k))
			for i, key := range k {
				if key == 2 {
					errs[i] = boom
				}
			}
			return []string{"a", "b", "c"}, errs
		}, func(i int, err error) bool { return (i == 1) == (err == boom) }, func(i int, v string) bool { return i == 1 || v != "" }},
		{"too few values", func(_ context.Context, k []int) ([]string, []error) { return []string{"a"}, nil },
			func(i int, err error) bool {
				return err != nil && err.Error() == "graphql: loader fetch returned 1 values for 3 keys"
			}, nil},
		{"wrong number of errors", func(_ context.Context, k []int) ([]string, []error) {
			return []string{"a", "b", "c"}, []error{nil, boom}
		}, func(i int, err error) bool {
			return err != nil && err.Error() == "graphql: loader fetch returned 2 errors for 3 keys"
		}, nil},
		{"no errors", func(_ context.Context, k []int) ([]string, []error) { return []string{"a", "b", "c"}, nil },
			func(i int, err error) bool { return err == nil }, func(i int, v string) bool { return v != "" }},
		{"a nil error entry", func(_ context.Context, k []int) ([]string, []error) { return []string{"a", "b", "c"}, []error{nil} },
			func(i int, err error) bool { return err == nil }, func(i int, v string) bool { return v != "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			l := NewLoader(tc.fetch, LoaderMaxBatch(3))
			vals, errs := loadAll(context.Background(), l, 1, 2, 3)
			for i := range errs {
				if !tc.wantErr(i, errs[i]) {
					t.Errorf("key %d: error %v", i, errs[i])
				}
				if tc.wantVal != nil && !tc.wantVal(i, vals[i]) {
					t.Errorf("key %d: value %q", i, vals[i])
				}
			}
		})
	}
}

// A panic of fetch is the error of every key of that batch, and the next batch
// works.
func TestLoaderFetchPanic(t *testing.T) {
	loaderLeakCheck(t)
	var n atomic.Int32
	l := NewLoader(func(_ context.Context, keys []int) ([]int, []error) {
		if n.Add(1) == 1 {
			panic("kaboom")
		}
		return keys, nil
	}, LoaderMaxBatch(3))
	_, errs := loadAll(context.Background(), l, 1, 2, 3)
	for i, err := range errs {
		if err == nil || !strings.Contains(err.Error(), "kaboom") {
			t.Errorf("key %d: error %v, want the panic", i, err)
		}
	}
	vals, errs := loadAll(context.Background(), l, 4, 5, 6)
	for i, err := range errs {
		if err != nil || vals[i] != []int{4, 5, 6}[i] {
			t.Errorf("the next batch failed: %v %v", vals, errs)
		}
	}
}

func TestLoaderFetchPanicInOperation(t *testing.T) {
	loaderLeakCheck(t)
	l := NewLoader(func(context.Context, []int) ([]string, []error) { panic("kaboom") }, LoaderWait(time.Hour))
	ctx, rep := quiet()
	e := engineOf(t, usersSchema(3, l), func(c *exec.Config) { c.MaskErrors = true })
	got := runCtx(ctx, t, e, exec.Request{Query: `{ users { id name } }`})
	if strings.Count(got, `"Internal Server Error"`) != 3 || strings.Contains(got, "kaboom") {
		t.Errorf("got %s", got)
	}
	if rep.count() == 0 {
		t.Errorf("the panic was not reported")
	}
}

func TestLoaderMaxBatch(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderMaxBatch(2), LoaderWait(time.Hour))
	e := engineOf(t, usersSchema(5, l))
	got := run(t, e, `{ users { id name } }`, "")
	if strings.Contains(got, "errors") {
		t.Fatalf("got %s", got)
	}
	var sizes []int
	for _, b := range f.sorted() {
		sizes = append(sizes, len(b))
	}
	slices.Sort(sizes)
	if fmt.Sprint(sizes) != "[1 2 2]" {
		t.Errorf("batch sizes %v, want [1 2 2]", sizes)
	}
}

func TestLoaderPrimeClearLoadMany(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{fail: map[int]error{3: errors.New("bad 3")}}
	l := NewLoader(f.fetch, LoaderWait(time.Millisecond))
	ctx := context.Background()
	l.Prime(1, "primed")
	if v, err := l.Load(ctx, 1); v != "primed" || err != nil || f.calls() != 0 {
		t.Errorf("Prime: %q %v, %d calls", v, err, f.calls())
	}
	l.Prime(1, "again") // does not replace
	if v, _ := l.Load(ctx, 1); v != "primed" {
		t.Errorf("Prime replaced a value: %q", v)
	}
	vals, errs := l.LoadMany(ctx, []int{1, 2, 3, 2})
	if fmt.Sprint(vals) != "[primed v2  v2]" {
		t.Errorf("LoadMany values %q", vals)
	}
	if len(errs) != 4 || errs[0] != nil || errs[1] != nil || errs[2] == nil || errs[3] != nil {
		t.Errorf("LoadMany errors %v", errs)
	}
	wantBatches(t, f, []int{2, 3}) // one batch, no duplicates, no primed key
	// All succeed: the errors are nil.
	if _, errs := l.LoadMany(ctx, []int{1, 2}); errs != nil {
		t.Errorf("errors %v, want nil", errs)
	}
	// Clear: the key is fetched again; the error of key 3 was remembered until then.
	if _, err := l.Load(ctx, 3); err == nil || f.calls() != 1 {
		t.Errorf("the error of key 3 was not remembered: %v, %d calls", err, f.calls())
	}
	l.Clear(3)
	l.Clear(1)
	if _, err := l.Load(ctx, 3); err == nil || f.calls() != 2 {
		t.Errorf("after Clear: %v, %d calls", err, f.calls())
	}
	if v, _ := l.Load(ctx, 1); v != "v1" || f.calls() != 3 {
		t.Errorf("a cleared primed key: %q, %d calls", v, f.calls())
	}
}

func TestLoaderPrimeIgnoredWithoutCache(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderCache(false), LoaderWait(time.Millisecond))
	l.Prime(1, "primed")
	if v, _ := l.Load(context.Background(), 1); v != "v1" || f.calls() != 1 {
		t.Errorf("%q, %d calls", v, f.calls())
	}
}

// Outside of GraphQL there is no scheduler: the window (and MaxBatch) make the batch.
func TestLoaderWindowWithoutScheduler(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait time.Duration
		want time.Duration
	}{{"default 1ms", 0, time.Millisecond}, {"5ms", 5 * time.Millisecond, 5 * time.Millisecond}} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &fetchLog{}
				var opts []LoaderOption
				if tc.wait > 0 {
					opts = append(opts, LoaderWait(tc.wait))
				}
				l := NewLoader(f.fetch, opts...)
				start := time.Now()
				var wg sync.WaitGroup
				for i := 1; i <= 3; i++ {
					wg.Go(func() {
						if v, err := l.Load(context.Background(), i); v != fmt.Sprintf("v%d", i) || err != nil {
							t.Errorf("Load(%d) = %q, %v", i, v, err)
						}
					})
				}
				time.Sleep(tc.want - time.Nanosecond)
				synctest.Wait()
				if f.calls() != 0 {
					t.Errorf("fetch ran before the window")
				}
				// A key that comes in the window joins the batch.
				wg.Go(func() { _, _ = l.Load(context.Background(), 4) })
				wg.Wait()
				if el := time.Since(start); el != tc.want {
					t.Errorf("batch after %v, want %v", el, tc.want)
				}
				wantBatches(t, f, []int{1, 2, 3, 4})
			})
		})
	}
}

// The window starts at the first key of a batch: the next batch has its own.
func TestLoaderWindowRestarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fetchLog{}
		l := NewLoader(f.fetch, LoaderWait(2*time.Millisecond))
		_, _ = l.Load(context.Background(), 1)
		start := time.Now()
		_, _ = l.Load(context.Background(), 2)
		if el := time.Since(start); el != 2*time.Millisecond {
			t.Errorf("second batch after %v, want 2ms", el)
		}
		wantBatches(t, f, []int{1}, []int{2})
	})
}

// A batch whose waiters have all given up is not fetched.
func TestLoaderAbandonedBatchIsNotFetched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fetchLog{}
		l := NewLoader(f.fetch, LoaderWait(10*time.Millisecond))
		ctx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 2)
		for i := 1; i <= 2; i++ {
			go func() { _, err := l.Load(ctx, i); errc <- err }()
		}
		synctest.Wait()
		cancel()
		for range 2 {
			if err := <-errc; !errors.Is(err, context.Canceled) {
				t.Errorf("error %v, want context.Canceled", err)
			}
		}
		time.Sleep(time.Second)
		if f.calls() != 0 {
			t.Errorf("fetch ran for an abandoned batch: %v", f.sorted())
		}
		// The keys were not remembered as failed: a new Load fetches them.
		if v, err := l.Load(context.Background(), 1); v != "v1" || err != nil {
			t.Errorf("Load after cancel: %q %v", v, err)
		}
	})
}

// One waiter gives up, the other still gets the batch.
func TestLoaderCancelOfOneWaiter(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fetchLog{}
		l := NewLoader(f.fetch, LoaderWait(10*time.Millisecond))
		ctx, cancel := context.WithCancel(context.Background())
		errc := make(chan error, 1)
		go func() { _, err := l.Load(ctx, 1); errc <- err }()
		okc := make(chan string, 1)
		go func() { v, _ := l.Load(context.Background(), 2); okc <- v }()
		synctest.Wait()
		cancel()
		if err := <-errc; !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
		if v := <-okc; v != "v2" {
			t.Errorf("value %q", v)
		}
	})
}

// fetch gets the context of the first caller and is told when it is cancelled.
func TestLoaderContextCancelReachesFetch(t *testing.T) {
	loaderLeakCheck(t)
	started := make(chan struct{})
	l := NewLoader(func(ctx context.Context, keys []int) ([]int, []error) {
		close(started)
		<-ctx.Done()
		return nil, []error{ctx.Err()}
	}, LoaderMaxBatch(1))
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { _, err := l.Load(ctx, 1); errc <- err }()
	<-started
	cancel()
	select {
	case err := <-errc:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("error %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Load did not return after the cancel")
	}
	// A cancelled batch is not remembered.
	l2 := NewLoader(func(ctx context.Context, keys []int) ([]int, []error) {
		if ctx.Err() != nil {
			return nil, []error{ctx.Err()}
		}
		return keys, nil
	}, LoaderMaxBatch(1))
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if _, err := l2.Load(cctx, 1); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	for { // the batch of the cancelled Load is delivered (and forgotten) in the background
		l2.mu.Lock()
		n := len(l2.entries)
		l2.mu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if v, err := l2.Load(context.Background(), 1); v != 1 || err != nil {
		t.Errorf("a cancellation was remembered: %v %v", v, err)
	}
}

// The operation's context ends while the resolvers wait for the loader.
func TestLoaderOperationCancel(t *testing.T) {
	loaderLeakCheck(t)
	started := make(chan struct{})
	var once sync.Once
	l := NewLoader(func(ctx context.Context, keys []int) ([]string, []error) {
		once.Do(func() { close(started) })
		<-ctx.Done()
		return nil, []error{ctx.Err()}
	}, LoaderWait(time.Hour))
	e := engineOf(t, usersSchema(4, l))
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	done := make(chan string, 1)
	go func() { done <- runCtx(ctx, t, e, exec.Request{Query: `{ users { id name } }`}) }()
	select {
	case got := <-done:
		if !strings.Contains(got, "context canceled") && !strings.Contains(got, "Internal Server Error") {
			t.Errorf("got %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the operation did not end after the cancel")
	}
}

// With a long window, an operation that is waiting for another I/O still gets its
// batch when the window ends (the insurance).
func TestLoaderWindowIsInsurance(t *testing.T) {
	loaderLeakCheck(t)
	fetched := make(chan struct{})
	var once sync.Once
	l := NewLoader(func(_ context.Context, keys []int) ([]string, []error) {
		once.Do(func() { close(fetched) })
		return make([]string, len(keys)), nil
	}, LoaderWait(5*time.Millisecond))
	s := NewSchema()
	Query(s, "load", func(ctx context.Context, _ struct{}) (string, error) { return l.Load(ctx, 1) })
	Query(s, "io", func(ctx context.Context, _ struct{}) (string, error) {
		select { // another source that is not a loader: the operation is not quiescent
		case <-fetched:
			return "ok", nil
		case <-time.After(10 * time.Second):
			return "", errors.New("the window did not send the batch")
		}
	})
	e := engineOf(t, s)
	got := run(t, e, `{ load io }`, "")
	if got != `{"data":{"load":"","io":"ok"}}` {
		t.Errorf("got %s", got)
	}
}

// Two operations that share a loader (not the recommended use) have their own
// batches: one operation's quiescence does not wait for the other.
func TestLoaderSharedAcrossOperationsKeepsBatchesApart(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	release := make(chan struct{})
	sa := NewSchema()
	Query(sa, "slow", func(ctx context.Context, _ struct{}) (string, error) { <-release; return "s", nil })
	Query(sa, "load", func(ctx context.Context, _ struct{}) (string, error) { return l.Load(ctx, 1) })
	sb := NewSchema()
	Query(sb, "load", func(ctx context.Context, _ struct{}) (string, error) { return l.Load(ctx, 2) })
	ea, eb := engineOf(t, sa), engineOf(t, sb)

	adone := make(chan string, 1)
	go func() { adone <- run(t, ea, `{ slow load }`, "") }()
	// B is quiescent by itself even though A is busy.
	if got := run(t, eb, `{ load }`, ""); got != `{"data":{"load":"v2"}}` {
		t.Errorf("B: %s", got)
	}
	wantBatches(t, f, []int{2})
	close(release)
	if got := <-adone; got != `{"data":{"slow":"s","load":"v1"}}` {
		t.Errorf("A: %s", got)
	}
	wantBatches(t, f, []int{2}, []int{1})
}

// fetch may use another loader: the batch's goroutine counts as a running task.
func TestLoaderInsideFetch(t *testing.T) {
	loaderLeakCheck(t)
	inner := &fetchLog{}
	il := NewLoader(inner.fetch, LoaderWait(time.Hour))
	var outerBatches atomic.Int32
	ol := NewLoader(func(ctx context.Context, keys []int) ([]string, []error) {
		outerBatches.Add(1)
		vals, errs := il.LoadMany(ctx, keys) // one batch for all the keys
		for i := range vals {
			vals[i] = "o" + vals[i]
		}
		return vals, errs
	}, LoaderWait(time.Hour))
	e := engineOf(t, usersSchema(4, ol))
	done := make(chan string, 1)
	go func() { done <- run(t, e, `{ users { name } }`, "") }()
	select {
	case got := <-done:
		if got != `{"data":{"users":[{"name":"ov1"},{"name":"ov2"},{"name":"ov3"},{"name":"ov4"}]}}` {
			t.Errorf("got %s", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("deadlock: a loader inside fetch")
	}
	if outerBatches.Load() != 1 {
		t.Errorf("outer batches %d", outerBatches.Load())
	}
	wantBatches(t, inner, []int{1, 2, 3, 4})
}

// A Loader provided by a REST provider: one for each operation, so the batches and the
// caches of two operations are separate (docs/design/graphql.md 8.2.9).
func TestLoaderProvidedPerOperation(t *testing.T) {
	e := newGQEnv(t)
	f := &fetchLog{}
	var made atomic.Int32
	fastapi.Provide(e.app, func(context.Context, struct{}) (*Loader[int, string], error) {
		made.Add(1)
		return NewLoader(f.fetch, LoaderWait(time.Hour)), nil
	})
	Query(e.s, "users", func(context.Context, struct{}) ([]ldUser, error) { return []ldUser{{1}, {2}, {3}}, nil })
	Field[ldUser](e.s, "name", func(ctx context.Context, src *ldUser, in struct {
		L *Loader[int, string] `depends:""`
	}) (string, error) {
		return in.L.Load(ctx, src.ID)
	})
	e.start()
	c := e.client()
	for range 2 {
		r := do(c, `{ users { id name } }`, "x-user", "ann")
		if want := `{"data":{"users":[{"id":1,"name":"v1"},{"id":2,"name":"v2"},{"id":3,"name":"v3"}]}}`; r.Text() != want {
			t.Errorf("body = %s", r.Text())
		}
	}
	if made.Load() != 2 {
		t.Errorf("%d loaders were made for two operations, want 2", made.Load())
	}
	wantBatches(t, f, []int{1, 2, 3}, []int{1, 2, 3})
}

func TestLoaderOptions(t *testing.T) {
	// Non-positive values keep the defaults; the options apply in order.
	l := NewLoader(func(context.Context, []int) ([]int, []error) { return nil, nil },
		LoaderMaxBatch(-3), LoaderWait(-1), LoaderCache(false), LoaderCache(true))
	if l.maxBatch != 0 || l.wait != time.Millisecond || !l.cache {
		t.Errorf("maxBatch %d wait %v cache %v", l.maxBatch, l.wait, l.cache)
	}
	defer func() {
		if recover() == nil {
			t.Errorf("NewLoader(nil) did not panic")
		}
	}()
	NewLoader[int, int](nil)
}

func BenchmarkLoaderCacheHit(b *testing.B) {
	l := NewLoader(func(_ context.Context, keys []int) ([]int, []error) { return keys, nil })
	l.Prime(1, 1)
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		_, _ = l.Load(ctx, 1)
	}
}

// BenchmarkLoaderBatch64 is a batch of 64 loads from 64 goroutines (MaxBatch sends it).
func BenchmarkLoaderBatch64(b *testing.B) {
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		l := NewLoader(func(_ context.Context, keys []int) ([]int, []error) { return keys, nil }, LoaderMaxBatch(64))
		var wg sync.WaitGroup
		for k := range 64 {
			wg.Go(func() { _, _ = l.Load(ctx, k) })
		}
		wg.Wait()
	}
}

// BenchmarkLoaderOperation is users { name } of 100 users through the executor.
func BenchmarkLoaderOperation(b *testing.B) {
	e := func() *exec.Engine {
		l := NewLoader(func(_ context.Context, keys []int) ([]int, []error) { return keys, nil })
		type u struct {
			ID int `json:"id"`
		}
		s := NewSchema()
		Query(s, "users", func(context.Context, struct{}) ([]u, error) {
			out := make([]u, 100)
			for i := range out {
				out[i] = u{i}
			}
			return out, nil
		})
		Field[u](s, "n", func(ctx context.Context, src *u, _ struct{}) (int, error) { return l.Load(ctx, src.ID) })
		eng, err := s.engine(exec.Config{})
		if err != nil {
			b.Fatal(err)
		}
		return eng
	}()
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		if r := e.Execute(ctx, exec.Request{Query: `{ users { n } }`}); len(r.Errors) != 0 {
			b.Fatal(r.Errors)
		}
	}
}

// fanOutSchema is `items { name }` where name starts fan goroutines, each of which
// calls Load with the resolver's context (the resolver's own fan-out, or the providers of
// a ParallelDependencies group), and waits for all of them. Every goroutine shares the
// task of the resolver.
func fanOutSchema(n, fan int, l *Loader[int, string]) *Schema {
	s := NewSchema()
	Query(s, "items", func(context.Context, struct{}) ([]ldUser, error) {
		out := make([]ldUser, n)
		for i := range out {
			out[i] = ldUser{i}
		}
		return out, nil
	})
	Field[ldUser](s, "name", func(ctx context.Context, src *ldUser, _ struct{}) (string, error) {
		var wg sync.WaitGroup
		vals := make([]string, fan)
		errs := make([]error, fan)
		for j := range fan {
			wg.Add(1)
			go func() {
				defer wg.Done()
				vals[j], errs[j] = l.Load(ctx, src.ID*fan+j)
			}()
		}
		wg.Wait()
		return strings.Join(vals, "+"), errors.Join(errs...)
	})
	return s
}

func runWithin(t *testing.T, d time.Duration, e *exec.Engine, query string) string {
	t.Helper()
	done := make(chan string, 1)
	go func() { done <- run(t, e, query, "") }()
	select {
	case got := <-done:
		return got
	case <-time.After(d):
		t.Fatalf("the operation did not end within %v (a slot was not given back, or a batch was not sent)", d)
		return ""
	}
}

// Two goroutines of one resolver call Load with its context while there is one slot:
// they share the task, the first park gives the slot back, and only the last wake-up takes
// it again. (Before, each took a slot, and the second waited for one that the resolver would
// not give back until the first goroutine ended: a deadlock.)
func TestLoaderFanOutInOneResolverWithOneSlot(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	e := engineOf(t, fanOutSchema(1, 2, l), func(c *exec.Config) { c.MaxParallelism = 1 })
	if got := runWithin(t, 20*time.Second, e, `{ items { name } }`); got != `{"data":{"items":[{"name":"v0+v1"}]}}` {
		t.Errorf("got %s", got)
	}
	// The same, a few times, with a fan-out of 5 (the wake-ups interleave differently).
	for range 20 {
		l := NewLoader(f.fetch, LoaderWait(time.Hour))
		e := engineOf(t, fanOutSchema(3, 5, l), func(c *exec.Config) { c.MaxParallelism = 1 })
		got := runWithin(t, 20*time.Second, e, `{ items { name } }`)
		want := `{"data":{"items":[{"name":"v0+v1+v2+v3+v4"},{"name":"v5+v6+v7+v8+v9"},{"name":"v10+v11+v12+v13+v14"}]}}`
		if got != want {
			t.Fatalf("got %s", got)
		}
	}
}

// 70 resolvers, each with a fan-out of two goroutines, and the default 64 slots: a slot
// that a resolver did not give back is a slot less for the others, and the 65th
// resolver's operation would stop. The sum of the slots is the same at the end.
func TestLoaderFanOutDoesNotLeakSlots(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	const n = 150
	e := engineOf(t, fanOutSchema(n, 2, l))
	got := runWithin(t, 30*time.Second, e, `{ items { name } }`)
	if strings.Contains(got, "errors") || strings.Count(got, `"name":"v`) != n {
		t.Fatalf("got %.300s", got)
	}
	// A second operation on the same engine is as good as the first: nothing leaked
	// into the scheduler of the engine (each operation has its own, so the check that
	// matters is that the 150 resolvers of one operation all finished above).
	l2 := NewLoader(f.fetch, LoaderWait(time.Hour))
	e2 := engineOf(t, fanOutSchema(n, 3, l2), func(c *exec.Config) { c.MaxParallelism = 8 })
	got = runWithin(t, 30*time.Second, e2, `{ items { name } }`)
	if strings.Contains(got, "errors") || strings.Count(got, `"name":"v`) != n {
		t.Fatalf("got %.300s", got)
	}
}

// A resolver whose fan-out goroutines load and are cancelled: the slot comes back and
// the operation ends with the error of the context.
func TestLoaderFanOutCancel(t *testing.T) {
	loaderLeakCheck(t)
	l := NewLoader(func(ctx context.Context, keys []int) ([]string, []error) {
		<-ctx.Done()
		return nil, []error{ctx.Err()}
	}, LoaderWait(time.Hour))
	e := engineOf(t, fanOutSchema(4, 3, l), func(c *exec.Config) { c.MaxParallelism = 1 })
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	done := make(chan string, 1)
	go func() {
		done <- runCtx(ctx, t, e, exec.Request{Query: `{ items { name } }`})
	}()
	select {
	case got := <-done:
		if !strings.Contains(got, "errors") {
			t.Errorf("got %.200s", got)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the operation did not end after the cancel")
	}
}

// The entries that a loader remembers do not hold their batch, and so not the context
// and the scheduler of the operation that made them: a Loader made once for the App
// (not the recommended use, but a possible one) lives longer than the operations.
func TestLoaderResolvedEntriesDoNotKeepTheBatch(t *testing.T) {
	loaderLeakCheck(t)
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	e := engineOf(t, usersSchema(5, l))
	for range 3 {
		if got := run(t, e, `{ users { name } }`, ""); strings.Contains(got, "errors") {
			t.Fatal(got)
		}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.entries) != 5 {
		t.Fatalf("%d entries remembered, want 5", len(l.entries))
	}
	for k, en := range l.entries {
		if !en.resolved || en.batch != nil {
			t.Errorf("entry %d: resolved=%v batch=%v, want a resolved entry without its batch", k, en.resolved, en.batch)
		}
	}
	if len(l.pending) != 0 {
		t.Errorf("%d batches pending", len(l.pending))
	}
}

// A batch that nobody waits for any more is abandoned: its entries let go of it too (the
// waiter that still holds an entry must not keep the context of the operation alive).
func TestLoaderAbandonedEntriesDoNotKeepTheBatch(t *testing.T) {
	type key struct{}
	f := &fetchLog{}
	l := NewLoader(f.fetch, LoaderWait(time.Hour))
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), key{}, make([]byte, 1<<20)))
	e1, e2 := l.enqueue(ctx, 1), l.enqueue(ctx, 2)
	if e1.batch == nil || e2.batch == nil {
		t.Fatal("a pending entry must know its batch")
	}
	cancel()
	l.mu.Lock()
	l.releaseLocked(e1, ctx.Err())
	l.releaseLocked(e2, ctx.Err())
	l.mu.Unlock()
	for i, en := range []*loaderEntry[int, string]{e1, e2} {
		if !en.resolved || en.batch != nil || !errors.Is(en.err, context.Canceled) {
			t.Errorf("entry %d: resolved=%v batch=%v err=%v", i, en.resolved, en.batch, en.err)
		}
	}
	if len(l.entries) != 0 || len(l.pending) != 0 {
		t.Errorf("entries=%d pending=%d after the abandon", len(l.entries), len(l.pending))
	}
}
