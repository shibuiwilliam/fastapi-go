package params

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// fakeRequest is a Request that serves a query string and headers only.
type fakeRequest struct{ r *http.Request }

func newFakeRequest(query string) fakeRequest {
	return fakeRequest{httptest.NewRequest(http.MethodGet, "/?"+query, nil)}
}

func (f fakeRequest) HTTPRequest() *http.Request { return f.r }
func (f fakeRequest) Headers() datastructures.Headers {
	return datastructures.NewHeaders()
}
func (f fakeRequest) QueryParams() datastructures.QueryParams {
	return datastructures.ParseQueryParams(f.r.URL.RawQuery)
}
func (f fakeRequest) CookieMap() map[string]string { return nil }
func (f fakeRequest) FormData() (*datastructures.FormData, error) {
	return nil, nil
}
func (f fakeRequest) BodyBytes() ([]byte, error) { return nil, nil }

type (
	bindUnionScalar struct {
		V schema.Union2[int, string] `query:"v"`
	}
	bindUnionList struct {
		V schema.Union2[[]int, int] `query:"v"`
	}
	bindUnionFloat struct {
		V schema.Union2[int, float64] `query:"v"`
	}
)

func bindUnion(t *testing.T, typ reflect.Type, query string) BindResult {
	t.Helper()
	dep, err := DependantOf(typ)
	if err != nil {
		t.Fatal(err)
	}
	res, err := BindInput(newFakeRequest(query), dep, BindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// TestBindUnionQuery pins what FastAPI answers for a union query parameter
// (docs/design/union.md A.4: ?v=1 on Union[int, str] is the str "1").
func TestBindUnionQuery(t *testing.T) {
	t.Parallel()
	res := bindUnion(t, reflect.TypeFor[bindUnionScalar](), "v=1")
	if len(res.Errs) != 0 {
		t.Fatalf("errors: %v", res.Errs)
	}
	if s, ok := res.In.Interface().(bindUnionScalar).V.Get2(); !ok || s != "1" {
		t.Errorf("v=1 gave %#v, want the str member", res.In.Interface().(bindUnionScalar).V.Value())
	}

	res = bindUnion(t, reflect.TypeFor[bindUnionList](), "v=1&v=2")
	if len(res.Errs) != 0 {
		t.Fatalf("errors: %v", res.Errs)
	}
	if l, ok := res.In.Interface().(bindUnionList).V.Get1(); !ok || !reflect.DeepEqual(l, []int{1, 2}) {
		t.Errorf("v=1&v=2 gave %#v", res.In.Interface().(bindUnionList).V.Value())
	}

	// both members' errors, labelled, as FastAPI reports them
	res = bindUnion(t, reflect.TypeFor[bindUnionList](), "v=x")
	got, _ := json.Marshal(res.Errs)
	want := `[{"type":"int_parsing","loc":["query","v","list[int]",0],"msg":"Input should be a valid integer, unable to parse string as an integer","input":"x"},` +
		`{"type":"int_type","loc":["query","v","int"],"msg":"Input should be a valid integer","input":["x"]}]`
	if string(got) != want {
		t.Errorf("errors\n got: %s\nwant: %s", got, want)
	}

	res = bindUnion(t, reflect.TypeFor[bindUnionFloat](), "v=abc")
	if len(res.Errs) != 2 || res.Errs[0].Loc[2] != "int" || res.Errs[1].Loc[2] != "float" {
		t.Errorf("scalar union errors = %+v", res.Errs)
	}
}
