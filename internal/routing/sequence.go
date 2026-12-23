package routing

import (
	"errors"
)

// seqRef locates a registered entry inside a Sequence.
type seqRef struct {
	seg   int // index into Sequence.segs
	local int // index inside the segment's Table; unused for hosts
}

// seqSeg is one stretch of a Sequence: either a Table of consecutive path
// routes and mounts, or a single Host pattern.
type seqSeg struct {
	table  *Table
	host   *Pattern
	offset int // registration index of the segment's first entry
}

// SequenceBuilder collects routes, mounts and hosts in registration order,
// which is how a Starlette Router holds them in one list.
type SequenceBuilder struct {
	pending TableBuilder
	pendOff int // registration index of pending's first entry
	segs    []seqSeg
	refs    []seqRef
}

// AddRoute appends a path route or mount (see [Entry]) and returns its
// registration index.
func (b *SequenceBuilder) AddRoute(e Entry) (int, error) {
	local, err := b.pending.Add(e)
	if err != nil {
		return 0, err
	}
	b.refs = append(b.refs, seqRef{seg: len(b.segs), local: local})
	return len(b.refs) - 1, nil
}

// AddHost appends a Host route (a host pattern) and returns its registration
// index. It ends the current stretch of path routes, so that the host keeps its
// place in the order.
func (b *SequenceBuilder) AddHost(p *Pattern) (int, error) {
	if p == nil || !p.isHost {
		return 0, errors.New("routing: AddHost needs a host pattern")
	}
	b.flush()
	b.segs = append(b.segs, seqSeg{host: p, offset: len(b.refs)})
	b.refs = append(b.refs, seqRef{seg: len(b.segs) - 1})
	b.pendOff = len(b.refs)
	return len(b.refs) - 1, nil
}

func (b *SequenceBuilder) flush() {
	if len(b.pending.entries) == 0 {
		return
	}
	b.segs = append(b.segs, seqSeg{table: b.pending.Build(), offset: b.pendOff})
	b.pending = TableBuilder{}
	b.pendOff = len(b.refs)
}

// Build freezes the sequence. The builder must not be used afterwards.
func (b *SequenceBuilder) Build() *Sequence {
	b.flush()
	return &Sequence{segs: b.segs, refs: b.refs}
}

// Sequence matches routes, mounts and hosts registered in one ordered list
// with Starlette's Router semantics: the first entry that matches fully wins,
// else the first partial match (405) is reported, whatever the kind of entry.
//
// This is how design decision D-013 is kept when Host routes are mixed in. A
// Host depends on the Host header, not on the path, so it cannot be a node of
// the path trie; instead the list is cut at every Host into stretches, each a
// [Table] (trie plus registration order inside the stretch), and the stretches
// are tried in order. A FULL match of an earlier stretch beats everything
// after it, exactly as in a linear scan.
//
// A Sequence is immutable and safe for concurrent use.
type Sequence struct {
	segs []seqSeg
	refs []seqRef
}

// Len returns the number of entries.
func (s *Sequence) Len() int { return len(s.refs) }

// IsHost reports whether entry i is a Host.
func (s *Sequence) IsHost(i int) bool { return s.segs[s.refs[i].seg].host != nil }

// Pattern returns the pattern of entry i.
func (s *Sequence) Pattern(i int) *Pattern {
	r := s.refs[i]
	if h := s.segs[r.seg].host; h != nil {
		return h
	}
	return s.segs[r.seg].table.Pattern(r.local)
}

// Methods returns the allowed methods of entry i like [Table.Methods]; empty
// for hosts and for routes that allow any method.
func (s *Sequence) Methods(i int) []string {
	r := s.refs[i]
	if s.segs[r.seg].host != nil {
		return nil
	}
	return s.segs[r.seg].table.Methods(r.local)
}

// Lookup finds the entry for a request: host is the Host header value ("" if
// absent), path the decoded route path and method the request method, compared
// as is. It returns the registration index and the kind of match, or -1 and
// [MatchNone]. Parameters of the matching entry (only) are appended to params.
// A Host entry matches whatever the path is; a caller then continues with the
// sub-router of that host.
func (s *Sequence) Lookup(scope Scope, host, path, method string, params *Params) (int, Match) {
	base := params.Len()
	partial, partialEnd := -1, base
	for i := range s.segs {
		seg := &s.segs[i]
		var idx int
		var m Match
		if seg.host != nil {
			idx, m = seg.offset, MatchNone
			if seg.host.MatchHost(host, params) {
				m = MatchFull
			}
		} else {
			var local int
			local, m = seg.table.Lookup(scope, path, method, params)
			idx = seg.offset + local
		}
		switch m {
		case MatchFull:
			if partial >= 0 {
				// Drop the parameters of the earlier partial match.
				k := copy(params.names[base:], params.names[partialEnd:])
				copy(params.values[base:], params.values[partialEnd:])
				params.Truncate(base + k)
			}
			return idx, MatchFull
		case MatchPartial:
			if partial < 0 {
				partial, partialEnd = idx, params.Len()
			} else {
				params.Truncate(partialEnd)
			}
		}
	}
	if partial >= 0 {
		return partial, MatchPartial
	}
	return -1, MatchNone
}
