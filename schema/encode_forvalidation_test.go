package schema

import (
	"testing"
	"time"
)

type fvInner struct {
	N int `json:"n,omitempty" ge:"0"`
}

type fvModel struct {
	Name   string    `json:"name" min_length:"1"`
	Qty    int       `json:"qty,omitempty" ge:"0"`
	Tags   []string  `json:"tags,omitempty"`
	When   time.Time `json:"when,omitzero"`
	Inner  fvInner   `json:"inner"`
	Maybe  Opt[int]  `json:"maybe,omitempty"`
	Opaque *int      `json:"opaque,omitempty"`
}

func TestForValidationWritesOmittedMembers(t *testing.T) {
	t.Parallel()
	v := fvModel{Name: "a"}
	plain, err := DumpJSON(v)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != `{"name":"a","inner":{},"maybe":null}` {
		t.Fatalf("plain = %s", plain)
	}
	got, err := DumpJSON(v, ForValidation())
	if err != nil {
		t.Fatal(err)
	}
	// Every member but the unset Opt is written; it reads back as unset.
	const want = `{"name":"a","qty":0,"tags":[],"when":"0001-01-01T00:00:00Z","inner":{"n":0},"opaque":null}`
	if string(got) != want {
		t.Fatalf("for validation = %s\nwant           %s", got, want)
	}
	// Independent of the filters: they still apply.
	got, err = DumpJSON(v, ForValidation(), Exclude("when", "inner"), ExcludeNone(true))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != `{"name":"a","qty":0,"tags":[]}` {
		t.Fatalf("with filters = %s", got)
	}
	// As part of a DumpSettings.
	s := NewDumpSettings(ForValidation())
	got, err = DumpJSON(v, s)
	if err != nil || string(got) != want {
		t.Fatalf("settings = %s %v", got, err)
	}
	// A set Opt is written.
	v.Maybe = Some(3)
	got, _ = DumpJSON(v, ForValidation())
	if want := `"maybe":3`; !contains(string(got), want) {
		t.Fatalf("set Opt missing: %s", got)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
