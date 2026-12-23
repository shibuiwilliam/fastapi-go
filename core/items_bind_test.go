package core

import (
	"reflect"
	"testing"
)

// The items_ tags on the parameters of a request (P1-15): a repeated query
// parameter, a header list and a list in a JSON body.

type itemsBindIn struct {
	Ns   []int    `query:"n" items_ge:"1" items_le:"10"`
	Tags []string `query:"tag" items_enum:"a,b" max_length:"3" default:"[]"`
}

func TestItemsBindQuery(t *testing.T) {
	t.Parallel()
	in := btMust[itemsBindIn](t, btReq("GET", "/?n=1&n=10&tag=a&tag=b", ""))
	if !reflect.DeepEqual(in.Ns, []int{1, 10}) || !reflect.DeepEqual(in.Tags, []string{"a", "b"}) {
		t.Errorf("in = %+v", in)
	}
	_, errs, err := btBind[itemsBindIn](t, btReq("GET", "/?n=1&n=0&n=x&n=11&tag=c&tag=a", ""))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"greater_than_equal [query n 1]", "int_parsing [query n 2]", "less_than_equal [query n 3]",
		"literal_error [query tag 0]",
	}
	if got := btLocs(errs); !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
	if errs[0].Msg != "Input should be greater than or equal to 1" || errs[0].Input != "0" {
		t.Errorf("error = %+v", errs[0])
	}
	if errs[3].Msg != "Input should be 'a' or 'b'" {
		t.Errorf("literal error = %q", errs[3].Msg)
	}
}

type itemsBindBody struct {
	Scores map[string]int `json:"scores" items_gt:"0"`
	Names  []string       `json:"names" items_min_length:"2"`
}

type itemsBindBodyIn struct {
	Body itemsBindBody `body:"" `
}

func TestItemsBindBody(t *testing.T) {
	t.Parallel()
	_, errs, err := btBind[itemsBindBodyIn](t, btReq("POST", "/", `{"scores":{"a":1,"b":0},"names":["ab","c"]}`, "Content-Type", "application/json"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"greater_than [body scores b]", "string_too_short [body names 1]"}
	if got := btLocs(errs); !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}
