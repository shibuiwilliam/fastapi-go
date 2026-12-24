package model

import (
	"testing"
)

// Expected values: Strawberry's to_camel_case (the same code was run in Python).
func TestToCamel(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"item_id":    "itemId",
		"my_URL":     "myUrl",
		"fullName":   "fullName",
		"_private":   "Private",
		"a__b":       "a_B",
		"trailing_":  "trailing_",
		"__dunder":   "_Dunder",
		"x_1_y":      "x1Y",
		"ÉCOLE_nom":  "ÉCOLENom",
		"a_b_c":      "aBC",
		"":           "",
		"ID":         "ID",
		"user_ID_v2": "userIdV2",
	}
	for in, want := range tests {
		if got := ToCamel(in); got != want {
			t.Errorf("ToCamel(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidName(t *testing.T) {
	t.Parallel()
	for _, ok := range []string{"a", "_a", "Item", "item2", "A_b_9"} {
		if !ValidName(ok) {
			t.Errorf("ValidName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "1a", "a-b", "a b", "__x", "é", "a.b", "a!"} {
		if ValidName(bad) {
			t.Errorf("ValidName(%q) = true", bad)
		}
	}
}

type Page[T any] struct{ Items []T }
type Pair[A, B any] struct {
	First  A
	Second B
}
type Edge[T any] struct{ Node T }
type Thing struct{}

type testID string

func TestDefNameGenerics(t *testing.T) {
	t.Parallel()
	idType := typeOf[testID]()
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"plain", defName(typeOf[Thing](), idType), "Thing"},
		{"named arg", defName(typeOf[Page[Thing]](), idType), "ThingPage"},
		{"list arg", defName(typeOf[Page[[]Thing]](), idType), "ThingListPage"},
		{"pointer arg", defName(typeOf[Page[*Thing]](), idType), "ThingOptionalPage"},
		{"pointer list arg", defName(typeOf[Page[[]*Thing]](), idType), "ThingOptionalListPage"},
		{"int arg", defName(typeOf[Edge[int]](), idType), "IntEdge"},
		{"string arg", defName(typeOf[Edge[string]](), idType), "StringEdge"},
		{"float arg", defName(typeOf[Edge[float64]](), idType), "FloatEdge"},
		{"bool arg", defName(typeOf[Edge[bool]](), idType), "BooleanEdge"},
		{"two args", defName(typeOf[Pair[int, Thing]](), idType), "IntThingPair"},
		{"nested generic arg", defName(typeOf[Page[Edge[Thing]]](), idType), "ThingEdgePage"},
		{"map arg", defName(typeOf[Edge[map[string]int]](), idType), "JSONEdge"},
		{"any arg", defName(typeOf[Edge[any]](), idType), "JSONEdge"},
		{"id arg", defName(typeOf[Edge[testID]](), idType), "IDEdge"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}
