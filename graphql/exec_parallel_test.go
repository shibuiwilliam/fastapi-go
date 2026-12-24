package graphql

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/shibuiwilliam/fastapi-go/graphql/internal/exec"
)

const slow = 50 * time.Millisecond

func slowSchema(n int, active, peak *atomic.Int32) *Schema {
	s := NewSchema()
	for i := 0; i < n; i++ {
		name := fmt.Sprintf("f%d", i)
		Query(s, name, func(ctx context.Context, in struct{}) (string, error) {
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(slow)
			active.Add(-1)
			return name, nil
		})
	}
	return s
}

func allFields(n int) string {
	var b strings.Builder
	b.WriteString("{")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, " f%d", i)
	}
	b.WriteString(" }")
	return b.String()
}

// The effect of the parallel execution: eight slow sibling resolvers take the time
// of one (and a quarter of the sequential time at the very most). Time is virtual
// (testing/synctest), so the numbers are exact.
func TestSiblingsRunInParallel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var active, peak atomic.Int32
		s := slowSchema(8, &active, &peak)
		e := engineOf(t, s)
		start := time.Now()
		got := run(t, e, allFields(8), "")
		elapsed := time.Since(start)
		if !strings.HasPrefix(got, `{"data":{"f0":"f0","f1":"f1"`) || strings.Contains(got, "errors") {
			t.Fatalf("response %s", got)
		}
		if elapsed != slow {
			t.Errorf("elapsed %v, want %v (all eight at once)", elapsed, slow)
		}
		if elapsed > 8*slow/4 {
			t.Errorf("not at most a quarter of the sequential time %v", 8*slow)
		}
		if peak.Load() != 8 {
			t.Errorf("peak concurrency %d, want 8", peak.Load())
		}
	})
}

func TestMaxParallelismBoundsTheResolverCode(t *testing.T) {
	for _, tc := range []struct {
		max  int
		want time.Duration
	}{{1, 8 * slow}, {2, 4 * slow}, {3, 3 * slow}, {8, slow}, {0, slow}} {
		t.Run(fmt.Sprintf("max=%d", tc.max), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var active, peak atomic.Int32
				e := engineOf(t, slowSchema(8, &active, &peak), func(c *exec.Config) { c.MaxParallelism = tc.max })
				start := time.Now()
				got := run(t, e, allFields(8), "")
				if elapsed := time.Since(start); elapsed != tc.want {
					t.Errorf("elapsed %v, want %v", elapsed, tc.want)
				}
				limit := int32(tc.max)
				if limit == 0 {
					limit = 64
				}
				if peak.Load() > limit {
					t.Errorf("peak concurrency %d exceeds the bound %d", peak.Load(), limit)
				}
				if strings.Contains(got, "errors") {
					t.Errorf("response %s", got)
				}
			})
		})
	}
}

type pItem struct {
	N int `json:"n"`
}

// The elements of a list are completed as tasks, all created before any is waited
// for: ten slow field resolvers of ten items take the time of one.
func TestListElementsRunInParallel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSchema()
		Query(s, "items", func(ctx context.Context, in struct{}) ([]pItem, error) {
			out := make([]pItem, 10)
			for i := range out {
				out[i].N = i
			}
			return out, nil
		})
		Field[pItem](s, "slow", func(ctx context.Context, src *pItem, in struct{}) (int, error) {
			time.Sleep(slow)
			return src.N * 2, nil
		})
		e := engineOf(t, s)
		start := time.Now()
		got := run(t, e, `{ items { n slow } }`, "")
		if elapsed := time.Since(start); elapsed != slow {
			t.Errorf("elapsed %v, want %v", elapsed, slow)
		}
		if !strings.Contains(got, `{"n":9,"slow":18}]`) {
			t.Errorf("response %s", got)
		}
	})
}

// Waiting for the children does not hold a slot: with one slot, a parent resolver and
// the resolvers of its children still finish (no deadlock).
func TestParentDoesNotHoldASlotWhileItsChildrenRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSchema()
		Query(s, "items", func(ctx context.Context, in struct{}) ([]pItem, error) {
			return []pItem{{1}, {2}, {3}}, nil
		})
		Field[pItem](s, "slow", func(ctx context.Context, src *pItem, in struct{}) (int, error) {
			time.Sleep(slow)
			return src.N, nil
		})
		e := engineOf(t, s, func(c *exec.Config) { c.MaxParallelism = 1 })
		start := time.Now()
		got := run(t, e, `{ items { slow } }`, "")
		if got != `{"data":{"items":[{"slow":1},{"slow":2},{"slow":3}]}}` {
			t.Errorf("response %s", got)
		}
		if elapsed := time.Since(start); elapsed != 3*slow {
			t.Errorf("elapsed %v, want %v", elapsed, 3*slow)
		}
	})
}

// The errors and the data do not depend on which goroutine finishes first: the
// resolvers sleep for random times and the response is the same every time.
func TestResponseIsDeterministicUnderReordering(t *testing.T) {
	leakCheck(t)
	type row struct {
		N int `json:"n"`
	}
	var rnd = rand.New(rand.NewSource(1))
	var mu sync.Mutex
	jitter := func() { mu.Lock(); d := time.Duration(rnd.Intn(300)) * time.Microsecond; mu.Unlock(); time.Sleep(d) }
	s := NewSchema()
	Query(s, "rows", func(ctx context.Context, in struct{}) ([]*row, error) {
		out := make([]*row, 6)
		for i := range out {
			out[i] = &row{i}
		}
		return out, nil
	})
	Field[row](s, "a", func(ctx context.Context, src *row, in struct{}) (*string, error) {
		jitter()
		if src.N%2 == 0 {
			return nil, fmt.Errorf("a%d", src.N)
		}
		return strPtr("ok"), nil
	})
	Field[row](s, "b", func(ctx context.Context, src *row, in struct{}) (string, error) {
		jitter()
		if src.N == 3 {
			return "", errors.New("b3")
		}
		return "ok", nil
	})
	for _, name := range []string{"x", "y", "z"} {
		Query(s, name, func(ctx context.Context, in struct{}) (*string, error) {
			jitter()
			return nil, errors.New("root " + name)
		})
	}
	e := engineOf(t, s)
	query := `{ x rows { n a b } y z }`
	first := run(t, e, query, "")
	if !strings.Contains(first, `"path":["x"]`) {
		t.Fatalf("unexpected response %s", first)
	}
	for i := 0; i < 40; i++ {
		if got := run(t, e, query, ""); got != first {
			t.Fatalf("run %d differs:\n got  %s\n want %s", i, got, first)
		}
	}
	// the order of the errors is the order of the response: x, then the rows, then y, z
	idx := func(s string) int { return strings.Index(first, s) }
	order := []string{`"root x"`, `"a0"`, `"a2"`, `"b3"`, `"root y"`, `"root z"`}
	for i := 1; i < len(order); i++ {
		if idx(order[i-1]) >= idx(order[i]) {
			t.Errorf("errors are not in the order of the response (%s before %s): %s", order[i-1], order[i], first)
		}
	}
}

type counter struct {
	mu  sync.Mutex
	log []string
}

func (c *counter) add(s string) { c.mu.Lock(); c.log = append(c.log, s); c.mu.Unlock() }

// mutations-test.ts: the fields of a mutation run one after the other, in the order of
// the document, however long each takes.
func TestMutationsRunSerially(t *testing.T) {
	leakCheck(t)
	c := &counter{}
	type res struct {
		N int `json:"n"`
	}
	s := NewSchema()
	Query(s, "q", func(ctx context.Context, in struct{}) (string, error) { return "q", nil })
	for i, d := range []time.Duration{30, 20, 10} {
		i, d := i, d
		Mutation(s, fmt.Sprintf("m%d", i), func(ctx context.Context, in struct{}) (res, error) {
			c.add(fmt.Sprintf("start m%d", i))
			time.Sleep(d * time.Millisecond)
			c.add(fmt.Sprintf("end m%d", i))
			return res{i}, nil
		})
	}
	Mutation(s, "fail", func(ctx context.Context, in struct{}) (res, error) {
		c.add("fail")
		return res{}, errors.New("failed")
	})
	Mutation(s, "failN", func(ctx context.Context, in struct{}) (*res, error) {
		c.add("failN")
		return nil, errors.New("failedN")
	})
	e := engineOf(t, s)
	got := run(t, e, `mutation { a: m0 { n } b: m1 { n } c: m2 { n } }`, "")
	if want := `{"data":{"a":{"n":0},"b":{"n":1},"c":{"n":2}}}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if want := "start m0,end m0,start m1,end m1,start m2,end m2"; strings.Join(c.log, ",") != want {
		t.Errorf("order %v", c.log)
	}

	// a Non-Null failure stops the rest; a nullable one does not
	c.log = nil
	got = run(t, e, `mutation { m0 { n } fail { n } m1 { n } }`, "")
	if want := `{"errors":[{"message":"failed","locations":[{"line":1,"column":21}],"path":["fail"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":null}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if want := "start m0,end m0,fail"; strings.Join(c.log, ",") != want {
		t.Errorf("order after a Non-Null failure: %v", c.log)
	}
	c.log = nil
	got = run(t, e, `mutation { failN { n } m2 { n } }`, "")
	if want := `{"errors":[{"message":"failedN","locations":[{"line":1,"column":12}],"path":["failN"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":{"failN":null,"m2":{"n":2}}}`; got != want {
		t.Errorf("got %s want %s", got, want)
	}
	if want := "failN,start m2,end m2"; strings.Join(c.log, ",") != want {
		t.Errorf("order after a nullable failure: %v", c.log)
	}
}

// The sub-selection of a mutation field runs in parallel again.
func TestMutationSubtreeIsParallel(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSchema()
		Query(s, "q", func(ctx context.Context, in struct{}) (string, error) { return "q", nil })
		Mutation(s, "make", func(ctx context.Context, in struct{}) ([]pItem, error) { return []pItem{{1}, {2}, {3}, {4}}, nil })
		Field[pItem](s, "slow", func(ctx context.Context, src *pItem, in struct{}) (int, error) {
			time.Sleep(slow)
			return src.N, nil
		})
		e := engineOf(t, s)
		start := time.Now()
		got := run(t, e, `mutation { make { slow } }`, "")
		if elapsed := time.Since(start); elapsed != slow {
			t.Errorf("elapsed %v, want %v", elapsed, slow)
		}
		if got != `{"data":{"make":[{"slow":1},{"slow":2},{"slow":3},{"slow":4}]}}` {
			t.Errorf("response %s", got)
		}
	})
}

func TestPanicsAreFieldErrorsAndLeakNothing(t *testing.T) {
	leakCheck(t)
	type row struct {
		N int `json:"n"`
	}
	s := NewSchema()
	Query(s, "rows", func(ctx context.Context, in struct{}) ([]*row, error) { return []*row{{1}, {2}, {3}}, nil })
	Field[row](s, "boom", func(ctx context.Context, src *row, in struct{}) (*string, error) {
		if src.N == 2 {
			panic("kaput")
		}
		return strPtr("fine"), nil
	})
	Query(s, "x", func(ctx context.Context, in struct{}) (*string, error) { panic(errors.New("root panic")) })
	e := engineOf(t, s, func(c *exec.Config) { c.MaskErrors = true })
	ctx, rep := quiet()
	got := runCtx(ctx, t, e, exec.Request{Query: `{ x rows { boom } }`})
	want := `{"errors":[` +
		`{"message":"Internal Server Error","locations":[{"line":1,"column":3}],"path":["x"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}},` +
		`{"message":"Internal Server Error","locations":[{"line":1,"column":12}],"path":["rows",1,"boom"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],` +
		`"data":{"x":null,"rows":[{"boom":"fine"},{"boom":null},{"boom":"fine"}]}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if rep.count() != 2 {
		t.Errorf("reported %d, want 2", rep.count())
	}
}

func TestContextCancellationEndsTheOperation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := NewSchema()
		for _, n := range []string{"a", "b", "c", "d"} {
			Query(s, n, func(ctx context.Context, in struct{}) (*string, error) {
				<-ctx.Done()
				return nil, ctx.Err()
			})
		}
		e := engineOf(t, s, func(c *exec.Config) { c.MaxParallelism = 2; c.MaskErrors = true })
		ctx, cancel := context.WithCancel(context.Background())
		go func() {
			time.Sleep(slow)
			cancel()
		}()
		got := string(e.Execute(ctx, exec.Request{Query: `{ a b c d }`}).JSON())
		if strings.Count(got, `"message":"Internal Server Error"`) != 4 || !strings.Contains(got, `"data":{"a":null,"b":null,"c":null,"d":null}`) {
			t.Errorf("response %s", got)
		}
		// an operation that starts with a cancelled context runs no resolver
		var ran atomic.Bool
		s2 := NewSchema()
		Query(s2, "a", func(ctx context.Context, in struct{}) (*string, error) { ran.Store(true); return nil, nil })
		e2 := engineOf(t, s2)
		got = string(e2.Execute(ctx, exec.Request{Query: `{ a }`}).JSON())
		if ran.Load() || !strings.Contains(got, `"errors"`) {
			t.Errorf("ran=%v response %s", ran.Load(), got)
		}
	})
}

// A test loader: it shows how the scheduler's accounting makes a batch. A Load parks
// its task; when no task is running any more (every one waits for a loader or for its
// children) the hook sends the batch. The code that delivers announces each waiter with
// its task (Task.WillWake) before it wakes it. This is the contract that P10-06 builds on.
type testLoader struct {
	mu      sync.Mutex
	pending []*testWaiter
	batches [][]int
	hooked  map[*exec.Scheduler]bool
}

type testWaiter struct {
	key  int
	task *exec.Task
	done chan struct{}
	val  string
}

func newTestLoader() *testLoader { return &testLoader{hooked: map[*exec.Scheduler]bool{}} }

func (l *testLoader) Load(ctx context.Context, key int) (string, error) {
	s := exec.SchedulerFrom(ctx)
	task := exec.TaskFrom(ctx)
	w := &testWaiter{key: key, task: task, done: make(chan struct{})}
	l.mu.Lock()
	if !l.hooked[s] {
		l.hooked[s] = true
		s.OnQuiescent(func() { l.flush(s) })
	}
	l.pending = append(l.pending, w)
	l.mu.Unlock()
	task.Park()
	<-w.done
	if err := task.Reacquire(ctx); err != nil {
		return "", err
	}
	return w.val, nil
}

func (l *testLoader) flush(s *exec.Scheduler) {
	l.mu.Lock()
	ws := l.pending
	l.pending = nil
	if len(ws) == 0 {
		l.mu.Unlock()
		return
	}
	keys := make([]int, len(ws))
	for i, w := range ws {
		keys[i] = w.key
	}
	l.batches = append(l.batches, keys)
	l.mu.Unlock()
	for _, w := range ws {
		w.task.WillWake(1) // counts the task as running before it is woken
		w.val = fmt.Sprintf("v%d", w.key)
		close(w.done)
	}
}

type lUser struct {
	ID int `json:"id"`
}

type lPost struct {
	Title string `json:"title"`
}

// users { posts { title } }: the loader is called once, with every user.
func TestSchedulerQuiescenceMakesOneBatch(t *testing.T) {
	leakCheck(t)
	l := newTestLoader()
	s := NewSchema()
	Query(s, "users", func(ctx context.Context, in struct{}) ([]lUser, error) {
		return []lUser{{1}, {2}, {3}, {4}, {5}}, nil
	})
	Field[lUser](s, "posts", func(ctx context.Context, src *lUser, in struct{}) ([]lPost, error) {
		v, err := l.Load(ctx, src.ID)
		if err != nil {
			return nil, err
		}
		return []lPost{{"title-" + v}}, nil
	})
	Query(s, "a", func(ctx context.Context, in struct{}) (string, error) { v, err := l.Load(ctx, 100); return v, err })
	Query(s, "b", func(ctx context.Context, in struct{}) (string, error) { v, err := l.Load(ctx, 101); return v, err })
	e := engineOf(t, s)
	got := run(t, e, `{ users { id posts { title } } a b }`, "")
	want := `{"data":{"users":[{"id":1,"posts":[{"title":"title-v1"}]},{"id":2,"posts":[{"title":"title-v2"}]},{"id":3,"posts":[{"title":"title-v3"}]},` +
		`{"id":4,"posts":[{"title":"title-v4"}]},{"id":5,"posts":[{"title":"title-v5"}]}],"a":"v100","b":"v101"}}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if len(l.batches) != 1 || len(l.batches[0]) != 7 {
		t.Errorf("batches %v, want one batch of 7 keys", l.batches)
	}
}

// A loader inside a loader's consumers: the second level makes the second batch.
func TestSchedulerTwoLevels(t *testing.T) {
	leakCheck(t)
	l := newTestLoader()
	s := NewSchema()
	Query(s, "users", func(ctx context.Context, in struct{}) ([]lUser, error) { return []lUser{{1}, {2}, {3}}, nil })
	Field[lUser](s, "posts", func(ctx context.Context, src *lUser, in struct{}) ([]lUser, error) {
		if _, err := l.Load(ctx, src.ID); err != nil {
			return nil, err
		}
		return []lUser{{src.ID * 10}, {src.ID*10 + 1}}, nil
	})
	Field[lUser](s, "name", func(ctx context.Context, src *lUser, in struct{}) (string, error) {
		return l.Load(ctx, src.ID)
	})
	e := engineOf(t, s)
	got := run(t, e, `{ users { posts { name } } }`, "")
	if strings.Contains(got, "errors") {
		t.Fatalf("response %s", got)
	}
	if len(l.batches) != 2 || len(l.batches[0]) != 3 || len(l.batches[1]) != 6 {
		t.Errorf("batches %v, want [3 keys] then [6 keys]", l.batches)
	}
}

// With one slot, the loader still batches: a resolver that waits for a loader gives
// its turn to the next one.
func TestSchedulerBatchesWithOneSlot(t *testing.T) {
	leakCheck(t)
	l := newTestLoader()
	s := NewSchema()
	for _, n := range []string{"a", "b", "c", "d"} {
		k := int(n[0])
		Query(s, n, func(ctx context.Context, in struct{}) (string, error) { return l.Load(ctx, k) })
	}
	e := engineOf(t, s, func(c *exec.Config) { c.MaxParallelism = 1 })
	got := run(t, e, `{ a b c d }`, "")
	if !strings.Contains(got, `"a":"v97"`) || len(l.batches) != 1 || len(l.batches[0]) != 4 {
		t.Errorf("response %s batches %v", got, l.batches)
	}
}
