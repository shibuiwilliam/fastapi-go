package schema

import (
	"fmt"
	"sync"
	"sync/atomic"
)

// Stage identifies one of the per-node artifacts that the stages after
// compilation attach to a *Type: the decoder, the serializer and the JSON Schema
// fragment. Each stage has one Builder and one cell per node.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Stage uint8

// The stages.
const (
	StageDecode Stage = iota
	StageEncode
	StageSchema
	numStages
)

// cell is the slot of one stage on one node. val is the *T allocated by the
// Builder; done becomes true once the whole build that allocated it succeeded.
type cell struct {
	val  any
	done atomic.Bool
}

// Builder builds the per-node artifact T of one stage lazily and caches it on
// the node (compare Compile, which does the same for the nodes themselves).
// It handles recursive types by two-phase construction: Session.Build hands out
// a pointer to the artifact of a node that is still being built, so a node can
// refer to itself or to its ancestors before they are filled in.
//
// Example, a decoder for the decode stage:
//
//	type decoder struct {
//		kind   Kind
//		elem   *decoder   // slice, map, ptr
//		fields []*decoder // struct
//	}
//
//	var decoders = NewBuilder(StageDecode, func(s *Session[decoder], t *Type, out *decoder) error {
//		out.kind = t.Kind
//		if t.Elem != nil {
//			e, err := s.Build(t.Elem) // for a recursive type this is out itself or an
//			if err != nil {           // ancestor, possibly not filled in yet: only
//				return err            // store the pointer, never read through it here
//			}
//			out.elem = e
//		}
//		for _, f := range t.Fields {
//			fd, err := s.Build(f.Type)
//			if err != nil {
//				return err
//			}
//			out.fields = append(out.fields, fd)
//		}
//		return nil
//	})
//
//	d, err := decoders.Build(node) // fully built when Build returns
//
// Builder.Build is safe for concurrent use: a call that finds the artifact
// complete is a lock-free atomic load; the first builds are serialised, and a
// goroutine never sees an artifact that is still being filled in. If the fill
// function returns an error or panics (the panic is returned as an error), every
// artifact allocated by that Build call is discarded, so the nodes are left as
// if the call had never happened and a later Build may retry.
//
// The fill function must reach other nodes only through Session.Build, never
// through Builder.Build of the same builder (that would deadlock on the build
// lock), and it must not call other builders' Build methods in a cycle.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Builder[T any] struct {
	stage Stage
	fill  func(s *Session[T], t *Type, out *T) error
	mu    sync.Mutex
}

// NewBuilder returns a Builder for the stage. fill populates out, a fresh zero T
// owned by node t. It panics if the stage is invalid or fill is nil (a
// programming error).
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func NewBuilder[T any](stage Stage, fill func(s *Session[T], t *Type, out *T) error) *Builder[T] {
	if stage >= numStages || fill == nil {
		panic("schema: NewBuilder needs a valid stage and a fill function")
	}
	return &Builder[T]{stage: stage, fill: fill}
}

// Build returns the artifact of t, building it and everything it reaches on
// first use. The result is complete.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (b *Builder[T]) Build(t *Type) (*T, error) {
	if c := t.cells[b.stage].Load(); c != nil && c.done.Load() {
		return cellValue[T](c, t, b.stage) // lock-free hit
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	// Another goroutine may have finished it while we waited for the lock.
	if c := t.cells[b.stage].Load(); c != nil && c.done.Load() {
		return cellValue[T](c, t, b.stage)
	}
	s := &Session[T]{b: b}
	out, err := s.run(t)
	if err != nil {
		s.rollback()
		return nil, err
	}
	for _, n := range s.created {
		n.cells[b.stage].Load().done.Store(true)
	}
	return out, nil
}

// Session is one Build call of a Builder. Fill functions receive it to build
// the artifacts of the nodes they refer to.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
type Session[T any] struct {
	b       *Builder[T]
	created []*Type
}

// Build returns the artifact of t. If t is already built it is returned; if t is
// being built in this session (a recursive reference), the pointer to its
// not-yet-complete artifact is returned; otherwise it is allocated, registered
// and filled in. The returned pointer may be incomplete until the outermost
// Builder.Build returns, so a fill function must only store it.
//
// Unstable: engine API of package schema. It may change in any release; see
// the package documentation.
func (s *Session[T]) Build(t *Type) (*T, error) {
	if c := t.cells[s.b.stage].Load(); c != nil {
		return cellValue[T](c, t, s.b.stage)
	}
	return s.run(t)
}

// cellValue returns the artifact in c, or an error when another Builder with a
// different artifact type uses the same stage (a programming error).
func cellValue[T any](c *cell, t *Type, stage Stage) (*T, error) {
	p, ok := c.val.(*T)
	if !ok {
		return nil, fmt.Errorf("schema: stage %d of %v holds a %T, not %T: two builders share a stage", stage, t.GoType, c.val, p)
	}
	return p, nil
}

// run allocates and registers the artifact of t, then fills it in.
func (s *Session[T]) run(t *Type) (out *T, err error) {
	out = new(T)
	t.cells[s.b.stage].Store(&cell{val: out})
	s.created = append(s.created, t)
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("schema: building %v panicked: %v", t.GoType, r)
		}
	}()
	if err := s.b.fill(s, t, out); err != nil {
		return nil, err
	}
	return out, nil
}

// rollback discards every artifact this session allocated.
func (s *Session[T]) rollback() {
	for _, n := range s.created {
		n.cells[s.b.stage].Store(nil)
	}
}
