package core

import (
	"reflect"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

// The value types of P1-22 as request parameters: a repeated query parameter that is a
// set, and a date, a time and an email in the query.

type typesBindIn struct {
	Tags  schema.Set[string] `query:"tag" default:"[]"`
	Day   schema.Date        `query:"day"`
	At    *schema.TimeOfDay  `query:"at"`
	Mail  schema.Email       `header:"x-mail"`
	Hooks *schema.HTTPURL    `query:"hook"`
}

func TestTypesBindQuery(t *testing.T) {
	t.Parallel()
	in := btMust[typesBindIn](t, btReq("GET", "/?tag=b&tag=a&tag=b&day=2020-02-29&at=10:20:30Z&hook=http://Example.com", "", "X-Mail", "Me@Example.COM"))
	if !reflect.DeepEqual(in.Tags, schema.NewSet("a", "b")) || in.Day != (schema.Date{Year: 2020, Month: 2, Day: 29}) ||
		in.At == nil || in.At.String() != "10:20:30Z" || in.Mail != "Me@example.com" || in.Hooks == nil || *in.Hooks != "http://example.com/" {
		t.Errorf("in = %+v", in)
	}
	in = btMust[typesBindIn](t, btReq("GET", "/?day=2020-02-29", "", "X-Mail", "a@example.com"))
	if len(in.Tags) != 0 || in.At != nil || in.Hooks != nil {
		t.Errorf("defaults: %+v", in)
	}
	_, errs, err := btBind[typesBindIn](t, btReq("GET", "/?day=2020-02-30&at=25:00&hook=ftp://x.org", "", "X-Mail", "nope"))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"date_from_datetime_parsing [query day]", "time_parsing [query at]", "url_scheme [query hook]", "value_error [header x-mail]"}
	if got := btLocs(errs); !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %q, want %q", got, want)
	}
}
