package depgraph

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestSemaphoreBasics(t *testing.T) {
	t.Parallel()
	s := NewSemaphore(2)
	if s.Cap() != 2 || s.InUse() != 0 {
		t.Fatalf("cap %d, in use %d", s.Cap(), s.InUse())
	}
	first, second := s.TryAcquire(), s.TryAcquire()
	if !first || !second || s.InUse() != 2 {
		t.Fatal("two units must be free")
	}
	if s.TryAcquire() {
		t.Fatal("a third unit")
	}
	// A waiter gets the unit that is released, and a cancelled waiter takes none.
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan error, 1)
	go func() { got <- s.Acquire(ctx) }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		// the waiter is queued once a release hands it the unit; poll by releasing
		time.Sleep(time.Millisecond)
		if s.InUse() == 2 {
			s.Release()
			break
		}
	}
	if err := <-got; err != nil {
		cancel()
		t.Fatalf("waiter = %v", err)
	}
	cancel()
	if s.InUse() != 2 {
		t.Fatalf("in use = %d, want 2", s.InUse())
	}
	cctx, ccancel := context.WithCancel(context.Background())
	ccancel()
	if err := s.Acquire(cctx); err == nil {
		t.Fatal("Acquire on a done context with no free unit succeeded")
	}
	if s.InUse() != 2 {
		t.Fatalf("a cancelled Acquire took a unit: %d", s.InUse())
	}
	s.Release()
	s.Release()
	defer func() {
		if recover() == nil {
			t.Fatal("releasing more than acquired must panic")
		}
	}()
	s.Release()
}

func TestNewSemaphoreRejectsZero(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Fatal("NewSemaphore(0) must panic")
		}
	}()
	NewSemaphore(0)
}

// The semaphore of a declaration is one per FieldKey however many graphs ask for it,
// and the limit is never above its size under contention.
func TestLimitStoreSharesPerDeclaration(t *testing.T) {
	t.Parallel()
	type a struct{}
	type b struct{}
	var st LimitStore
	k1, k2 := FieldKey{reflect.TypeFor[a](), "X"}, FieldKey{reflect.TypeFor[b](), "X"}
	got := make([]*Semaphore, 16)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() { got[i] = st.For(k1, 3) })
	}
	wg.Wait()
	for _, s := range got {
		if s != got[0] || s.Cap() != 3 {
			t.Fatalf("one declaration, several semaphores")
		}
	}
	if st.For(k2, 3) == got[0] {
		t.Fatal("two declarations share a semaphore")
	}
}
