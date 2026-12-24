package params

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// SkipArgs (docs/design/graphql.md §8.5.2): the path, query and body parameters of an
// input struct are arguments that the caller binds (a GraphQL resolver's arguments), so
// the binder leaves them alone and does not report them as missing. Header and cookie
// parameters and the injected values are still bound.

type skipIn struct {
	ID     int    `path:"id"`
	Q      int    `query:"q" ge:"1"`
	Body   skipBd `json:"body" body:""`
	Token  string `header:"x-token"`
	Cookie string `cookie:"sid"`
}

type skipBd struct {
	N int `json:"n"`
}

type skipHeaderReq struct{ fakeRequest }

func (f skipHeaderReq) Headers() datastructures.Headers {
	return datastructures.HeadersFromRequest("", f.r.Header, nil)
}

func (f skipHeaderReq) CookieMap() map[string]string {
	m := map[string]string{}
	for _, c := range f.r.Cookies() {
		m[c.Name] = c.Value
	}
	return m
}

func skipRequest(header http.Header) skipHeaderReq {
	r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"n":1}`))
	for k, v := range header {
		r.Header[k] = v
	}
	return skipHeaderReq{fakeRequest{r}}
}

func TestSkipArgsLeavesPathQueryAndBodyToTheCaller(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[skipIn]())
	if err != nil {
		t.Fatal(err)
	}
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	req := skipRequest(http.Header{"X-Token": {"abc"}, "Cookie": {"sid=s1"}})

	// Without SkipArgs the missing path and query parameters are reported.
	res := BindInputWith(req, dep, nil, BindOptions{})
	if len(res.Errs) == 0 {
		t.Fatal("without SkipArgs the path and query parameters must be reported")
	}

	// With SkipArgs only header and cookie are bound, and nothing is reported.
	res = BindInputWith(req, dep, nil, BindOptions{SkipArgs: true})
	if len(res.Errs) != 0 {
		b, _ := json.Marshal(res.Errs)
		t.Fatalf("SkipArgs reported %s", b)
	}
	in := res.In.Interface().(skipIn)
	if in.Token != "abc" || in.Cookie != "s1" {
		t.Errorf("header and cookie must still be bound: %+v", in)
	}
	if in.ID != 0 || in.Q != 0 || in.Body != (skipBd{}) {
		t.Errorf("arguments must be left to the caller: %+v", in)
	}
}

func TestSkipArgsStillReportsHeaderErrors(t *testing.T) {
	t.Parallel()
	dep, err := DependantOf(reflect.TypeFor[skipIn]())
	if err != nil {
		t.Fatal(err)
	}
	if err := dep.Prepare(); err != nil {
		t.Fatal(err)
	}
	res := BindInputWith(skipRequest(nil), dep, nil, BindOptions{SkipArgs: true})
	if len(res.Errs) != 2 {
		t.Fatalf("want a missing header and a missing cookie, got %+v", res.Errs)
	}
	for i, want := range []string{"header", "cookie"} {
		if got := res.Errs[i].Loc[0]; got != want {
			t.Errorf("error %d loc[0] = %v, want %s", i, got, want)
		}
	}
}
