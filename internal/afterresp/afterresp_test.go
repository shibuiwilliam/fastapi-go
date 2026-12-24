package afterresp

import (
	"context"
	"testing"
)

func TestFromContextWithout(t *testing.T) {
	t.Parallel()
	if s, ok := FromContext(context.Background()); ok || s != nil {
		t.Fatalf("FromContext = %v, %v; want none", s, ok)
	}
}

func TestInnermostSinkWins(t *testing.T) {
	t.Parallel()
	var outer, inner int
	ctx := WithSink(context.Background(), func(func(context.Context) error) { outer++ })
	ctx = WithSink(ctx, func(run func(context.Context) error) { inner++; _ = run(ctx) })
	s, ok := FromContext(ctx)
	if !ok {
		t.Fatal("no sink")
	}
	var ran bool
	s(func(context.Context) error { ran = true; return nil })
	if outer != 0 || inner != 1 || !ran {
		t.Fatalf("outer=%d inner=%d ran=%v", outer, inner, ran)
	}
}

func TestNilSinkIsNone(t *testing.T) {
	t.Parallel()
	if _, ok := FromContext(WithSink(context.Background(), nil)); ok {
		t.Fatal("a nil Sink must count as none")
	}
}

func TestTaskHook(t *testing.T) {
	t.Parallel()
	if TaskHookFrom(context.Background()) != nil {
		t.Fatal("a hook without WithTaskHook")
	}
	var started, ended int
	ctx := WithTaskHook(context.Background(), func(ctx context.Context, task func(context.Context) error) (context.Context, func(error)) {
		started++
		return ctx, func(error) { ended++ }
	})
	h := TaskHookFrom(ctx)
	if h == nil {
		t.Fatal("no hook")
	}
	_, end := h(ctx, func(context.Context) error { return nil })
	end(nil)
	if started != 1 || ended != 1 {
		t.Fatalf("started=%d ended=%d", started, ended)
	}
}
