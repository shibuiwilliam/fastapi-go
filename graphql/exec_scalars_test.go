package graphql

import (
	"context"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

type sSlug struct{ v string }

func (s sSlug) MarshalText() ([]byte, error)  { return []byte("slug-" + s.v), nil }
func (s *sSlug) UnmarshalText(b []byte) error { s.v = string(b); return nil }

// SBase is exported so that a pointer to it can be embedded.
type SBase struct {
	Tag string `json:"tag"`
}

// Every kind of output value is written the way the REST layer writes it (the schema
// encoder), and an enum is written by name.
func TestScalarKindsOutput(t *testing.T) {
	t.Parallel()
	type all struct {
		*SBase
		When    time.Time          `json:"when"`
		Day     schema.Date        `json:"day"`
		Color   tColor             `json:"color"`
		Slug    sSlug              `json:"slug"`
		Maybe   schema.Opt[string] `json:"maybe"`
		Absent  schema.Opt[string] `json:"absent"`
		Nothing struct{}           `json:"nothing"`
		Raw     map[string]int     `json:"raw"`
	}
	s := NewSchema()
	Query(s, "all", func(ctx context.Context, in struct{}) (all, error) {
		return all{
			When:  time.Date(2024, 2, 29, 12, 30, 0, 0, time.UTC),
			Day:   schema.Date{Year: 2024, Month: 2, Day: 29},
			Color: "GREEN", Slug: sSlug{"x"}, Maybe: schema.Some("m"),
			Raw: map[string]int{"b": 2, "a": 1},
		}, nil
	})
	Query(s, "badColor", func(ctx context.Context, in struct{}) (tColor, error) { return "PURPLE", nil })
	e := engineOf(t, s)
	checkCases(t, e, []execCase{
		{"kinds", `{ all { when day color slug maybe absent nothing raw } }`, "",
			`{"data":{"all":{"when":"2024-02-29T12:30:00Z","day":"2024-02-29","color":"GREEN","slug":"slug-x","maybe":"m","absent":null,"nothing":null,"raw":{"a":1,"b":2}}}}`},
		{"a nil embedded pointer leaves its fields out of the way", `{ all { when } }`, "", `{"data":{"all":{"when":"2024-02-29T12:30:00Z"}}}`},
		{"a value that is not in the enum", `{ badColor }`, "",
			`{"errors":[{"message":"Enum \"tColor\" cannot represent value: \"PURPLE\"","locations":[{"line":1,"column":3}],"path":["badColor"],"extensions":{"code":"INTERNAL_SERVER_ERROR"}}],"data":null}`},
	})
}

func TestLiteralOfTheWrongKindForACustomScalarIsAFieldError(t *testing.T) {
	t.Parallel()
	e := engineOf(t, variablesSchema())
	got := run(t, e, `{ when(at: 5) }`, "")
	want := `{"errors":[{"message":"Argument \"at\" has invalid value 5.","locations":[{"line":1,"column":3}],"path":["when"],"extensions":{"code":"BAD_USER_INPUT"}}],"data":null}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
