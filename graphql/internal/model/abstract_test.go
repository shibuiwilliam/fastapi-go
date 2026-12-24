package model

import (
	"reflect"
	"strings"
	"testing"
)

type tNode interface{ NodeID() string }

type tNodeFields struct {
	ID testID `json:"id"`
}

type tUser struct {
	tNodeFields
	Name string `json:"name"`
}

func (u tUser) NodeID() string { return string(u.ID) }

type tPost struct {
	tNodeFields
	Title string `json:"title"`
}

func (p tPost) NodeID() string { return string(p.ID) }

type tSearchResult interface{}

type tAd struct{ Text string }

func types(ts ...reflect.Type) []reflect.Type { return ts }

func TestUnionSDL(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Union(typeOf[tSearchResult](), TypeMeta{Description: "Anything searchable"}, types(typeOf[tUser](), typeOf[tPost](), typeOf[tAd]()))
	b.Root(OpQuery, "search", typeOf[[]tSearchResult](), []ArgSpec{{Name: "text", Type: typeOf[string]()}}, FieldMeta{})
	s := mustBuild(t, b)
	want := `type Query {
  search(text: String!): [tSearchResult]!
}

"""Anything searchable"""
union tSearchResult = tUser | tPost | tAd

type tUser {
  id: ID!
  name: String!
}

type tPost {
  id: ID!
  title: String!
}

type tAd {
  text: String!
}
`
	if s.SDL != want {
		t.Errorf("SDL mismatch\n--- got ---\n%s\n--- want ---\n%s", s.SDL, want)
	}
}

func TestInterfaceSDL(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Interface(typeOf[tNode](), typeOf[tNodeFields](), TypeMeta{Name: "Node", Description: "An object with an ID"}, types(typeOf[tUser](), typeOf[tPost]()))
	b.Root(OpQuery, "node", typeOf[*tNode](), []ArgSpec{{Name: "id", Type: typeOf[testID]()}}, FieldMeta{})
	b.Root(OpQuery, "users", typeOf[[]tUser](), nil, FieldMeta{})
	s := mustBuild(t, b)
	// tUser is reached through "users" and implements Node, so Node comes
	// first (interfaces before fields); tPost is a member only and comes last.
	want := `type Query {
  node(id: ID!): Node
  users: [tUser!]!
}

"""An object with an ID"""
interface Node {
  id: ID!
}

type tUser implements Node {
  id: ID!
  name: String!
}

type tPost implements Node {
  id: ID!
  title: String!
}
`
	if s.SDL != want {
		t.Errorf("SDL mismatch\n--- got ---\n%s\n--- want ---\n%s", s.SDL, want)
	}
}

func TestMembersOnlyComeLast(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Interface(typeOf[tNode](), typeOf[tNodeFields](), TypeMeta{Name: "Node"}, types(typeOf[tUser]()))
	b.Root(OpQuery, "node", typeOf[*tNode](), nil, FieldMeta{})
	b.Root(OpMutation, "ping", typeOf[bool](), nil, FieldMeta{})
	s := mustBuild(t, b)
	names := defNames(s)
	if got, want := strings.Join(names, " "), "Query Node Mutation tUser"; got != want {
		t.Errorf("order = %s, want %s\n%s", got, want, s.SDL)
	}
}

func TestInterfaceMemberMissingFieldIsReported(t *testing.T) {
	t.Parallel()
	b := NewBuilder(cfg())
	b.Interface(typeOf[tNode](), typeOf[tNodeFields](), TypeMeta{Name: "Node"}, types(typeOf[tAd]()))
	b.Root(OpQuery, "node", typeOf[*tNode](), nil, FieldMeta{})
	_, err := b.Build()
	if err == nil {
		t.Fatal("want a Build error: tAd does not have the field id")
	}
	if !strings.Contains(err.Error(), "tAd") {
		t.Errorf("error should name the type: %v", err)
	}
}

func TestAbstractRegistrationErrors(t *testing.T) {
	t.Parallel()
	type notStruct int
	tests := []struct {
		name  string
		build func(b *Builder)
		want  string
	}{
		{"member is not a struct", func(b *Builder) {
			b.Union(typeOf[tSearchResult](), TypeMeta{}, types(typeOf[notStruct]()))
			b.Root(OpQuery, "q", typeOf[tSearchResult](), nil, FieldMeta{})
		}, "must be a named struct"},
		{"member is a pointer", func(b *Builder) {
			b.Union(typeOf[tSearchResult](), TypeMeta{}, types(typeOf[*tUser]()))
			b.Root(OpQuery, "q", typeOf[tSearchResult](), nil, FieldMeta{})
		}, "must be a named struct"},
		{"not an interface", func(b *Builder) {
			b.Union(typeOf[tUser](), TypeMeta{}, types(typeOf[tPost]()))
			b.Root(OpQuery, "q", typeOf[int](), nil, FieldMeta{})
		}, "must be a Go interface"},
		{"union and interface", func(b *Builder) {
			b.Union(typeOf[tNode](), TypeMeta{}, types(typeOf[tUser]()))
			b.Interface(typeOf[tNode](), typeOf[tNodeFields](), TypeMeta{}, types(typeOf[tUser]()))
			b.Root(OpQuery, "q", typeOf[tNode](), nil, FieldMeta{})
		}, "both a union and an interface"},
		{"member does not implement the interface", func(b *Builder) {
			b.Union(typeOf[tNode](), TypeMeta{}, types(typeOf[tAd]()))
			b.Root(OpQuery, "q", typeOf[tNode](), nil, FieldMeta{})
		}, "does not implement"},
		{"fields struct is not a struct", func(b *Builder) {
			b.Interface(typeOf[tNode](), typeOf[int](), TypeMeta{}, types(typeOf[tUser]()))
			b.Root(OpQuery, "q", typeOf[tNode](), nil, FieldMeta{})
		}, "must be a struct"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			b := NewBuilder(cfg())
			tt.build(b)
			_, err := b.Build()
			if err == nil {
				t.Fatal("want a Build error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func defNames(s *Schema) []string {
	var out []string
	for _, d := range s.Defs {
		out = append(out, d.Name)
	}
	return out
}
