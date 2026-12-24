package exec

import (
	"context"
	"sync"
)

// DefaultMaxParallelism is the default bound on the resolver code that runs at the
// same time in one operation (graphql.MaxParallelism).
const DefaultMaxParallelism = 64

// Scheduler is the accounting of the tasks of one operation
// (docs/design/graphql.md 8.4.5 and 8.4.10). It does two jobs.
//
// First, it bounds the resolver code that runs at the same time: a task takes one
// of n slots (a channel, so that waiters are served in order) for the span of its
// resolver call and its dependency solving, and gives it back while it waits for
// its children or for a loader.
//
// Second, it counts the tasks that are alive and not waiting (running). When that
// number falls to zero every task is waiting for a loader result or for its
// children: the operation is quiescent, and the hooks that were added with
// [Scheduler.OnQuiescent] run (a DataLoader sends the batches that it has
// collected). The counting rules:
//
//   - a task that is created counts from the moment it is created (before its
//     goroutine starts) and stops counting when it ends;
//   - a task that waits for the children it created stops counting, and counts
//     again when the last child ends (that child counts for it, so there is no
//     moment with a false zero);
//   - a task that waits for a loader result stops counting ([Task.Park]), and the
//     code that delivers the result counts for it before it wakes it
//     ([Scheduler.WillWake]).
//
// A count below zero is treated as zero: code that calls Park from a goroutine of
// its own makes the batches smaller, not wrong.
type Scheduler struct {
	mu      sync.Mutex
	running int
	hooks   []func()
	sem     chan struct{}
}

func newScheduler(n int) *Scheduler {
	return &Scheduler{sem: make(chan struct{}, n)}
}

// OnQuiescent adds a hook that runs, without a lock held, every time the number
// of running tasks falls to zero. The hook may call the other methods.
func (s *Scheduler) OnQuiescent(f func()) {
	s.mu.Lock()
	s.hooks = append(s.hooks, f)
	s.mu.Unlock()
}

// Running returns the number of tasks that are alive and not waiting.
func (s *Scheduler) Running() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// WillWake counts n tasks as running before they are woken (the loader that
// delivers a batch calls it, then wakes the waiters, which call
// [Task.Reacquire]).
func (s *Scheduler) WillWake(n int) {
	s.mu.Lock()
	s.running += n
	s.mu.Unlock()
}

// Spawned counts a task that the caller is about to start (a goroutine of the
// scheduler's owner, for example one that sends a batch). It must be paired with
// [Scheduler.Ended].
func (s *Scheduler) Spawned() {
	s.mu.Lock()
	s.running++
	s.mu.Unlock()
}

// Ended stops counting a task that was counted with [Scheduler.Spawned].
func (s *Scheduler) Ended() { s.dec() }

// dec removes one from the running count and runs the hooks when it reaches zero.
func (s *Scheduler) dec() {
	s.mu.Lock()
	if s.running > 0 {
		s.running--
	}
	var hooks []func()
	if s.running == 0 && len(s.hooks) > 0 {
		hooks = append(hooks, s.hooks...)
	}
	s.mu.Unlock()
	for _, h := range hooks {
		h()
	}
}

// join waits for the children of one task.
type join struct {
	s       *Scheduler
	pending int
	waiting bool
	done    chan struct{}
}

// newJoin returns a join whose children are counted by the scheduler.
func (s *Scheduler) newJoin() *join { return &join{s: s} }

// fork counts a child that is about to start.
func (j *join) fork() {
	j.s.mu.Lock()
	j.pending++
	j.s.running++
	j.s.mu.Unlock()
}

// childDone is the end of a child.
func (j *join) childDone() {
	s := j.s
	s.mu.Lock()
	j.pending--
	if s.running > 0 {
		s.running--
	}
	wake := false
	if j.pending == 0 && j.waiting {
		s.running++ // the parent counts again, in the same step
		wake = true
	}
	var hooks []func()
	if s.running == 0 && len(s.hooks) > 0 {
		hooks = append(hooks, s.hooks...)
	}
	s.mu.Unlock()
	for _, h := range hooks {
		h()
	}
	if wake {
		close(j.done)
	}
}

// wait blocks until every child has ended. The caller stops counting while it
// waits.
func (j *join) wait() {
	s := j.s
	s.mu.Lock()
	if j.pending == 0 {
		s.mu.Unlock()
		return
	}
	j.waiting = true
	j.done = make(chan struct{})
	if s.running > 0 {
		s.running--
	}
	var hooks []func()
	if s.running == 0 && len(s.hooks) > 0 {
		hooks = append(hooks, s.hooks...)
	}
	s.mu.Unlock()
	for _, h := range hooks {
		h()
	}
	<-j.done
}

// Task is one resolver call: it holds a slot of the scheduler while the resolver
// code runs. The context of a resolver carries it ([TaskFrom]).
type Task struct {
	s    *Scheduler
	held bool
}

func (s *Scheduler) newTask() *Task { return &Task{s: s} }

// acquire takes a slot, or gives up when ctx ends.
func (t *Task) acquire(ctx context.Context) error {
	select {
	case t.s.sem <- struct{}{}:
		t.held = true
		return nil
	default:
	}
	select {
	case t.s.sem <- struct{}{}:
		t.held = true
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (t *Task) release() {
	if t.held {
		t.held = false
		<-t.s.sem
	}
}

// Park is called by a resolver that is about to wait for the result of a loader:
// it gives its slot back and stops counting as running (which may make the
// operation quiescent and run the hooks). The waiter must call
// [Task.Reacquire] after it is woken, and the code that wakes it must have called
// [Scheduler.WillWake] first.
func (t *Task) Park() {
	t.release()
	t.s.dec()
}

// Reacquire takes a slot again after a wake-up. The task counts as running
// already ([Scheduler.WillWake]). It returns the error of ctx when the operation
// ends first; the task then holds no slot.
func (t *Task) Reacquire(ctx context.Context) error { return t.acquire(ctx) }

// Scheduler returns the scheduler of the task.
func (t *Task) Scheduler() *Scheduler { return t.s }

type ctxKey int

const (
	keySched ctxKey = iota
	keyField
)

// fieldCtx is what a resolver's context carries: the field info and the task.
type fieldCtx struct {
	info *ResolveInfo
	task *Task
}

// SchedulerFrom returns the scheduler of the operation that ctx belongs to, or nil
// outside of an operation (a DataLoader used from a REST handler).
func SchedulerFrom(ctx context.Context) *Scheduler {
	s, _ := ctx.Value(keySched).(*Scheduler)
	return s
}

// TaskFrom returns the task of the resolver that ctx belongs to, or nil (a
// provider, which has no slot of its own, and code outside of an operation).
func TaskFrom(ctx context.Context) *Task {
	if fc, ok := ctx.Value(keyField).(*fieldCtx); ok {
		return fc.task
	}
	return nil
}

// InfoFrom returns the info of the field that ctx belongs to, or nil.
func InfoFrom(ctx context.Context) *ResolveInfo {
	if fc, ok := ctx.Value(keyField).(*fieldCtx); ok {
		return fc.info
	}
	return nil
}
