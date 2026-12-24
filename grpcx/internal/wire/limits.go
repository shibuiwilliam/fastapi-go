package wire

import (
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The default limits on errors. A request cannot make more errors than MaxErrors
// (a message with a million elements that all break a constraint would otherwise
// make a million error values, and a response of hundreds of megabytes), and the
// locations of the errors have MaxLocElements elements in all (a message nested
// thousands of levels deep has errors whose locations are that long). REST has no
// such limit (docs/plan/risks.md R-13); the first MaxErrors errors are enough to
// tell the client what is wrong. docs/design/grpc.md section 9.6.2.
const (
	MaxErrors      = 100
	MaxLocElements = 1 << 15
)

// Limits are the limits of a Decode (and Check) call. A zero field means the
// default (DefaultLimits), so that a limit cannot be switched off; use a large
// value for that.
//
// The memory limit of Decode is MemoryFloor + MaxExpansion * the size of the
// message. The default of MemoryFloor is 4 MiB, the largest message grpc-go
// receives by default, so that what a method that accepts the default size may
// use for the values of its messages does not depend on the factor; the factor
// of 64 is more than any message that a client could write on purpose needs (a
// list of messages of one empty message each takes two bytes on the wire and about
// 16 to 48 bytes as Go values, a Struct entry about 300) and far less than what a
// message made to expand would take. grpcx is to derive MemoryFloor from the
// receive size limit of the server (its MaxRecvMsgSize), the one number an operator
// sizes the memory of the process by.
type Limits struct {
	// MaxDepth is the deepest nesting of messages (and of google.protobuf.Value)
	// that Decode accepts. Default: MaxDepth (10000, protobuf-go's limit). A type
	// that does not refer to itself cannot nest deeper than its declaration.
	MaxDepth int
	// MemoryFloor is the Go memory (bytes) a message may use however small it is.
	MemoryFloor int64
	// MaxExpansion is the factor of the size of the message that is added to
	// MemoryFloor.
	MaxExpansion int64
	// MaxErrors is the number of validation errors at most reported: the first
	// ones in declaration order when there are fewer conversion errors than
	// MaxErrors. With more, the errors are some MaxErrors of those found; the
	// request is invalid in any case.
	MaxErrors int
	// MaxLocElements is the number of elements of the locations of all the errors
	// together.
	MaxLocElements int
}

// DefaultLimits returns the limits a Message has until WithLimits.
func DefaultLimits() Limits {
	return Limits{MaxDepth: MaxDepth, MemoryFloor: MemoryFloor, MaxExpansion: MaxExpansion, MaxErrors: MaxErrors, MaxLocElements: MaxLocElements}
}

// resolved replaces the zero fields by their defaults.
func (l Limits) resolved() Limits {
	if l.MaxDepth <= 0 {
		l.MaxDepth = MaxDepth
	}
	if l.MemoryFloor <= 0 {
		l.MemoryFloor = MemoryFloor
	}
	if l.MaxExpansion <= 0 {
		l.MaxExpansion = MaxExpansion
	}
	if l.MaxErrors <= 0 {
		l.MaxErrors = MaxErrors
	}
	if l.MaxLocElements <= 0 {
		l.MaxLocElements = MaxLocElements
	}
	return l
}

// WithLimits returns a copy of the message plan that decodes (and checks) with the
// limits l. The plan it is called on, and the plans of the messages inside, are not
// changed: the limits of the outermost message of a call are the ones that count.
func (m *Message) WithLimits(l Limits) *Message {
	cp := *m
	cp.lim = l
	return &cp
}

// The trie of positions. The conversion errors that Decode finds are recorded by
// the position of the value (the path of the fields, indexes and keys) and the
// validation walk looks for the errors of each position it visits. A position is
// a node of a trie (its parent and the last element of the path), so that finding
// it costs one map lookup however deep it is; a string of the whole path would
// cost the depth, for every node (a quadratic cost for a deep message).
const rootID uint32 = 1

type trieKey struct {
	parent uint32
	kind   uint8
	idx    int
	name   string
}

func keyOfSeg(parent uint32, s seg) trieKey {
	k := trieKey{parent: parent, kind: s.kind}
	switch s.kind {
	case segIdx:
		k.idx = s.idx
	case segKey:
		k.name = keyText(s.kv)
	default:
		k.name = s.name
	}
	return k
}

type trie struct {
	kids map[trieKey]uint32
	errs map[uint32][]schema.ErrorDetail
	n    uint32
}

func (t *trie) root() uint32 {
	if t.n == 0 {
		t.n = rootID
	}
	return rootID
}

// find returns the node below parent for s, or 0 when it does not exist.
func (t *trie) find(parent uint32, s seg) uint32 { return t.kids[keyOfSeg(parent, s)] }

// intern returns the node below parent for s, making it when it does not exist.
func (t *trie) intern(parent uint32, s seg) (id uint32, created bool) {
	k := keyOfSeg(parent, s)
	if id, ok := t.kids[k]; ok {
		return id, false
	}
	if t.kids == nil {
		t.kids = map[trieKey]uint32{}
	}
	t.root()
	t.n++
	t.kids[k] = t.n
	return t.n, true
}

func (t *trie) add(pos uint32, errs []schema.ErrorDetail) {
	if t.errs == nil {
		t.errs = map[uint32][]schema.ErrorDetail{}
	}
	t.errs[pos] = append(t.errs[pos], errs...)
}
