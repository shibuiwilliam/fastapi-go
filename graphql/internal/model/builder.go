package model

import (
	"fmt"
	"reflect"
)

type regKind uint8

const (
	regObject regKind = iota
	regInput
	regEnum
	regScalar
	regUnion
	regInterface
)

type typeReg struct {
	kind    regKind
	t       reflect.Type
	meta    TypeMeta
	fields  reflect.Type // interface: the struct that declares the fields
	members []reflect.Type
}

type rootReg struct {
	name string
	out  reflect.Type
	args []ArgSpec
	meta FieldMeta
}

type resolverReg struct {
	src reflect.Type
	rootReg
}

// Builder collects the registrations of a schema; Build turns them into a
// Schema. Registration is not safe for concurrent use (the public Schema
// serialises it). Registration problems that are local mistakes (a bad root
// field name) panic, the rest is reported by Build all at once.
type Builder struct {
	cfg       Config
	roots     [3][]*rootReg
	resolvers []*resolverReg
	regs      []*typeReg
	regIndex  map[regKey]*typeReg
}

type regKey struct {
	kind regKind
	t    reflect.Type
}

// NewBuilder returns an empty builder.
func NewBuilder(cfg Config) *Builder {
	return &Builder{cfg: cfg, regIndex: map[regKey]*typeReg{}}
}

func (b *Builder) register(kind regKind, t reflect.Type, m TypeMeta) *typeReg {
	k := regKey{kind, t}
	r := b.regIndex[k]
	if r == nil {
		r = &typeReg{kind: kind, t: t}
		b.regIndex[k] = r
		b.regs = append(b.regs, r)
	}
	if m.Name != "" {
		r.meta.Name = m.Name
	}
	if m.Description != "" {
		r.meta.Description = m.Description
	}
	return r
}

// Object registers the object type for the Go struct t: it overrides the name
// and description and makes the type part of the schema even if no field
// reaches it (Strawberry: @strawberry.type).
func (b *Builder) Object(t reflect.Type, m TypeMeta) { b.register(regObject, t, m) }

// Input registers the input object type for the Go struct t.
func (b *Builder) Input(t reflect.Type, m TypeMeta) { b.register(regInput, t, m) }

// Enum registers the enum for the Go type t (one implementing schema.Enum).
func (b *Builder) Enum(t reflect.Type, m TypeMeta) { b.register(regEnum, t, m) }

// Scalar registers the custom scalar for the Go type t (one whose pointer
// implements encoding.TextUnmarshaler).
func (b *Builder) Scalar(t reflect.Type, m TypeMeta) { b.register(regScalar, t, m) }

// Union registers the Go interface t as a union of the member structs.
func (b *Builder) Union(t reflect.Type, m TypeMeta, members []reflect.Type) {
	r := b.register(regUnion, t, m)
	r.members = append(r.members, members...)
}

// Interface registers the Go interface t as a GraphQL interface whose fields are
// the fields of the struct fields; members are the object types that implement it.
func (b *Builder) Interface(t, fields reflect.Type, m TypeMeta, members []reflect.Type) {
	r := b.register(regInterface, t, m)
	r.fields = fields
	r.members = append(r.members, members...)
}

func mustName(name string) {
	if !ValidName(name) {
		panic(fmt.Sprintf("graphql: invalid field name %q (a GraphQL name matches [_A-Za-z][_0-9A-Za-z]* and does not start with \"__\")", name))
	}
}

// Root adds a field to the Query, Mutation or Subscription type. It panics for
// a name that is not a valid GraphQL name.
func (b *Builder) Root(op Op, name string, out reflect.Type, args []ArgSpec, m FieldMeta) {
	mustName(name)
	b.roots[op] = append(b.roots[op], &rootReg{name: name, out: out, args: args, meta: m})
}

// Resolver adds a field to the object (or interface) type of the Go struct src.
// It panics for a name that is not a valid GraphQL name.
func (b *Builder) Resolver(src reflect.Type, name string, out reflect.Type, args []ArgSpec, m FieldMeta) {
	mustName(name)
	b.resolvers = append(b.resolvers, &resolverReg{src: src, rootReg: rootReg{name: name, out: out, args: args, meta: m}})
}
