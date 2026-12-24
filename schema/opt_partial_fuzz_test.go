package schema

import (
	"encoding/json"
	"slices"
	"testing"
)

// FuzzOptUnsetNull checks that the difference between an absent key, null and a
// value survives decoding, exclude_unset serialization and decoding again, for any
// JSON that the models accept.
func FuzzOptUnsetNull(f *testing.F) {
	for _, s := range []string{
		`{}`, `{"name":null}`, `{"name":"x","tax":null,"tags":[]}`, `{"price":1,"description":null}`,
		`{"id":1,"inner":{"a":null},"ptr":{"b":"x"},"list":[{},{"a":1}],"kids":[{"b":null}],"map":{"k":null,"j":2}}`,
		`{"id":1,"inner":null,"ptr":null,"list":null,"map":null}`, `{"inner":{"a":"x"}}`, `[]`, `null`,
	} {
		f.Add([]byte(s), false)
		f.Add([]byte(s), true)
	}
	items, err := NewTypeAdapter[pItem]()
	if err != nil {
		f.Fatal(err)
	}
	outers, err := NewTypeAdapter[pOuter]()
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, data []byte, outer bool) {
		var v any
		var set []string
		var doc map[string]json.RawMessage
		if json.Unmarshal(data, &doc) != nil {
			doc = nil
		}
		if outer {
			o, err := outers.ValidateJSON(data)
			if err != nil {
				return
			}
			v, set = o, FieldsSet(o)
		} else {
			it, err := items.ValidateJSON(data)
			if err != nil {
				return
			}
			v, set = it, FieldsSet(it)
		}
		// the set members are exactly the Opt keys of the document
		var want []string
		for _, name := range optNames(outer) {
			if _, ok := doc[name]; ok {
				want = append(want, name)
			}
		}
		if !slices.Equal(set, want) {
			t.Fatalf("FieldsSet = %v, want %v (input %s)", set, want, data)
		}
		first, err := DumpJSON(v, ExcludeUnset(true))
		if err != nil {
			t.Fatal(err)
		}
		var again any
		var second []byte
		if outer {
			o, err := outers.ValidateJSON(first)
			if err != nil {
				t.Fatalf("the dump %s does not validate: %v", first, err)
			}
			again = o
		} else {
			it, err := items.ValidateJSON(first)
			if err != nil {
				t.Fatalf("the dump %s does not validate: %v", first, err)
			}
			again = it
		}
		second, err = DumpJSON(again, ExcludeUnset(true))
		if err != nil {
			t.Fatal(err)
		}
		if string(first) != string(second) {
			t.Fatalf("not stable:\n%s\n%s", first, second)
		}
		if !slices.Equal(FieldsSet(again), set) {
			t.Fatalf("FieldsSet after a round trip = %v, want %v", FieldsSet(again), set)
		}
	})
}

func optNames(outer bool) []string {
	if outer {
		return []string{"inner", "ptr", "list", "map"}
	}
	return []string{"name", "description", "price", "tax", "tags"}
}
