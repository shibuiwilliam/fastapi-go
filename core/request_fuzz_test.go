package core

import (
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

func parseURLEncoded(chunks [][]byte, li conninfo.FormLimits) ([]datastructures.FormItem, error) {
	p := urlencodedParser{limits: li.WithDefaults()}
	for _, c := range chunks {
		if err := p.write(c); err != nil {
			return nil, err
		}
	}
	if err := p.finish(); err != nil {
		return nil, err
	}
	return p.items, nil
}

func TestURLEncodedParserChunking(t *testing.T) {
	t.Parallel()
	body := []byte("a=1&&b=%E2%82%AC&flag&c=x=y&=v&d=+&")
	whole, err := parseURLEncoded([][]byte{body}, conninfo.FormLimits{})
	if err != nil {
		t.Fatal(err)
	}
	want := []datastructures.FormItem{{Key: "a", Value: "1"}, {Key: "b", Value: "€"}, {Key: "flag"}, {Key: "c", Value: "x=y"}, {Key: "", Value: "v"}, {Key: "d", Value: " "}}
	if !reflect.DeepEqual(whole, want) {
		t.Fatalf("items = %+v", whole)
	}
	for i := 0; i <= len(body); i++ {
		got, err := parseURLEncoded([][]byte{body[:i], body[i:]}, conninfo.FormLimits{})
		if err != nil || !reflect.DeepEqual(got, whole) {
			t.Errorf("split at %d: %+v, %v", i, got, err)
		}
	}
}

// FuzzURLEncodedParser checks that the incremental form parser gives the same
// result however the body is chunked, and never panics.
func FuzzURLEncodedParser(f *testing.F) {
	for _, s := range []string{
		"", "a=1&b=2", "a=1&&b", "&&&", "=", "a=%", "a=%E2%82", "a+b=c+d", "x=y=z", "é=1", "a=1&b=2&c=3&d=4",
		"flag", "=v&=w", "a=\xff\xfe",
	} {
		f.Add([]byte(s), 0, 3)
		f.Add([]byte(s), 2, 2)
	}
	f.Fuzz(func(t *testing.T, body []byte, cut, maxFields int) {
		if maxFields < 1 || maxFields > 50 {
			maxFields = 1000
		}
		li := conninfo.FormLimits{MaxFields: maxFields, MaxPartSize: 64}
		whole, errWhole := parseURLEncoded([][]byte{body}, li)
		if cut < 0 {
			cut = -cut
		}
		cut %= len(body) + 1
		split, errSplit := parseURLEncoded([][]byte{body[:cut], body[cut:]}, li)
		if (errWhole == nil) != (errSplit == nil) {
			t.Fatalf("chunking changed the error: %v vs %v", errWhole, errSplit)
		}
		if errWhole != nil {
			return
		}
		if !reflect.DeepEqual(whole, split) {
			t.Fatalf("chunking changed the result: %+v vs %+v", whole, split)
		}
		if len(whole) > maxFields {
			t.Fatalf("%d fields exceed the limit %d", len(whole), maxFields)
		}
	})
}
