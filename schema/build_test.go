package schema

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// fresh returns a private copy of the compiled graph of typ (cycles preserved)
// with empty stage cells, so that tests do not share artifacts through the
// canonical nodes.
func fresh(t *testing.T, typ reflect.Type) *Type {
	t.Helper()
	return cloneGraph(mustCompile(t, typ), map[*Type]*Type{})
}

func cloneGraph(n *Type, seen map[*Type]*Type) *Type {
	if n == nil {
		return nil
	}
	if c, ok := seen[n]; ok {
		return c
	}
	c := n.derive()
	c.Base = nil
	seen[n] = c
	c.Elem = cloneGraph(n.Elem, seen)
	c.Key = cloneGraph(n.Key, seen)
	c.Fields = nil
	for _, f := range n.Fields {
		cf := *f
		cf.Type = cloneGraph(f.Type, seen)
		c.Fields = append(c.Fields, &cf)
	}
	return c
}

// shape is a tiny stand-in for a decoder: it records the kind and links to the
// shapes of the nodes a node refers to.
type shape struct {
	kind   Kind
	elem   *shape
	key    *shape
	fields []*shape
}

func shapeFill(s *Session[shape], t *Type, out *shape) error {
	out.kind = t.Kind
	var err error
	if t.Elem != nil {
		if out.elem, err = s.Build(t.Elem); err != nil {
			return err
		}
	}
	if t.Key != nil {
		if out.key, err = s.Build(t.Key); err != nil {
			return err
		}
	}
	for _, f := range t.Fields {
		fs, err := s.Build(f.Type)
		if err != nil {
			return err
		}
		out.fields = append(out.fields, fs)
	}
	return nil
}

func TestBuilderRecursiveTree(t *testing.T) {
	t.Parallel()
	b := NewBuilder(StageDecode, shapeFill)
	tr := fresh(t, reflect.TypeFor[tree]())
	root, err := b.Build(tr)
	if err != nil {
		t.Fatal(err)
	}
	if root.kind != KindStruct || len(root.fields) != 4 {
		t.Fatalf("root = %+v", root)
	}
	children := root.fields[1] // []tree
	if children.kind != KindSlice || children.elem != root {
		t.Error("children.elem is not the root shape itself")
	}
	if parent := root.fields[2]; parent.kind != KindPtr || parent.elem != root {
		t.Error("parent.elem is not the root shape itself")
	}
	if idx := root.fields[3]; idx.kind != KindMap || idx.elem.elem != root || idx.key.kind != KindString {
		t.Error("index shape wrong")
	}
	again, err := b.Build(tr)
	if err != nil || again != root {
		t.Errorf("second Build = %p, %v; want the cached %p", again, err, root)
	}
}

func TestBuilderMutualAndSelfReferences(t *testing.T) {
	t.Parallel()
	b := NewBuilder(StageEncode, shapeFill)
	aNode := fresh(t, reflect.TypeFor[mutA]())
	a, err := b.Build(aNode)
	if err != nil {
		t.Fatal(err)
	}
	bs := a.fields[0].elem // *mutB
	if bs.kind != KindStruct || bs.fields[0].elem != a {
		t.Error("mutB.as does not lead back to the mutA shape")
	}
	// Building B afterwards reuses the shape reached through A.
	b2, err := b.Build(aNode.Fields[0].Type.Elem)
	if err != nil || b2 != bs {
		t.Errorf("mutB shape = %p, %v; want %p", b2, err, bs)
	}
	m, err := b.Build(fresh(t, reflect.TypeFor[selfMap]()))
	if err != nil || m.elem != m {
		t.Errorf("selfMap shape: %+v %v", m, err)
	}
	s, err := b.Build(fresh(t, reflect.TypeFor[selfSlice]()))
	if err != nil || s.elem != s {
		t.Errorf("selfSlice shape: %+v %v", s, err)
	}
}

func TestBuilderStagesAreIndependent(t *testing.T) {
	t.Parallel()
	type other struct{ n int }
	bs := NewBuilder(StageSchema, shapeFill)
	bo := NewBuilder(StageDecode, func(_ *Session[other], t *Type, out *other) error { out.n = int(t.Kind); return nil })
	n := fresh(t, reflect.TypeFor[Item]())
	s, err := bs.Build(n)
	if err != nil {
		t.Fatal(err)
	}
	o, err := bo.Build(n)
	if err != nil || o.n != int(KindStruct) || s.kind != KindStruct {
		t.Errorf("o=%+v s=%+v err=%v", o, s, err)
	}
}

func TestBuilderConcurrent(t *testing.T) {
	t.Parallel()
	for range 20 {
		var fills atomic.Int32
		b := NewBuilder(StageDecode, func(s *Session[shape], t *Type, out *shape) error {
			fills.Add(1)
			return shapeFill(s, t, out)
		})
		nodes := []*Type{
			fresh(t, reflect.TypeFor[tree]()), fresh(t, reflect.TypeFor[mutA]()),
			fresh(t, reflect.TypeFor[mutB]()), fresh(t, reflect.TypeFor[selfMap]()),
		}
		const workers = 16
		results := make([][]*shape, workers)
		var wg sync.WaitGroup
		for w := range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out := make([]*shape, len(nodes))
				for i := range nodes {
					idx := (i + w) % len(nodes)
					s, err := b.Build(nodes[idx])
					if err != nil {
						t.Error(err)
						return
					}
					// A returned artifact is always complete.
					if s.kind == KindInvalid || (s.kind == KindStruct && len(s.fields) == 0) {
						t.Errorf("incomplete artifact for %v: %+v", nodes[idx].GoType, s)
					}
					out[idx] = s
				}
				results[w] = out
			}()
		}
		wg.Wait()
		for w := 1; w < workers; w++ {
			for i := range nodes {
				if results[w] == nil || results[0] == nil || results[w][i] != results[0][i] {
					t.Fatalf("workers 0 and %d disagree on node %d", w, i)
				}
			}
		}
	}
}

func TestBuilderPanicIsAnErrorAndRollsBack(t *testing.T) {
	t.Parallel()
	var explode atomic.Bool
	explode.Store(true)
	b := NewBuilder(StageEncode, func(s *Session[shape], t *Type, out *shape) error {
		if t.Kind == KindFloat && explode.Load() {
			panic("boom")
		}
		return shapeFill(s, t, out)
	})
	tr := fresh(t, reflect.TypeFor[Item]()) // name, price (float), tax (*float)
	for range 2 {
		out, err := b.Build(tr)
		if err == nil || out != nil || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("Build = %v, %v; want the panic as an error", out, err)
		}
	}
	// Nothing is left behind: not the struct, not the string field already built.
	for _, n := range []*Type{tr, tr.Fields[0].Type, tr.Fields[1].Type} {
		if n.cells[StageEncode].Load() != nil {
			t.Errorf("a failed Build left a cell on %v", n.GoType)
		}
	}
	explode.Store(false)
	out, err := b.Build(tr)
	if err != nil || len(out.fields) != 3 {
		t.Fatalf("retry = %+v, %v", out, err)
	}
}

func TestBuilderErrorRollsBackEverything(t *testing.T) {
	t.Parallel()
	errBad := errors.New("bad")
	b := NewBuilder(StageSchema, func(s *Session[shape], t *Type, out *shape) error {
		if t.Kind == KindMap {
			return errBad
		}
		return shapeFill(s, t, out)
	})
	tr := fresh(t, reflect.TypeFor[tree]())
	if _, err := b.Build(tr); !errors.Is(err, errBad) {
		t.Fatalf("err = %v", err)
	}
	if tr.cells[StageSchema].Load() != nil {
		t.Error("the root cell survived a failed build")
	}
}

func TestBuilderHitDoesNotAllocate(t *testing.T) {
	b := NewBuilder(StageDecode, shapeFill)
	n := fresh(t, reflect.TypeFor[tree]())
	if _, err := b.Build(n); err != nil {
		t.Fatal(err)
	}
	if a := testing.AllocsPerRun(100, func() { _, _ = b.Build(n) }); a != 0 {
		t.Errorf("a Build hit allocates %v times", a)
	}
}

func TestNewBuilderValidates(t *testing.T) {
	t.Parallel()
	defer func() {
		if recover() == nil {
			t.Error("NewBuilder with an invalid stage must panic")
		}
	}()
	NewBuilder(Stage(99), shapeFill)
}

func TestBuilderSharedStageIsReported(t *testing.T) {
	t.Parallel()
	n := fresh(t, reflect.TypeFor[Pair[int, Item]]())
	b1 := NewBuilder(StageEncode, shapeFill)
	if _, err := b1.Build(n); err != nil {
		t.Fatal(err)
	}
	type other struct{}
	b2 := NewBuilder(StageEncode, func(s *Session[other], t *Type, out *other) error {
		_, err := s.Build(t)
		return err
	})
	// The root cell holds a *shape; a different T for the same stage is a bug and is
	// reported, not a panic.
	if _, err := b2.Build(n); err == nil || !strings.Contains(err.Error(), "share a stage") {
		t.Fatalf("err = %v, want a shared-stage error", err)
	}
}
