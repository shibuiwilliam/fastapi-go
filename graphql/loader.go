package graphql

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
)

// defaultLoaderWait is the window of a Loader (LoaderWait) when none is given.
const defaultLoaderWait = time.Millisecond

type loaderConfig struct {
	maxBatch int
	wait     time.Duration
	cache    bool
}

// LoaderOption configures a [Loader] (see [LoaderMaxBatch], [LoaderWait] and
// [LoaderCache]).
type LoaderOption interface{ apply(*loaderConfig) }

type loaderOptionFunc func(*loaderConfig)

func (f loaderOptionFunc) apply(c *loaderConfig) { f(c) }

// LoaderMaxBatch sets the largest number of keys in one call of fetch: a batch is
// sent as soon as it holds n keys. The default is 0, no limit. A negative n means no
// limit.
//
// DataLoader (graphql-js dataloader): maxBatchSize.
func LoaderMaxBatch(n int) LoaderOption {
	return loaderOptionFunc(func(c *loaderConfig) { c.maxBatch = max(n, 0) })
}

// LoaderWait sets the time window that is the insurance of the batching: a batch is
// sent when d has passed since its first key, if it was not sent before. The default
// is 1 ms and a non-positive d keeps the default.
//
// Inside a GraphQL operation the batch is sent when every task of the operation is
// waiting for a loader or for its children (docs/design/graphql.md 8.4.10), which
// is usually much earlier. The window matters when a resolver waits for something
// else (another I/O) at the same time, and outside of GraphQL (a REST handler),
// where there is no such signal.
//
// DataLoader (graphql-js dataloader): batchScheduleFn.
func LoaderWait(d time.Duration) LoaderOption {
	return loaderOptionFunc(func(c *loaderConfig) {
		if d > 0 {
			c.wait = d
		}
	})
}

// LoaderCache turns the memory of the loader on (the default) or off. With the
// cache a key is fetched once for the life of the Loader, and the error of a key is
// remembered too (except a cancelled context). Without it, only the Loads of a key
// that are in the same batch share one fetch.
//
// A failure of the whole batch is remembered per key like any other error: a panic
// of fetch, a result of the wrong length, and a single error returned for the batch
// (a slice with one error) all become the error of every key of the batch, and each of
// those keys keeps it until [Loader.Clear] (graphql-js dataloader removes the keys of
// a batch that failed as a whole from its cache, so that the next load tries again; this
// Loader does so only for the end of a context). Use [Loader.Clear] for the keys whose
// failure may pass, or give the keys that cannot be found an error of their own and
// return nil for the rest.
//
// A slice of errors with one element that is nil is accepted as "no key failed" for
// any number of keys (it is not an error of the wrong length); return nil instead.
//
// DataLoader (graphql-js dataloader): cache.
func LoaderCache(enabled bool) LoaderOption {
	return loaderOptionFunc(func(c *loaderConfig) { c.cache = enabled })
}

// Loader batches and caches the loads of a resource by key, which removes the N+1
// queries of a GraphQL resolver tree (graphql-js: DataLoader; Strawberry:
// strawberry.dataloader.DataLoader). Make it with [NewLoader].
//
// A Loader is meant to live for one operation: have a REST provider
// (fastapi.Provide) return a new one, and the dependency cache gives all the
// resolvers of the operation the same instance, so the batches and the cache cover
// the operation and nothing leaks into the next one. If the type of the keys and
// values is the same for two loaders, give them different types (type Email string)
// or put them in a struct, since the DI identifies a dependency by its type. A
// Loader made once for the whole App works, but its cache then outlives the
// operations (and the data it remembers can be stale or belong to another user), so
// prefer the provider. Operations that share a Loader also share the loads that are in
// flight: fetch runs with the context of the first operation that asked for a key, so
// a later operation that waits for the same key gets the error of that context
// (context.Canceled or DeadlineExceeded) when the first one ends before the batch
// returns (the key is forgotten, and a new Load fetches it again).
//
// The batch is sent when every task of the current operation is waiting for a
// loader (or for its children). The resolvers of one level of the tree all call
// Load first, and the batch gets all their keys. Load must be called with the
// context of the resolver (or a context derived from it): that is how the loader
// finds the operation. A goroutine that a resolver starts may call Load with that
// context (a fan-out, or the providers of a ParallelDependencies group): all of them
// share the resolver's task, which gives its slot back when the first of them waits and
// takes one again when the last of them is woken, and counts once as running however
// many of them wait. The batch may then be sent a little early (it is sent when the task
// counts as waiting, and the goroutines are not all in Load at that moment) and be
// smaller, and the results stay correct. A Load with a context that does not come from
// the resolver (a new goroutine with context.Background) is outside the operation: it
// is batched by the time window only.
//
// A Loader is safe for concurrent use.
type Loader[K comparable, V any] struct {
	fetch    func(ctx context.Context, keys []K) ([]V, []error)
	maxBatch int
	wait     time.Duration
	cache    bool

	mu      sync.Mutex
	entries map[K]*loaderEntry[K, V]
	// pending is the batch that is collecting keys, for each operation (a nil
	// scheduler is the code that is not in an operation).
	pending map[*exec.Scheduler]*loaderBatch[K, V]
}

// loaderEntry is the result of one key. It is written once, under Loader.mu, when
// its batch is delivered (or when it is abandoned) and not changed after. batch is set
// while the entry waits for its batch and nil from the moment it is resolved: a cached
// entry must not keep the batch, and through it the context and the scheduler of the
// operation that made it (a Loader that lives longer than the operation).
type loaderEntry[K comparable, V any] struct {
	val      V
	err      error
	resolved bool
	batch    *loaderBatch[K, V]
}

type loaderBatch[K comparable, V any] struct {
	sched   *exec.Scheduler
	ctx     context.Context // of the first key: the context of fetch
	entries []*loaderEntry[K, V]
	keys    []K
	timer   *time.Timer
	done    chan struct{} // closed when every entry is resolved
	flushed bool          // taken out of pending: sent, or abandoned
	live    int           // callers that still wait for this batch
	parked  []parkedRef   // tasks that are parked on done
}

// parkedRef counts the goroutines that are parked on a batch for one task (several
// goroutines of one resolver may share its task), or, when task is nil, the goroutines
// of the scheduler s that have no task (the goroutine of a batch that waits for another
// loader).
type parkedRef struct {
	s    *exec.Scheduler
	task *exec.Task
	n    int
}

// NewLoader returns a [Loader] that gets the values for a batch of keys with fetch.
//
// fetch returns a slice of values with the length of keys (the value at index i is
// for keys[i]) and errors: nil when no key failed, a slice with one error (the error
// of every key; the values are then not used), or one with len(keys) elements (nil
// for a key that was found). A result of any other length makes every key fail with
// an error (graphql: loader fetch returned 3 values for 5 keys). A key that fetch
// cannot find should get an error of its own (for example a *Error with the code
// NOT_FOUND), so that only the fields that asked for it fail. fetch gets the
// context of the first key's caller (the operation's context in GraphQL), and a
// panic in it is recovered and becomes the error of every key of the batch. fetch
// may use other loaders.
//
// NewLoader panics when fetch is nil.
//
// DataLoader (graphql-js dataloader: new DataLoader(batchLoadFn)).
func NewLoader[K comparable, V any](fetch func(ctx context.Context, keys []K) ([]V, []error), opts ...LoaderOption) *Loader[K, V] {
	if fetch == nil {
		panic("graphql: NewLoader: fetch is nil")
	}
	cfg := loaderConfig{wait: defaultLoaderWait, cache: true}
	for _, o := range opts {
		if o != nil {
			o.apply(&cfg)
		}
	}
	return &Loader[K, V]{
		fetch:    fetch,
		maxBatch: cfg.maxBatch,
		wait:     cfg.wait,
		cache:    cfg.cache,
		entries:  map[K]*loaderEntry[K, V]{},
		pending:  map[*exec.Scheduler]*loaderBatch[K, V]{},
	}
}

// Load returns the value for key. It joins the batch that is being collected, and
// waits for the batch to be sent and to return. An error of ctx ends the wait. The
// result (also an error) is remembered, unless the cache is off.
//
// DataLoader (graphql-js dataloader: load(key)).
func (l *Loader[K, V]) Load(ctx context.Context, key K) (V, error) {
	e := l.enqueue(ctx, key)
	return l.await(ctx, e)
}

// LoadMany returns the values for keys, and an error for each key that failed (nil
// when none did). All the keys join the batch before the call waits, so they are
// fetched together.
//
// DataLoader (graphql-js dataloader: loadMany(keys)).
func (l *Loader[K, V]) LoadMany(ctx context.Context, keys []K) ([]V, []error) {
	es := make([]*loaderEntry[K, V], len(keys))
	for i, k := range keys {
		es[i] = l.enqueue(ctx, k)
	}
	vals := make([]V, len(keys))
	var errs []error
	for i, e := range es {
		v, err := l.await(ctx, e)
		vals[i] = v
		if err != nil {
			if errs == nil {
				errs = make([]error, len(keys))
			}
			errs[i] = err
			if ctx.Err() != nil && errors.Is(err, ctx.Err()) {
				// The wait ended: give up the rest, they are not waited for.
				l.mu.Lock()
				for j := i + 1; j < len(es); j++ {
					errs[j] = err
					l.releaseLocked(es[j], err)
				}
				l.mu.Unlock()
				break
			}
		}
	}
	return vals, errs
}

// Prime stores v as the value for key, unless the loader already has one (a value,
// an error or a load in flight). It does nothing when the cache is off.
//
// DataLoader (graphql-js dataloader: prime(key, value)).
func (l *Loader[K, V]) Prime(key K, v V) {
	if !l.cache {
		return
	}
	l.mu.Lock()
	if _, ok := l.entries[key]; !ok {
		l.entries[key] = &loaderEntry[K, V]{val: v, resolved: true}
	}
	l.mu.Unlock()
}

// Clear forgets the remembered result for key, so that the next Load fetches it
// again. A Load that is already waiting for the key still gets the result that is
// on its way.
//
// DataLoader (graphql-js dataloader: clear(key)).
func (l *Loader[K, V]) Clear(key K) {
	l.mu.Lock()
	delete(l.entries, key)
	l.mu.Unlock()
}

// enqueue puts key in the pending batch of the operation of ctx (or finds the
// entry that has the key already) and registers the caller's interest in it.
func (l *Loader[K, V]) enqueue(ctx context.Context, key K) *loaderEntry[K, V] {
	l.mu.Lock()
	if e, ok := l.entries[key]; ok {
		if !e.resolved {
			e.batch.live++
		}
		l.mu.Unlock()
		return e
	}
	s := exec.SchedulerFrom(ctx)
	b := l.pending[s]
	created := b == nil
	if created {
		b = &loaderBatch[K, V]{sched: s, ctx: ctx, done: make(chan struct{})}
		l.pending[s] = b
		b.timer = time.AfterFunc(l.wait, func() { l.flushTimed(b) })
	}
	e := &loaderEntry[K, V]{batch: b}
	b.entries = append(b.entries, e)
	b.keys = append(b.keys, key)
	b.live++
	l.entries[key] = e
	var full *loaderBatch[K, V]
	if l.maxBatch > 0 && len(b.entries) >= l.maxBatch {
		full = b
		l.takeLocked(b)
	}
	l.mu.Unlock()
	if created && s != nil {
		// Sent when the operation is quiescent. The hook is registered once for each
		// operation (the Loader is the key), whatever the number of batches.
		s.OnQuiescentOnce(l, func() { l.flushQuiescent(s) })
	}
	if full != nil {
		l.start(full)
	}
	return e
}

// takeLocked takes b out of the pending batches: it is going to be sent (or it is
// abandoned) and gets no more keys. l.mu is held.
func (l *Loader[K, V]) takeLocked(b *loaderBatch[K, V]) {
	b.flushed = true
	if l.pending[b.sched] == b {
		delete(l.pending, b.sched)
	}
	b.timer.Stop()
}

// flushQuiescent sends the batch of the operation s: every task of it waits.
func (l *Loader[K, V]) flushQuiescent(s *exec.Scheduler) {
	l.mu.Lock()
	b := l.pending[s]
	if b != nil {
		l.takeLocked(b)
	}
	l.mu.Unlock()
	if b != nil {
		l.start(b)
	}
}

// flushTimed sends b when its window ends.
func (l *Loader[K, V]) flushTimed(b *loaderBatch[K, V]) {
	l.mu.Lock()
	if b.flushed {
		l.mu.Unlock()
		return
	}
	l.takeLocked(b)
	l.mu.Unlock()
	l.start(b)
}

// start sends b on a goroutine of its own. The goroutine is counted as a running
// task of the operation from before it starts (so that no quiescence is seen between
// the decision and the call), and it ends when it has delivered the results.
func (l *Loader[K, V]) start(b *loaderBatch[K, V]) {
	if b.sched != nil {
		b.sched.Spawned()
	}
	go l.run(b)
}

func (l *Loader[K, V]) run(b *loaderBatch[K, V]) {
	ctx := b.ctx
	if b.sched != nil {
		// fetch runs on a goroutine that the scheduler counts, with no task of its
		// own: a loader that fetch uses counts that goroutine.
		ctx = exec.DetachTask(ctx)
	}
	vals, errs := l.call(ctx, b.keys)
	l.deliver(b, vals, errs)
	if b.sched != nil {
		b.sched.Ended()
	}
}

// call runs fetch and turns a panic into an error of every key.
func (l *Loader[K, V]) call(ctx context.Context, keys []K) (vals []V, errs []error) {
	defer func() {
		if r := recover(); r != nil {
			vals, errs = nil, []error{srverr.NewPanicError(r)}
		}
	}()
	return l.fetch(ctx, keys)
}

// deliver gives the results of fetch to the entries of b and wakes the waiters. The
// scheduler counts the waiters as running before they are woken (WillWake), while the
// goroutine of the batch still counts: there is no false quiescence in between.
func (l *Loader[K, V]) deliver(b *loaderBatch[K, V], vals []V, errs []error) {
	n := len(b.entries)
	var all error
	switch {
	case len(errs) == 1 && errs[0] != nil:
		all = errs[0]
	case len(errs) != 0 && len(errs) != 1 && len(errs) != n:
		all = fmt.Errorf("graphql: loader fetch returned %d errors for %d keys", len(errs), n)
	case len(vals) != n:
		all = fmt.Errorf("graphql: loader fetch returned %d values for %d keys", len(vals), n)
	}
	l.mu.Lock()
	for i, e := range b.entries {
		switch {
		case all != nil:
			e.err = all
		case len(errs) == n && errs[i] != nil:
			e.err = errs[i]
		default:
			e.val = vals[i]
		}
		e.resolved = true
		e.batch = nil
		l.forgetLocked(b.keys[i], e)
	}
	l.wakeLocked(b)
	l.mu.Unlock()
}

// forgetLocked removes the entry of key when it must not be remembered: the cache is
// off, or the error is the end of a context (the next Load must try again).
func (l *Loader[K, V]) forgetLocked(key K, e *loaderEntry[K, V]) {
	if l.entries[key] != e {
		return
	}
	if !l.cache || errors.Is(e.err, context.Canceled) || errors.Is(e.err, context.DeadlineExceeded) {
		delete(l.entries, key)
	}
}

// wakeLocked counts the parked tasks of b as running and releases them.
func (l *Loader[K, V]) wakeLocked(b *loaderBatch[K, V]) {
	for _, p := range b.parked {
		willWake(p.s, p.task, p.n)
	}
	b.parked = nil
	close(b.done)
}

// await waits for the entry to be resolved. The task of ctx gives its slot back and
// stops counting while it waits ([exec.Task.Park]), which is what lets the operation
// become quiescent. Several goroutines may wait with the same task (a resolver that
// fans out): the task counts and holds a slot once however many of them wait.
func (l *Loader[K, V]) await(ctx context.Context, e *loaderEntry[K, V]) (V, error) {
	l.mu.Lock()
	if e.resolved {
		v, err := e.val, e.err
		l.mu.Unlock()
		return v, err
	}
	b := e.batch
	s := exec.SchedulerFrom(ctx)
	task := exec.TaskFrom(ctx)
	if s != nil {
		b.addParked(s, task)
	}
	l.mu.Unlock()

	if s != nil {
		if task != nil {
			task.Park()
		} else {
			s.Ended() // the goroutine of a batch that waits for another loader
		}
	}
	select {
	case <-b.done:
	case <-ctx.Done():
		l.mu.Lock()
		if !e.resolved {
			// Not woken: take the registration back and count the task again.
			b.removeParked(s, task)
			l.releaseLocked(e, ctx.Err())
			l.mu.Unlock()
			if s != nil {
				willWake(s, task, 1)
				if task != nil {
					_ = task.Reacquire(ctx)
				}
			}
			var zero V
			return zero, ctx.Err()
		}
		l.mu.Unlock() // resolved in the meantime: it counted the task already
	}
	if s != nil && task != nil {
		if err := task.Reacquire(ctx); err != nil {
			var zero V
			return zero, err
		}
	}
	return e.val, e.err
}

// willWake counts n goroutines that wait on a task (or on the scheduler, when they
// have no task) as running before they are woken.
func willWake(s *exec.Scheduler, task *exec.Task, n int) {
	if task != nil {
		task.WillWake(n)
		return
	}
	s.WillWake(n)
}

// releaseLocked gives up the caller's interest in e. A batch that nobody waits for
// is dropped before it is sent (so that fetch does not run for a finished
// operation): its keys are forgotten and it is resolved with err.
func (l *Loader[K, V]) releaseLocked(e *loaderEntry[K, V], err error) {
	if e.resolved {
		return
	}
	b := e.batch
	b.live--
	if b.live > 0 || b.flushed {
		return
	}
	l.takeLocked(b)
	for i, be := range b.entries {
		be.err = err
		be.resolved = true
		be.batch = nil
		if l.entries[b.keys[i]] == be {
			delete(l.entries, b.keys[i])
		}
	}
	b.parked = nil
	close(b.done)
}

func (b *loaderBatch[K, V]) addParked(s *exec.Scheduler, task *exec.Task) {
	for i := range b.parked {
		if b.parked[i].s == s && b.parked[i].task == task {
			b.parked[i].n++
			return
		}
	}
	b.parked = append(b.parked, parkedRef{s: s, task: task, n: 1})
}

func (b *loaderBatch[K, V]) removeParked(s *exec.Scheduler, task *exec.Task) {
	if s == nil {
		return
	}
	for i := range b.parked {
		if b.parked[i].s == s && b.parked[i].task == task {
			b.parked[i].n--
			return
		}
	}
}
