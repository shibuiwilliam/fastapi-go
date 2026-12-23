package core

import (
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/conninfo"
	"github.com/shibuiwilliam/fastapi-go/internal/params"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

type fuzzModel struct {
	_    struct{} `extra:"forbid"`
	A    int      `json:"a" ge:"0"`
	Tags []string `json:"tags"`
	Opt  *float64 `json:"opt"`
}

type fuzzQuery struct {
	ID   int         `path:"id"`
	M    fuzzModel   `query:""`
	Q    []int       `query:"q" max_length:"5"`
	H    []string    `header:"x-h"`
	C    *int        `cookie:"c" ge:"1"`
	HM   fuzzHeaders `header:""`
	Done bool        `query:"done" default:"false"`
}

type fuzzHeaders struct {
	XA  *string `json:"x-a"`
	XB  []int   `json:"x-b"`
	XCD bool
}

type fuzzBody struct {
	Item benchBody `body:"item"`
	N    int       `body:"n" default:"1"`
}

type fuzzForm struct {
	A  int      `form:"a"`
	Ls []string `form:"ls"`
	M  fuzzModel
	F  []byte `file:"f" optional:""`
}

type fuzzFormModel struct {
	M  fuzzModel `form:""`
	Fb []byte    `file:"fb,optional"`
}

// FuzzBindInput feeds arbitrary query strings, header and cookie values and
// bodies to the binder: it must not panic, and every error it reports has a type
// of the catalog and a location that starts with a source.
func FuzzBindInput(f *testing.F) {
	f.Add("a=1&tags=x&q=1&q=2&done=true", "v", "c=5", `{"item":{"name":"a","price":1},"n":2}`, "application/json")
	f.Add("a=-1&other=1&q=x", "", "c=0; z=1", `{`, "application/json")
	f.Add("%zz=1&q=%", "\xff", ";;;=", "a=1&ls=2&ls=3", "application/x-www-form-urlencoded")
	f.Add("", "", "", "", "")
	f.Add("a=1", "x", "c=1", `[1,2,3]`, "application/vnd.api+json")
	f.Add("a=1", "x", "c=1", "--B\r\n\r\n--B--\r\n", "multipart/form-data; boundary=B")
	deps := map[string]*params.Dependant{}
	for _, t := range []any{fuzzQuery{}, fuzzBody{}, fuzzForm{}, fuzzFormModel{}} {
		d, err := params.DependantOf(reflect.TypeOf(t))
		if err != nil {
			f.Fatal(err)
		}
		if err := d.Prepare(); err != nil {
			f.Fatal(err)
		}
		deps[reflect.TypeOf(t).Name()] = d
	}
	f.Fuzz(func(t *testing.T, query, header, cookie, body, ct string) {
		for _, d := range deps {
			r := httptest.NewRequest("POST", "/", strings.NewReader(body))
			r.URL.RawQuery = query
			if ct != "" {
				r.Header.Set("Content-Type", ct)
			}
			r.Header.Add("X-H", header)
			r.Header.Add("X-A", header)
			r.Header.Add("X-B", header)
			r.Header.Add("Cookie", cookie)
			req := NewRequest(r).withConn(&conninfo.Info{PathParams: map[string]string{"id": header}})
			for _, lenient := range []bool{false, true} {
				res, err := params.BindInput(req, d, params.BindOptions{LenientContentType: lenient})
				if err != nil {
					continue
				}
				for _, e := range res.Errs {
					if e.Type == "" || e.Msg == "" || len(e.Loc) == 0 {
						t.Fatalf("incomplete error %+v", e)
					}
					switch e.Loc[0] {
					case "path", "query", "header", "cookie", "body":
					default:
						t.Fatalf("location %v does not start with a source", e.Loc)
					}
				}
				_ = schema.NewValidationError(res.Errs...).Error()
			}
		}
	})
}
