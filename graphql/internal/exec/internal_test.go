package exec

import (
	"context"
	"math/big"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/model"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

func TestDocCacheIsAnLRU(t *testing.T) {
	t.Parallel()
	c := newDocCache(2)
	a, b, d := &document{}, &document{}, &document{}
	c.put("a", a)
	c.put("b", b)
	if c.get("a") != a { // a is now the most recent
		t.Fatal("a missing")
	}
	c.put("d", d) // evicts b
	if c.get("b") != nil || c.get("a") != a || c.get("d") != d || c.size() != 2 {
		t.Errorf("size %d, b=%v", c.size(), c.get("b"))
	}
	off := newDocCache(-1)
	off.put("a", a)
	if off.get("a") != nil || off.size() != 0 {
		t.Error("a negative size turns the cache off")
	}
}

func TestDocumentsAreCachedFailuresIncluded(t *testing.T) {
	t.Parallel()
	b := model.NewBuilder(model.Config{AutoCamelCase: true})
	b.Root(model.OpQuery, "a", reflect.TypeFor[string](), nil, model.FieldMeta{})
	ms, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(ms, Config{DocumentCacheSize: 2})
	if err != nil {
		t.Fatal(err)
	}
	ok, bad := e.document(context.Background(), "{ a }"), e.document(context.Background(), "{ nope }")
	if e.document(context.Background(), "{ a }") != ok || e.document(context.Background(), "{ nope }") != bad {
		t.Error("the same text must give the same document, a failure too")
	}
	if len(bad.errs) != 1 || bad.q != nil {
		t.Errorf("the failure is cached with its errors: %+v", bad.errs)
	}
	e.document(context.Background(), "{ __typename }")
	if e.docs.size() != 2 {
		t.Errorf("cache size %d, want 2 (the LRU limit)", e.docs.size())
	}
	long := "{ a " + strings.Repeat(" ", maxCachedQueryLen) + "}"
	e.document(context.Background(), long)
	if e.docs.get(long) != nil {
		t.Error("a very long query must not be cached")
	}
}

func TestPathSliceAndString(t *testing.T) {
	t.Parallel()
	var root *path
	p := root.field("a").index(2).field("b")
	if got := p.slice(); !reflect.DeepEqual(got, []any{"a", 2, "b"}) {
		t.Errorf("slice %v", got)
	}
	if got := p.String(); got != "a[2].b" {
		t.Errorf("String %q", got)
	}
	if len(root.slice()) != 0 {
		t.Error("the root path is empty")
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ in, want any }{
		{int(3), int64(3)}, {uint8(4), int64(4)}, {float32(1.5), float64(1.5)}, {uint64(1 << 63), new(big.Int).SetUint64(1 << 63)},
		{big.NewInt(7), int64(7)}, {"x", "x"}, {nil, nil},
	} {
		if got := normalize(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("normalize(%v) = %#v, want %#v", tc.in, got, tc.want)
		}
	}
}

// The accounting of the scheduler (docs/design/graphql.md 8.4.10): a hook runs when no
// task is running, and a parent that waits for its children does not make a false
// quiescence when the last child ends.
func TestSchedulerAccounting(t *testing.T) {
	t.Parallel()
	s := newScheduler(2)
	s.running = 1
	fired := 0
	s.OnQuiescent(func() { fired++ })

	j := s.newJoin()
	j.fork()
	j.fork()
	if s.Running() != 3 {
		t.Fatalf("running %d, want 3", s.Running())
	}
	done := make(chan struct{})
	go func() { j.wait(); close(done) }()
	for s.Running() != 2 { // the parent stopped counting while it waits
		time.Sleep(time.Millisecond)
	}
	j.childDone()
	if fired != 0 {
		t.Fatal("hook fired while a child was running")
	}
	j.childDone() // the last child counts for the parent in the same step
	<-done
	if fired != 0 || s.Running() != 1 {
		t.Errorf("fired=%d running=%d, want 0 and 1 (no false quiescence)", fired, s.Running())
	}

	// a parked task: the hook runs when the last running task parks
	tk := s.newTask()
	if err := tk.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	tk.Park()
	if fired != 1 || s.Running() != 0 {
		t.Errorf("fired=%d running=%d, want 1 and 0", fired, s.Running())
	}
	tk.WillWake(1)
	if err := tk.Reacquire(context.Background()); err != nil || s.Running() != 1 {
		t.Errorf("reacquire: %v running=%d", err, s.Running())
	}
	tk.release()
	tk.release() // releasing twice must not unblock a slot it does not hold
	if len(s.sem) != 0 {
		t.Errorf("slots held: %d", len(s.sem))
	}
	// a count never goes below zero
	s.Ended()
	s.Ended()
	if s.Running() != 0 {
		t.Errorf("running %d", s.Running())
	}
}

func TestTaskAcquireGivesUpWithTheContext(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScheduler(1)
		a, b := s.newTask(), s.newTask()
		if err := a.acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := b.acquire(ctx); err == nil {
			t.Error("a second slot must not be available")
		}
		if b.isHeld() {
			t.Error("a task that gave up must not hold a slot")
		}
		a.release()
		if err := b.acquire(context.Background()); err != nil {
			t.Error(err)
		}
		b.release()
	})
}

func TestSlotsAreServedInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScheduler(1)
		first := s.newTask()
		_ = first.acquire(context.Background())
		var mu sync.Mutex
		var order []int
		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			tk := s.newTask()
			wg.Add(1)
			go func() {
				defer wg.Done()
				_ = tk.acquire(context.Background())
				mu.Lock()
				order = append(order, i)
				mu.Unlock()
				tk.release()
			}()
			time.Sleep(time.Millisecond) // let it queue up
		}
		first.release()
		wg.Wait()
		if !reflect.DeepEqual(order, []int{0, 1, 2, 3}) {
			t.Errorf("order %v", order)
		}
	})
}

// inspect (docs/design/graphql.md 8.9): small values are shown whole, large ones are
// cut so that an error is not much larger than a line.
func TestInspectCutsLargeValues(t *testing.T) {
	t.Parallel()
	obj := jsonx.NewObject()
	obj.Set("a", int64(1)).Set("b", []any{"x", true, nil}).Set("c", jsonx.NewObject().Set("d", 1.5))
	for _, tc := range []struct {
		in   any
		want string
	}{
		{nil, "null"},
		{"x", `"x"`},
		{int64(3), "3"},
		{1.5, "1.5"},
		{true, "true"},
		{obj, `{"a":1,"b":["x",true,null],"c":{"d":1.5}}`},
		{[]any{int64(1), []any{int64(2), []any{int64(3), []any{int64(4)}}}}, `[1,[2,[3,[Array]]]]`},
		{map[string]any{"b": int64(2), "a": int64(1)}, `{"a":1,"b":2}`},
		{strings.Repeat("é", 200), `"` + strings.Repeat("é", 50) + `..."`},
		{[]any{int64(0), int64(1), int64(2), int64(3), int64(4), int64(5), int64(6), int64(7), int64(8), int64(9), int64(10), int64(11)}, `[0,1,2,3,4,5,6,7,8,9,... 2 more items]`},
	} {
		if got := inspect(tc.in); got != tc.want {
			t.Errorf("inspect(%v)\n got  %s\n want %s", tc.in, got, tc.want)
		}
	}
	big := jsonx.NewObject()
	for i := 0; i < 1000; i++ {
		big.Set(strings.Repeat("k", 500)+strconv.Itoa(i), strings.Repeat("v", 5000))
	}
	got := inspect(big)
	if len(got) > 2*inspectBudget {
		t.Errorf("a megabyte object is shown with %d bytes", len(got))
	}
	if !strings.Contains(got, "more properties") {
		t.Errorf("the cut is not marked: %.200s", got)
	}
	if got := clip(strings.Repeat("x", 300)); len(got) != inspectMaxString+3 {
		t.Errorf("clip: %d bytes", len(got))
	}
	if got := cutUTF8("aé", 2); got != "a" {
		t.Errorf("cutUTF8 must not split a rune: %q", got)
	}
}

func testEngine(t *testing.T, cfg Config) *Engine {
	t.Helper()
	b := model.NewBuilder(model.Config{AutoCamelCase: true})
	b.Root(model.OpQuery, "a", reflect.TypeFor[string](), nil, model.FieldMeta{})
	ms, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(ms, cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// Concurrent requests for one text compile it once (single flight); the compilation
// is shared with every caller that arrives while it runs, whatever the cache does.
func TestCompileIsSharedByConcurrentCallers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := testEngine(t, Config{DocumentCacheSize: -1}) // no cache: only the flight can share
		release := make(chan struct{})
		e.compileHook = func() { <-release }
		const callers = 32
		docs := make([]*document, callers)
		var wg sync.WaitGroup
		for i := 0; i < callers; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				docs[i] = e.document(context.Background(), "{ a }")
			}()
		}
		synctest.Wait() // the leader is in the hook, the others wait for it
		close(release)
		wg.Wait()
		if n := e.compiles.Load(); n != 1 {
			t.Errorf("%d compilations, want 1", n)
		}
		for i, d := range docs {
			if d != docs[0] || d == nil {
				t.Fatalf("caller %d got a different document", i)
			}
		}
		if len(e.flights) != 0 {
			t.Errorf("%d flights left", len(e.flights))
		}
		// another text is another compilation, and a text after the flight is compiled again (no cache)
		e.compileHook = nil
		e.document(context.Background(), "{ a }")
		if n := e.compiles.Load(); n != 2 {
			t.Errorf("%d compilations, want 2", n)
		}
	})
}

// A compilation that panics ends its flight: the callers that wait do not hang, and
// the next call compiles again.
func TestCompilePanicEndsTheFlight(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		e := testEngine(t, Config{})
		first := true
		e.compileHook = func() {
			if first {
				first = false
				panic("compile boom")
			}
		}
		func() {
			defer func() {
				if r := recover(); r != "compile boom" {
					t.Errorf("recovered %v", r)
				}
			}()
			e.document(context.Background(), "{ a }")
		}()
		if len(e.flights) != 0 {
			t.Fatalf("%d flights left after a panic", len(e.flights))
		}
		if d := e.document(context.Background(), "{ a }"); d == nil || len(d.errs) != 0 {
			t.Errorf("the next call must compile again: %+v", d)
		}
	})
}

func TestDocCacheSecondChanceAndBytes(t *testing.T) {
	t.Parallel()
	// a document that was used since it was last looked at survives one round of
	// eviction; one that was not used goes first
	c := newDocCache(3)
	docs := map[string]*document{"a": {}, "b": {}, "c": {}, "d": {}, "e": {}}
	for _, k := range []string{"a", "b", "c"} {
		c.put(k, docs[k])
	}
	c.get("a")
	c.get("b")
	c.put("d", docs["d"]) // c is the oldest that was not used
	if c.get("c") != nil || c.get("a") == nil || c.get("b") == nil || c.get("d") == nil || c.size() != 3 {
		t.Errorf("size %d: c must be the one that went", c.size())
	}

	// the estimated memory is bounded too: a few large documents do not fit
	big := newDocCache(100)
	big.maxBytes = 3000
	long := "{ " + strings.Repeat("a ", 400) + "}"
	for i := 0; i < 5; i++ {
		big.put(long+strings.Repeat(" ", i), &document{})
	}
	if big.bytes > big.maxBytes || big.size() >= 5 || big.size() == 0 {
		t.Errorf("bytes %d of %d, %d documents", big.bytes, big.maxBytes, big.size())
	}
	// an entry that is larger than the whole budget is not cached
	huge := newDocCache(100)
	huge.maxBytes = 100
	huge.put(long, &document{})
	if huge.size() != 0 || huge.bytes != 0 {
		t.Errorf("a document that cannot fit was cached: %d, %d", huge.size(), huge.bytes)
	}
	// replacing an entry keeps the accounting
	rep := newDocCache(10)
	rep.put("a", &document{})
	before := rep.bytes
	rep.put("a", &document{})
	if rep.bytes != before || rep.size() != 1 {
		t.Errorf("bytes %d, want %d", rep.bytes, before)
	}
}

// Reads of the cache do not exclude each other, and the writers do not race with them.
func TestDocCacheConcurrentUse(t *testing.T) {
	t.Parallel()
	c := newDocCache(16)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				k := strconv.Itoa((g*7 + i) % 40)
				if c.get(k) == nil {
					c.put(k, &document{})
				}
			}
		}()
	}
	wg.Wait()
	if c.size() > 16 {
		t.Errorf("size %d over the limit", c.size())
	}
}

func TestEstimateSizeGrowsWithTheDocument(t *testing.T) {
	t.Parallel()
	e := testEngine(t, Config{})
	small := estimateSize(e.document(context.Background(), "{ a }"))
	large := estimateSize(e.document(context.Background(), "{ a b: a c: a @skip(if: false) ... { a } ...F } fragment F on Query { a }"))
	if d := e.document(context.Background(), "{ a b: a c: a @skip(if: false) ... { a } ...F } fragment F on Query { a }"); len(d.errs) > 0 {
		t.Fatalf("the document is not valid: %+v", d.errs[0])
	}
	if small <= 0 || large <= small {
		t.Errorf("small %d, large %d", small, large)
	}
	if bad := estimateSize(e.document(context.Background(), "{ nope }")); bad <= 0 {
		t.Errorf("a failure has a size: %d", bad)
	}
}

// A task may be parked by one goroutine while another one releases it (-race).
func TestTaskIsSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	s := newScheduler(1)
	s.running = 1
	tk := s.newTask()
	for i := 0; i < 200; i++ {
		if err := tk.acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for j := 0; j < 3; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				tk.release()
				_ = tk.isHeld()
			}()
		}
		wg.Wait()
		if tk.isHeld() || len(s.sem) != 0 {
			t.Fatalf("round %d: held=%v slots=%d", i, tk.isHeld(), len(s.sem))
		}
	}
}

// The cost saturates and the walk memoizes the fragments.
func TestSaturatingArithmetic(t *testing.T) {
	t.Parallel()
	if satAdd(maxCost, 1) != maxCost || satAdd(maxCost-1, 1) != maxCost || satAdd(2, 3) != 5 {
		t.Error("satAdd")
	}
	if satMul(maxCost/2+1, 2) != maxCost || satMul(1<<31, 1<<31) != 1<<62 || satMul(0, maxCost) != 0 {
		t.Error("satMul")
	}
}

func TestOnQuiescentOnceAndDetachTask(t *testing.T) {
	s := newScheduler(1)
	fired := 0
	key := new(int)
	if !s.OnQuiescentOnce(key, func() { fired++ }) || s.OnQuiescentOnce(key, func() { fired += 10 }) {
		t.Fatal("the same key must register once")
	}
	if !s.OnQuiescentOnce(new(int), func() { fired += 100 }) {
		t.Fatal("another key must register")
	}
	s.Spawned()
	s.Ended()
	if fired != 101 {
		t.Errorf("fired %d, want 101", fired)
	}
	ctx := context.WithValue(context.Background(), keySched, s)
	ctx = context.WithValue(ctx, keyField, &fieldCtx{info: &ResolveInfo{}, task: s.newTask()})
	d := DetachTask(ctx)
	if SchedulerFrom(d) != s || TaskFrom(d) != nil || InfoFrom(d) != nil {
		t.Errorf("DetachTask kept the task or lost the scheduler")
	}
	if TaskFrom(ctx) == nil {
		t.Errorf("DetachTask changed the parent context")
	}
}

// Several goroutines of one resolver park its task (a fan-out that calls Load, or the
// providers of a parallel group): the task gives its slot back once and takes one slot
// again, and counts as one running task however many goroutines wait for it.
func TestTaskParkedByManyGoroutinesCountsOnce(t *testing.T) {
	t.Parallel()
	s := newScheduler(1)
	s.running = 2 // this task and another one that keeps running
	fired := 0
	s.OnQuiescent(func() { fired++ })
	tk := s.newTask()
	if err := tk.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	tk.Park()
	tk.Park()
	tk.Park()
	if s.Running() != 1 || fired != 0 || len(s.sem) != 0 {
		t.Fatalf("after 3 parks: running=%d fired=%d slots=%d, want 1, 0, 0", s.Running(), fired, len(s.sem))
	}
	// Woken one by one: the task counts again only when the last one is announced.
	tk.WillWake(1)
	tk.WillWake(1)
	if s.Running() != 1 {
		t.Fatalf("running=%d with a goroutine still parked, want 1", s.Running())
	}
	tk.WillWake(1)
	if s.Running() != 2 {
		t.Fatalf("running=%d after the last wake, want 2", s.Running())
	}
	// Only the last Reacquire takes the slot (there is one slot: a second take would hang).
	for i := range 3 {
		if err := tk.Reacquire(context.Background()); err != nil {
			t.Fatal(err)
		}
		if want := i == 2; tk.isHeld() != want {
			t.Fatalf("after reacquire %d: held=%v, want %v", i, tk.isHeld(), want)
		}
	}
	tk.release()
	if len(s.sem) != 0 || s.Running() != 2 {
		t.Errorf("slots=%d running=%d, want 0 and 2", len(s.sem), s.Running())
	}
}

// The announcement of the wake-up may come before the Park of a waiter (the loader
// delivers between the registration and the park): the count is the same.
func TestTaskWillWakeBeforePark(t *testing.T) {
	t.Parallel()
	s := newScheduler(2)
	s.running = 1
	tk := s.newTask()
	_ = tk.acquire(context.Background())
	tk.WillWake(1)
	tk.Park()
	if s.Running() != 1 {
		t.Errorf("running=%d, want 1 (woken before it parked)", s.Running())
	}
	if err := tk.Reacquire(context.Background()); err != nil || !tk.isHeld() || s.Running() != 1 {
		t.Errorf("reacquire: %v held=%v running=%d", err, tk.isHeld(), s.Running())
	}
	tk.release()
}

// A task that is parked already and parks again may be what makes the operation
// quiescent: the hooks run for it.
func TestTaskParkWhileParkedNotifiesQuiescence(t *testing.T) {
	t.Parallel()
	s := newScheduler(2)
	s.running = 2 // the task and a batch goroutine
	fired := 0
	s.OnQuiescent(func() { fired++ })
	tk := s.newTask()
	_ = tk.acquire(context.Background())
	tk.Park() // running 1: the batch goroutine
	s.Ended() // the batch goroutine ends: nothing runs, the hook fires
	if fired != 1 || s.Running() != 0 {
		t.Fatalf("fired=%d running=%d, want 1 and 0", fired, s.Running())
	}
	// Another goroutine of the task parks while nothing runs: the hooks run again, so a
	// batch that it started is not left to the time window.
	tk.Park()
	if fired != 2 {
		t.Errorf("fired=%d, want 2: the second Park did not notify", fired)
	}
}

// A Park that comes while a Reacquire waits for a slot (it was the last of the earlier
// parks) must not leave a slot behind.
func TestTaskParkDuringReacquireLeavesNoSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScheduler(1)
		s.running = 3
		other := s.newTask()
		_ = other.acquire(context.Background()) // the only slot
		tk := s.newTask()
		tk.parked = 1 // a goroutine of tk is parked, and was woken
		tk.woken = 1
		reacquired := make(chan error, 1)
		go func() { reacquired <- tk.Reacquire(context.Background()) }() // waits for the slot
		synctest.Wait()
		tk.Park() // another goroutine parks while that one waits
		other.release()
		if err := <-reacquired; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if tk.isHeld() || len(s.sem) != 0 {
			t.Errorf("a parked task holds a slot: held=%v slots=%d", tk.isHeld(), len(s.sem))
		}
		tk.WillWake(1)
		if err := tk.Reacquire(context.Background()); err != nil || !tk.isHeld() {
			t.Errorf("the last reacquire: %v held=%v", err, tk.isHeld())
		}
		tk.release()
		if len(s.sem) != 0 {
			t.Errorf("slots=%d", len(s.sem))
		}
	})
}

// Two Reacquires of one task wait for a slot at the same time: the first was the last of
// the earlier parks, then another goroutine parked and was woken, and its Reacquire is the
// last one again. When the slot comes to the first, the task holds it, and the second must
// return at once instead of waiting for a second slot: with one slot (or when the other
// slots are taken) the task's own slot would never be given back, because the resolver
// waits for this very goroutine (a deadlock that showed up as a hung operation in CI).
func TestTaskTwoReacquiresWaitingForOneSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := newScheduler(1)
		s.running = 3
		other := s.newTask()
		_ = other.acquire(context.Background()) // the only slot
		tk := s.newTask()
		tk.parked = 1 // a goroutine of tk is parked, and was woken
		tk.woken = 1
		first := make(chan error, 1)
		go func() { first <- tk.Reacquire(context.Background()) }() // the last: waits for the slot
		synctest.Wait()
		second := make(chan error, 1)
		go func() {
			tk.Park() // another goroutine parks and is woken at once
			tk.WillWake(1)
			second <- tk.Reacquire(context.Background()) // the last again: waits for the slot
		}()
		synctest.Wait()
		other.release() // one slot, two waiters of the same task
		for i, c := range []chan error{first, second} {
			select {
			case err := <-c:
				if err != nil {
					t.Errorf("reacquire %d: %v", i, err)
				}
			case <-time.After(time.Minute):
				t.Fatalf("reacquire %d is waiting for a second slot that its own task holds", i)
			}
		}
		if !tk.isHeld() || len(s.sem) != 1 {
			t.Errorf("the task must hold exactly one slot: held=%v slots=%d", tk.isHeld(), len(s.sem))
		}
		tk.release()
		if len(s.sem) != 0 {
			t.Errorf("slots=%d", len(s.sem))
		}
	})
}

// The accounting holds under many goroutines that park and are woken at random.
func TestTaskFanOutIsRaceFree(t *testing.T) {
	t.Parallel()
	s := newScheduler(2)
	s.running = 1
	tk := s.newTask()
	for round := 0; round < 50; round++ {
		if err := tk.acquire(context.Background()); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				tk.Park()
				tk.WillWake(1)
				if err := tk.Reacquire(context.Background()); err != nil {
					t.Error(err)
				}
			}()
		}
		wg.Wait()
		tk.release()
		if len(s.sem) != 0 || s.Running() != 1 {
			t.Fatalf("round %d: slots=%d running=%d, want 0 and 1", round, len(s.sem), s.Running())
		}
	}
}
