package exec

import (
	"strconv"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The result of an execution is a tree that is written once it is complete
// (docs/design/graphql.md 8.4.7). A position is written by exactly one goroutine,
// and its parent reads it after the join that waited for it, so the nodes need no
// locks.

type nodeKind uint8

const (
	nullN nodeKind = iota // null; kids may be kept for the errors of a propagated null
	leafN                 // a value that is already written as JSON
	objN
	listN
)

type node struct {
	kind nodeKind
	leaf []byte
	keys []string // objN: the response keys, shared with the plan
	kids []node
	// err is the error recorded at this position (at most one per position).
	err *ResponseError
}

// nullify makes the position null, as the propagation of a null from a child
// does. The children stay for the collection of their errors.
func (n *node) nullify() {
	n.kind = nullN
	n.leaf = nil
}

func (n *node) isNull() bool { return n.kind == nullN }

func (n *node) appendJSON(dst []byte) []byte {
	switch n.kind {
	case leafN:
		return append(dst, n.leaf...)
	case objN:
		dst = append(dst, '{')
		for i := range n.kids {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = jsonx.AppendString(dst, n.keys[i])
			dst = append(dst, ':')
			dst = n.kids[i].appendJSON(dst)
		}
		return append(dst, '}')
	case listN:
		dst = append(dst, '[')
		for i := range n.kids {
			if i > 0 {
				dst = append(dst, ',')
			}
			dst = n.kids[i].appendJSON(dst)
		}
		return append(dst, ']')
	}
	return append(dst, "null"...)
}

// collectErrors appends the errors of the tree in pre-order: the error of a
// position, then those of its children in the order of the response. The order
// is the same for every schedule of the goroutines.
func (n *node) collectErrors(out []*ResponseError) []*ResponseError {
	if n.err != nil {
		out = append(out, n.err)
	}
	for i := range n.kids {
		out = n.kids[i].collectErrors(out)
	}
	return out
}

// path is the response path of a position, a linked list that is shared by the
// children.
type path struct {
	parent *path
	name   string
	idx    int
	isIdx  bool
}

func (p *path) field(name string) *path { return &path{parent: p, name: name} }
func (p *path) index(i int) *path       { return &path{parent: p, idx: i, isIdx: true} }

func (p *path) slice() []any {
	n := 0
	for q := p; q != nil; q = q.parent {
		n++
	}
	out := make([]any, n)
	for q := p; q != nil; q = q.parent {
		n--
		if q.isIdx {
			out[n] = q.idx
		} else {
			out[n] = q.name
		}
	}
	return out
}

func (p *path) String() string {
	var b []byte
	for _, v := range p.slice() {
		switch x := v.(type) {
		case int:
			b = append(b, '[')
			b = strconv.AppendInt(b, int64(x), 10)
			b = append(b, ']')
		default:
			if len(b) > 0 {
				b = append(b, '.')
			}
			b = append(b, x.(string)...)
		}
	}
	return string(b)
}
