package core

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/depgraph"
)

// max_concurrency (FastAPI: Depends(max_concurrency=N), _DependencyConcurrency in
// fastapi/concurrency.py and the semaphores around the call in solve_dependencies /
// _solve_generator in fastapi/dependencies/utils.py; docs/design/api.md §5.2).
//
// A dependency with a limit runs under a semaphore: at most N executions of it are in
// flight, the others wait their turn in the order they came. Two limits can apply to one
// use: the declaration's (the `max_concurrency=N` tag, Edge.Sem: one semaphore for a
// struct field, shared by every route that uses the struct) and the provider's
// (MaxConcurrency, Node.Sem: one for every route of the App). All the semaphores belong to
// the App (depgraph.LimitStore). They are taken in that order, always,
// so two limits cannot be taken the other way round by another request.
//
// What counts as in flight follows FastAPI:
//
//   - A plain dependency holds its unit while its function runs.
//   - A dependency with teardown (yield) holds it until its cleanup has run, so N is the
//     number of open resources, not of the calls that are opening one. The solver
//     therefore wraps the cleanup it keeps (runLimited).
//   - A cached value is not an execution: a use that finds the value in the cache never
//     gets here. A nocache use runs again and takes another unit.
//   - The unit comes back on every way out: an error of the dependency, a panic, a
//     validation error of a later dependency, the failure of the handler. All of them
//     reach the cleanups that the request holds, or the deferred release below.
//
// Waiting honours the context of the request: a client that goes away stops waiting
// (the request ends as a disconnect), a deadline is an error of the request. A request
// that is the only one holding all the units of a semaphore and asks for one more would
// wait for itself for ever (two nocache uses of a yield dependency with a limit of 1, in
// FastAPI too); that is detected and reported instead.

// runLimited runs the node n under the semaphores of its declaration and provider.
func (s *solver) runLimited(edgeSem *depgraph.Semaphore, n *depgraph.Node, in reflect.Value) (reflect.Value, error) {
	got, err := s.acquire(edgeSem, n)
	if err != nil {
		return reflect.Value{}, err
	}
	kept := false
	defer func() {
		if !kept {
			// Nothing stays held: whatever was taken goes back, panic included.
			got.release()
		}
	}()
	before := len(s.cleanups)
	v, err := s.runNode(n, in)
	if err == nil && len(s.cleanups) > before {
		// The dependency has a teardown: its units are held until the teardown ran.
		kept = true
		for _, sem := range got.sems {
			if sem != nil {
				s.holds = append(s.holds, sem)
			}
		}
		last := &s.cleanups[len(s.cleanups)-1]
		inner := last.fn
		last.fn = func(ctx context.Context, err error) error {
			defer got.release()
			return inner(ctx, err)
		}
	}
	return v, err
}

// lease is the units a dependency holds: one per semaphore.
type lease struct{ sems [2]*depgraph.Semaphore }

func (l lease) release() {
	for i := len(l.sems) - 1; i >= 0; i-- {
		if l.sems[i] != nil {
			l.sems[i].Release()
		}
	}
}

// acquire takes a unit of each limit of the use.
func (s *solver) acquire(edgeSem *depgraph.Semaphore, n *depgraph.Node) (lease, error) {
	var l lease
	for i, sem := range [2]*depgraph.Semaphore{edgeSem, n.Sem} {
		if sem == nil {
			continue
		}
		if err := s.acquireOne(sem, n); err != nil {
			l.release()
			return lease{}, err
		}
		l.sems[i] = sem
	}
	return l, nil
}

func (s *solver) acquireOne(sem *depgraph.Semaphore, n *depgraph.Node) error {
	if sem.TryAcquire() {
		return nil
	}
	if s.sess != nil {
		return s.sess.waitUnit(s, sem, n) // the units of the whole operation, not of one Solve
	}
	if heldBy(s.holds, sem) >= sem.Cap() {
		return selfWaitError(sem, n)
	}
	return s.acquireError(sem.Acquire(s.ctx), n)
}

// selfWaitError is the error of a request that holds all the units of sem until its
// cleanups and asks for one more.
func selfWaitError(sem *depgraph.Semaphore, n *depgraph.Node) error {
	return fmt.Errorf("fastapi: %s has max_concurrency %d and this request already holds all of it until its cleanup, "+
		"so it would wait for itself: raise the limit, or do not use the dependency twice in one request with nocache", n.Desc, sem.Cap())
}

// acquireError is the error of a wait for a unit of the node n that ended with err (nil: the
// unit was taken).
func (s *solver) acquireError(err error, n *depgraph.Node) error {
	if err == nil {
		return nil
	}
	if s.req != nil && errors.Is(err, context.Canceled) {
		return fmt.Errorf("%w: waiting for max_concurrency of %s: %w", responses.ErrClientDisconnect, n.Desc, err)
	}
	return fmt.Errorf("fastapi: waiting for max_concurrency of %s: %w", n.Desc, err)
}

// heldBy counts the units of sem that holds has.
func heldBy(holds []*depgraph.Semaphore, sem *depgraph.Semaphore) int {
	c := 0
	for _, h := range holds {
		if h == sem {
			c++
		}
	}
	return c
}
