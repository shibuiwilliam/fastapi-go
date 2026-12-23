package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// The tags: role is required, name and limit are optional, limit has a default
// and a range.
func TestListUsersTags(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	// a pointer becomes null in the JSON; the default limit is 10, so all three users come back
	c.Get("/users/?role=admin").AssertStatus(200).AssertJSON(`[
		{"id": 1, "name": "Ada", "nickname": null},
		{"id": 2, "name": "Grace", "nickname": null},
		{"id": 3, "name": "Linus", "nickname": null}]`)
	c.Get("/users/?role=member&limit=1&name=Ad").AssertStatus(200).AssertJSON(`[{"id": 1, "name": "Ada", "nickname": null}]`)

	// role is required
	c.Get("/users/").AssertStatus(422).AssertJSON(`{"detail":[{"type":"missing","loc":["query","role"],"msg":"Field required","input":null}]}`)
	// enum, min_length and the range are checked, and every error is reported
	r := c.Get("/users/?role=root&name=A&limit=0").AssertStatus(422)
	var body struct {
		Detail []struct {
			Type string   `json:"type"`
			Loc  []string `json:"loc"`
		} `json:"detail"`
	}
	r.JSON(&body)
	var got []string
	for _, d := range body.Detail {
		got = append(got, d.Type+" "+strings.Join(d.Loc, "."))
	}
	want := []string{"literal_error query.role", "string_too_short query.name", "greater_than_equal query.limit"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("errors = %v, want %v", got, want)
	}
	c.Get("/users/?role=admin&limit=101").AssertStatus(422)
}

// A pointer is "string | None" in the OpenAPI document, and the field is not required.
func TestOpenAPIShowsThePointerAsNullable(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Required   []string                  `json:"required"`
				Properties map[string]map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	c.Get("/openapi.json").AssertStatus(200).JSON(&doc)
	user := doc.Components.Schemas["User"]
	if !reflect.DeepEqual(user.Required, []string{"id", "name"}) {
		t.Errorf("User.required = %v", user.Required)
	}
	anyOf, _ := user.Properties["nickname"]["anyOf"].([]any)
	if len(anyOf) != 2 {
		t.Errorf("User.nickname = %v, want anyOf string and null", user.Properties["nickname"])
	}
}

// Opt tells the three states apart.
func TestOptStates(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp())
	for body, want := range map[string]string{
		`{}`:                  `{"nickname":"unchanged"}`,
		`{"nickname": null}`:  `{"nickname":"cleared"}`,
		`{"nickname": "Gra"}`: `{"nickname":"changed to \"Gra\""}`,
		`{"nickname": ""}`:    `{"nickname":"changed to \"\""}`,
	} {
		c.Patch("/users/1", fastapitest.Body([]byte(body), "application/json")).AssertStatus(200).AssertText(want)
	}
	c.Patch("/users/1", fastapitest.JSON(map[string]any{"nickname": 5})).AssertStatus(422)
}

// firstN works for every item type.
func TestFirstN(t *testing.T) {
	t.Parallel()
	if got := firstN([]int{1, 2, 3}, 2); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Errorf("firstN ints = %v", got)
	}
	if got := firstN([]string{"a"}, 5); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("firstN strings = %v", got)
	}
	if got := firstN([]Item(nil), 0); len(got) != 0 {
		t.Errorf("firstN nil = %v", got)
	}
	c := fastapitest.New(t, newApp())
	c.Get("/items/?limit=1").AssertStatus(200).AssertJSON(`[{"id": 1, "title": "Keyboard"}]`)
	c.Get("/items/").AssertStatus(200).AssertJSON(`[{"id": 1, "title": "Keyboard"}, {"id": 2, "title": "Mouse"}]`)
}
