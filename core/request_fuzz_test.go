package core

import (
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
)

// urlencodedItems parses a urlencoded body delivered in the given chunks.
func urlencodedItems(chunks []string, li conninfo.FormLimits) ([]datastructures.FormItem, error) {
	readers := make([]io.Reader, len(chunks))
	for i, c := range chunks {
		readers[i] = strings.NewReader(c)
	}
	r := newTestRequest("POST", "/", "")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Body = io.NopCloser(io.MultiReader(readers...))
	r = r.withConn(&conninfo.Info{FormLimits: li})
	form, err := r.FormData()
	if err != nil {
		return nil, err
	}
	return form.Items(), nil
}

func TestURLEncodedChunking(t *testing.T) {
	t.Parallel()
	body := "a=1&&b=%E2%82%AC&flag&c=x=y&=v&d=+&"
	whole, err := urlencodedItems([]string{body}, conninfo.FormLimits{})
	if err != nil {
		t.Fatal(err)
	}
	want := []datastructures.FormItem{{Key: "a", Value: "1"}, {Key: "b", Value: "€"}, {Key: "flag"}, {Key: "c", Value: "x=y"}, {Key: "", Value: "v"}, {Key: "d", Value: " "}}
	if !reflect.DeepEqual(whole, want) {
		t.Fatalf("items = %+v", whole)
	}
	for i := 0; i <= len(body); i++ {
		got, err := urlencodedItems([]string{body[:i], body[i:]}, conninfo.FormLimits{})
		if err != nil || !reflect.DeepEqual(got, whole) {
			t.Errorf("split at %d: %+v, %v", i, got, err)
		}
	}
}
