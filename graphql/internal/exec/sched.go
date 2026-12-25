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
//     ([Task.WillWake]); a goroutine that has no task (the goroutine of a batch
//     that waits for another loader) is counted with [Scheduler.WillWake].
//
// Several goroutines of one resolver may park its task: the task counts once however
// many of them wait (see [Task]). A count below zero is treated as zero: code that
// calls Park from a goroutine that the resolver does not own makes the batches
// smaller, not wrong.
type Scheduler struct {
	mu      sync.Mutex
	running int
	hooks   []func()
	once    map[any]struct{}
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

// OnQuiescentOnce is [Scheduler.OnQuiescent] for a hook that is identified by key:
// it adds f only when no hook was added with the same key before, and reports
// whether it did. A DataLoader uses itself as the key, so that it is registered once
// for each operation however many batches it makes (and a Loader that outlives the
// operation does not keep the scheduler).
func (s *Scheduler) OnQuiescentOnce(key any, f func()) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.once[key]; ok {
		return false
	}
	if s.once == nil {
		s.once = map[any]struct{}{}
	}
	s.once[key] = struct{}{}
	s.hooks = append(s.hooks, f)
	return true
}

// Running returns the number of tasks that are alive and not waiting.
func (s *Scheduler) Running() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

// WillWake counts n goroutines that have no task as running before they are woken
// (the loader that delivers a batch calls it for the goroutine of another batch
// that waited for it; the waiters that have a task are announced with
// [Task.WillWake], which counts a task once however many goroutines wait for it).
func (s *Scheduler) WillWake(n int) {
	s.mu.Lock()
	s.running += n
	s.mu.Unlock()
}

// Spawned counts a task that the caller is about to start (a goroutine of the
// scheduler's owner, for example one that sends a batch). It must be paired with
// [Scheduler.Ended]. The DataLoader of P10-06 is the user of Spawned and Ended (one
// goroutine for each batch it sends); the executor itself does not call them.
func (s *Scheduler) Spawned() {
	s.mu.Lock()
	s.running++
	s.mu.Unlock()
}

// Ended stops counting a task that was counted with [Scheduler.Spawned].
func (s *Scheduler) Ended() { s.dec() }

// dec removes one from the running count and runs the hooks when it reaches zero.
func (s *Scheduler) dec() { runHooks(s.decCollect()) }

// decCollect removes one from the running count and returns the hooks to run when it
// reached zero, so that a caller that holds a lock of its own can run them after it
// let go.
func (s *Scheduler) decCollect() []func() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running > 0 {
		s.running--
	}
	return s.quiescentHooksLocked()
}

// notify runs the hooks when nothing is running (a task parked while the others
// were already parked: the batches it added are sent now).
func (s *Scheduler) notify() {
	s.mu.Lock()
	hooks := s.quiescentHooksLocked()
	s.mu.Unlock()
	runHooks(hooks)
}

func (s *Scheduler) quiescentHooksLocked() []func() {
	if s.running == 0 && len(s.hooks) > 0 {
		return append([]func(){}, s.hooks...)
	}
	return nil
}

func runHooks(hooks []func()) {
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
// code runs. The context of a resolver carries it ([TaskFrom]). A Task is safe for
// concurrent use: a resolver (or a DataLoader that it calls from a goroutine of its
// own) may park it while the executor releases it.
//
// Several goroutines may park the same task at once: the resolver fans out and each
// goroutine calls Load with the resolver's context, or the providers of a
// ParallelDependencies group do. The task counts the goroutines that are parked
// (parked) and the ones of them that the loader has announced as woken (woken):
//
//   - the first Park (0 to 1 parked) gives the slot back, and the last Reacquire
//     (1 to 0 parked) takes it again; the ones in between hold no slot, so that the
//     resolver is never short of the slots that it gave back and no slot is taken
//     twice;
//   - the task counts as running (in [Scheduler.Running]) while nothing is parked or
//     every parked goroutine is announced as woken, and the count changes only on
//     the transitions of that, so that a fan-out of n goroutines costs one count and
//     does not take the counts of the other tasks.
type Task struct {
	s      *Scheduler
	mu     sync.Mutex
	held   bool
	parked int
	woken  int
	// heldCh is closed when the task comes to hold a slot, for the goroutines that wait
	// for one in acquire. It is created on demand and replaced by nil when setHeld closes
	// it, so a channel that a cancelled waiter left behind is reused by the next waiter.
	heldCh chan struct{}
}

func (s *Scheduler) newTask() *Task { return &Task{s: s} }

// countedLocked reports whether the task counts in the running count.
func (t *Task) countedLocked() bool { return t.parked == 0 || t.woken >= t.parked }

// settleLocked applies the change of the running count that follows from a change of
// the task's state: before is countedLocked() from before the change. It returns the
// hooks to run (without a lock held) when the operation became quiescent.
func (t *Task) settleLocked(before bool) []func() {
	switch after := t.countedLocked(); {
	case before && !after:
		return t.s.decCollect()
	case !before && after:
		t.s.WillWake(1)
	}
	return nil
}

// acquire takes a slot, or gives up when ctx ends. It also returns, without a slot of
// its own, when the task comes to hold one while it waits: several goroutines of one
// resolver may wait for a slot at the same time (each was the last of the parks when it
// started), and the slot that one of them gets is the task's. Waiting for a second slot
// then would never end when the other slots are taken (with one slot: always), because
// the resolver does not give its slot back until this goroutine returns.
func (t *Task) acquire(ctx context.Context) error {
	t.mu.Lock()
	if t.held {
		t.mu.Unlock()
		return nil
	}
	if t.heldCh == nil {
		t.heldCh = make(chan struct{})
	}
	heldCh := t.heldCh
	t.mu.Unlock()
	select {
	case t.s.sem <- struct{}{}:
		t.setHeld()
		return nil
	default:
	}
	select {
	case t.s.sem <- struct{}{}:
		t.setHeld()
		return nil
	case <-heldCh:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// setHeld records the slot that was just taken. It gives the slot back at once when
// the task holds one already, or when a goroutine parked the task in the meantime (a
// parked task holds none): two Reacquires, or a Park that came before the end of a
// Reacquire's wait, must not leave a slot behind. It wakes the other goroutines that
// wait for a slot of this task when the task came to hold one.
func (t *Task) setHeld() {
	t.mu.Lock()
	if t.held || t.parked > 0 {
		t.mu.Unlock()
		<-t.s.sem
		return
	}
	t.held = true
	if t.heldCh != nil {
		close(t.heldCh)
		t.heldCh = nil
	}
	t.mu.Unlock()
}

// release gives the slot back; it does nothing when the task holds none.
func (t *Task) release() {
	t.mu.Lock()
	was := t.held
	t.held = false
	t.mu.Unlock()
	if was {
		<-t.s.sem
	}
}

// isHeld reports whether the task holds a slot.
func (t *Task) isHeld() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.held
}

// Park is called by a resolver that is about to wait for the result of a loader:
// the first of the goroutines that park the task gives the slot back and the task
// stops counting as running (which may make the operation quiescent and run the
// hooks). The waiter must call [Task.Reacquire] after it is woken, and the code that
// wakes it must have called [Task.WillWake] first (it may be called before Park).
func (t *Task) Park() {
	t.mu.Lock()
	before := t.countedLocked()
	first := t.parked == 0
	t.parked++
	slot := first && t.held
	if slot {
		t.held = false
	}
	hooks := t.settleLocked(before)
	t.mu.Unlock()
	if slot {
		<-t.s.sem
	}
	runHooks(hooks)
	if !before {
		// Parked while the task was parked already: the keys that it added may be the
		// last thing the operation waits for.
		t.s.notify()
	}
}

// WillWake announces that n of the goroutines that park (or are about to park) the
// task are going to be woken. The code that delivers a loader result calls it before
// it wakes the waiters, so that no moment shows the operation as quiescent while a
// woken task has not counted yet. The task counts as running again when every parked
// goroutine is announced.
func (t *Task) WillWake(n int) {
	t.mu.Lock()
	before := t.countedLocked()
	t.woken += n
	// Only a count goes up here, so there are no hooks to run.
	_ = t.settleLocked(before)
	t.mu.Unlock()
}

// Reacquire is the end of a Park, after the wake-up. The last of the goroutines that
// parked the task takes a slot again; the others return at once. The task counts as
// running already ([Task.WillWake]). It returns the error of ctx when the operation
// ends first; the task then holds no slot.
func (t *Task) Reacquire(ctx context.Context) error {
	t.mu.Lock()
	before := t.countedLocked()
	if t.parked > 0 {
		t.parked--
	}
	if t.woken > 0 {
		t.woken--
	}
	last := t.parked == 0 && !t.held
	hooks := t.settleLocked(before)
	t.mu.Unlock()
	runHooks(hooks)
	if !last {
		return nil
	}
	return t.acquire(ctx)
}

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

// TaskFrom returns the task of the resolver that ctx belongs to, or nil outside of
// an operation. The context that a provider gets carries the task of the resolver
// that it is solved for (it holds the slot, and the provider runs in it). The task
// is safe for concurrent use.
func TaskFrom(ctx context.Context) *Task {
	if fc, ok := ctx.Value(keyField).(*fieldCtx); ok {
		return fc.task
	}
	return nil
}

// DetachTask returns a context that has the scheduler of ctx but no task and no
// field info: the context for code that the scheduler's owner runs on a goroutine
// that it counted with [Scheduler.Spawned] (a DataLoader's fetch function). A
// DataLoader that is called with it counts that goroutine itself instead of a
// task, and holds no slot of the scheduler.
func DetachTask(ctx context.Context) context.Context {
	return context.WithValue(ctx, keyField, &fieldCtx{})
}

// InfoFrom returns the info of the field that ctx belongs to, or nil.
func InfoFrom(ctx context.Context) *ResolveInfo {
	if fc, ok := ctx.Value(keyField).(*fieldCtx); ok {
		return fc.info
	}
	return nil
}
