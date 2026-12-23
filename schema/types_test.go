package schema

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

func TestSetBasics(t *testing.T) {
	t.Parallel()
	s := NewSet(3, 1, 2, 1)
	if len(s) != 3 || !s.Has(2) || s.Has(5) {
		t.Fatalf("set = %v", s)
	}
	s.Add(5)
	if !s.Has(5) {
		t.Error("Add")
	}
	// a Set is a type of its own, not a map[T]struct{}
	if !isSetType(reflect.TypeFor[Set[string]]()) || isSetType(reflect.TypeFor[map[string]struct{}]()) {
		t.Error("isSetType")
	}
	ct, err := Compile(reflect.TypeFor[Set[Date]]())
	if err != nil || ct.Kind != KindSet || ct.Elem.Kind != KindDate {
		t.Fatalf("Compile(Set[Date]) = %v, %v", ct, err)
	}
}

// A set of items that have no natural order is written in the order of their JSON.
func TestSetWriteOrder(t *testing.T) {
	t.Parallel()
	got, err := AppendJSON(nil, NewSet(Date{2021, 1, 1}, Date{2020, 12, 31}, Date{2020, 1, 2}))
	if err != nil || string(got) != `["2020-01-02","2020-12-31","2021-01-01"]` {
		t.Errorf("AppendJSON = %s, %v", got, err)
	}
	got, err = AppendJSON(nil, NewSet(10, 9, -1, 100))
	if err != nil || string(got) != `[-1,9,10,100]` {
		t.Errorf("AppendJSON = %s, %v", got, err)
	}
	got, err = AppendJSON(nil, NewSet(2.5, 1.5, -3.25))
	if err != nil || string(got) != `[-3.25,1.5,2.5]` {
		t.Errorf("AppendJSON = %s, %v", got, err)
	}
	if got, err = AppendJSON(nil, Set[string](nil)); err != nil || string(got) != `[]` {
		t.Errorf("a nil set = %s, %v", got, err)
	}
}

func TestSetErrors(t *testing.T) {
	t.Parallel()
	type S struct {
		Tags Set[string] `json:"tags" max_length:"2"`
	}
	ct, err := Compile(reflect.TypeFor[S]())
	if err != nil {
		t.Fatal(err)
	}
	d, err := ct.Decoder()
	if err != nil {
		t.Fatal(err)
	}
	run := func(text string) (S, []ErrorDetail) {
		in, _ := jsonx.ParseOrdered([]byte(text))
		var s S
		return s, d.Decode(reflect.ValueOf(&s).Elem(), in, nil)
	}
	if s, errs := run(`{"tags":["a","b","a","b"]}`); errs != nil || len(s.Tags) != 2 {
		t.Errorf("duplicates do not count: %v, %v", s.Tags, errs)
	}
	_, errs := run(`{"tags":"abc"}`)
	if len(errs) != 1 || errs[0].Type != "set_type" || errs[0].Msg != "Input should be a valid set" {
		t.Errorf("errs = %+v", errs)
	}
	_, errs = run(`{"tags":["a","b","c"]}`)
	if len(errs) != 1 || errs[0].Type != "too_long" || errs[0].Msg != "Set should have at most 2 items after validation, not more" {
		t.Errorf("errs = %+v", errs)
	}
}

func TestDateAndTimeOfDay(t *testing.T) {
	t.Parallel()
	d, err := ParseDate("2020-02-29")
	if err != nil || d != (Date{2020, time.February, 29}) || d.String() != "2020-02-29" {
		t.Errorf("ParseDate = %v, %v", d, err)
	}
	if _, err := ParseDate("2020-02-30"); err == nil || !strings.Contains(err.Error(), "day value is outside expected range") {
		t.Errorf("ParseDate(2020-02-30) = %v", err)
	}
	if got := DateOf(time.Date(2021, 3, 4, 23, 59, 0, 0, time.UTC)); got != (Date{2021, 3, 4}) {
		t.Errorf("DateOf = %v", got)
	}
	if got := (Date{2021, 3, 4}).Time(nil); !got.Equal(time.Date(2021, 3, 4, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("Time = %v", got)
	}
	if (Date{2020, 1, 1}).Compare(Date{2020, 1, 2}) != -1 || (Date{2021, 1, 1}).Compare(Date{2020, 12, 31}) != 1 || (Date{}).Compare(Date{}) != 0 {
		t.Error("Compare")
	}
	tm, err := ParseTimeOfDay("10:20:30.5+01:00")
	if err != nil || tm != (TimeOfDay{10, 20, 30, 500000, true, 3600}) || tm.String() != "10:20:30.500000+01:00" {
		t.Errorf("ParseTimeOfDay = %+v, %v", tm, err)
	}
	// they travel as text through encoding/json
	b, err := json.Marshal(map[string]any{"d": Date{2020, 1, 2}, "t": TimeOfDay{Hour: 1, HasOffset: true}})
	if err != nil || string(b) != `{"d":"2020-01-02","t":"01:00:00Z"}` {
		t.Errorf("json.Marshal = %s, %v", b, err)
	}
	var back struct {
		D Date      `json:"d"`
		T TimeOfDay `json:"t"`
	}
	if err := json.Unmarshal(b, &back); err != nil || back.D != (Date{2020, 1, 2}) || back.T != (TimeOfDay{Hour: 1, HasOffset: true}) {
		t.Errorf("json.Unmarshal = %+v, %v", back, err)
	}
}

func TestDateConstraintTagsAreRejected(t *testing.T) {
	t.Parallel()
	for _, tag := range []string{`gt:"1"`, `min_length:"1"`, `pattern:"x"`} {
		typ := reflect.StructOf([]reflect.StructField{{Name: "D", Type: reflect.TypeFor[Date](), Tag: reflect.StructTag(`json:"d" ` + tag)}})
		if _, err := Compile(typ); err == nil {
			t.Errorf("a %s tag on a Date compiled", tag)
		}
	}
}

// FuzzDateTime runs arbitrary text through the date and time types: a value that was
// accepted is written in a form that reads back as the same value, and the answer is
// the same twice.
func FuzzDateTime(f *testing.F) {
	for _, s := range []string{`"2020-01-01"`, `"10:20:30"`, `"10:20:30.5Z"`, "1577836800", "3600.5", `"2020-01-01T00:00:00"`, "null", "86400",
		`"10:20:30+01:00"`, `"2020-02-30"`, "-1", "1e11", `"24:00:00"`, "true", `"1577836800"`} {
		f.Add(s)
	}
	dn, err := Compile(reflect.TypeFor[Date]())
	if err != nil {
		f.Fatal(err)
	}
	tn, err := Compile(reflect.TypeFor[TimeOfDay]())
	if err != nil {
		f.Fatal(err)
	}
	dd, _ := dn.Decoder()
	td, _ := tn.Decoder()
	f.Fuzz(func(t *testing.T, text string) {
		in, err := jsonx.ParseOrdered([]byte(text))
		if err != nil {
			return
		}
		for _, c := range []struct {
			node *Type
			dec  *Decoder
		}{{dn, dd}, {tn, td}} {
			dst := reflect.New(c.node.GoType).Elem()
			errs := c.dec.Decode(dst, in, nil)
			for _, e := range errs {
				if lookupError(e.Type) == nil {
					t.Fatalf("unknown error type %q", e.Type)
				}
			}
			if errs != nil {
				continue
			}
			written, err := AppendJSON(nil, dst.Interface())
			if err != nil {
				t.Fatal(err)
			}
			back, _ := jsonx.ParseOrdered(written)
			again := reflect.New(c.node.GoType).Elem()
			if errs := c.dec.Decode(again, back, nil); errs != nil || again.Interface() != dst.Interface() {
				t.Fatalf("%s: %v written as %s reads back as %v, %v", text, dst.Interface(), written, again.Interface(), errs)
			}
		}
	})
}

func TestEmailAndURLTypes(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"A@Example.COM": "A@example.com", "Name <a@example.com>": "a@example.com", "a+b@Sub.Example.org": "a+b@sub.example.org",
		"Postmaster@example.com": "postmaster@example.com", "a@xn--bcher-kva.example": "a@bücher.example",
	} {
		got, err := ParseEmail(in)
		if err != nil || string(got) != want {
			t.Errorf("ParseEmail(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	_, err := ParseEmail("a@b")
	if err == nil || err.Error() != "value is not a valid email address: The part after the @-sign is not valid. It should have a period." {
		t.Errorf("ParseEmail(a@b) = %v", err)
	}
	for in, want := range map[string]string{
		"http://Example.com": "http://example.com/", "https://example.com:443/a/../b": "https://example.com/b",
		"http://host/a b?q=a b#f f": "http://host/a%20b?q=a%20b#f%20f", "http://é.com": "http://xn--9ca.com/",
	} {
		got, err := ParseHTTPURL(in)
		if err != nil || string(got) != want {
			t.Errorf("ParseHTTPURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := ParseHTTPURL("ftp://example.com"); err == nil || err.Error() != "URL scheme should be 'http' or 'https'" {
		t.Errorf("ftp: %v", err)
	}
	if _, err := ParseHTTPURL("http://example.com/" + strings.Repeat("a", 2065)); err == nil || !strings.Contains(err.Error(), "URL should have at most 2083 characters") {
		t.Errorf("too long: %v", err)
	}
	if u, err := ParseAnyURL("redis://h:6379/0"); err != nil || u.URL() == nil || u.URL().Port() != "6379" {
		t.Errorf("ParseAnyURL = %v, %v", u, err)
	}
	// a max_length tag does not apply to the new types: a URL type has its own limit
	typ := reflect.StructOf([]reflect.StructField{{Name: "U", Type: reflect.TypeFor[HTTPURL](), Tag: `json:"u" max_length:"10"`}})
	if _, err := Compile(typ); err == nil {
		t.Error("max_length on an HTTPURL compiled")
	}
}

// FuzzEmailURL runs arbitrary text through the email and URL parsers: no panic, and a
// text that was accepted is stable (parsing the normalized form gives the same).
func FuzzEmailURL(f *testing.F) {
	for _, s := range []string{"a@example.com", "Name <a@b.co>", `"a"@b.co`, "a@[1.2.3.4]", "http://a.co/", "x://@", "http://[::1]:80/", "http://0x7f.1",
		"mailto:a@b.c", "a@é.com", "http://é.com/a b?c#d", "http:\\\\a\\b", "file:///x", "a@xn--a-ecp.ru", "", "<", ">", "@", "http://"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if e, err := ParseEmail(s); err == nil {
			if again, err := ParseEmail(string(e)); err != nil || again != e {
				t.Fatalf("email %q -> %q -> %q, %v", s, e, again, err)
			}
		}
		if u, err := ParseAnyURL(s); err == nil {
			if again, err := ParseAnyURL(string(u)); err != nil || again != u {
				t.Fatalf("url %q -> %q -> %q, %v", s, u, again, err)
			}
		}
		if u, err := ParseHTTPURL(s); err == nil {
			if again, err := ParseHTTPURL(string(u)); err != nil || again != u {
				t.Fatalf("http url %q -> %q -> %q, %v", s, u, again, err)
			}
		}
	})
}
