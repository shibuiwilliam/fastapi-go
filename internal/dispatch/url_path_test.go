package dispatch

import (
	"errors"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/internal/routing"
)

func TestURLPathForRoutes(t *testing.T) {
	t.Parallel()
	d, err := New([]Item{
		{Kind: KindRoute, Name: "item", Pattern: mustCompile(t, "/items/{id:int}"), Handler: text("")},
		{Kind: KindWebSocket, Name: "sock", Pattern: mustCompile(t, "/ws/{room}"), Handler: text("")},
		{Kind: KindRoute, Pattern: mustCompile(t, "/unnamed"), Handler: text("")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	p, err := d.URLPathFor("item", map[string]any{"id": 5})
	if err != nil || p.Path != "/items/5" || p.Protocol != "http" {
		t.Errorf("item = %+v, %v", p, err)
	}
	p, err = d.URLPathFor("sock", map[string]any{"room": "a"})
	if err != nil || p.Path != "/ws/a" || p.Protocol != "websocket" {
		t.Errorf("sock = %+v, %v", p, err)
	}
	// Wrong parameters: no match; a bad value: the error of the convertor.
	var nm *routing.NoMatchFound
	if _, err = d.URLPathFor("item", map[string]any{}); !errors.As(err, &nm) || nm.Name != "item" {
		t.Errorf("missing param: %v", err)
	}
	var pe *routing.ParamError
	if _, err = d.URLPathFor("item", map[string]any{"id": "x"}); !errors.As(err, &pe) {
		t.Errorf("bad value: %v", err)
	}
	if _, err = d.URLPathFor("", nil); !errors.As(err, &nm) {
		t.Errorf("empty name: %v", err)
	}
	if _, err = d.URLPathFor("nope", map[string]any{"b": 1, "a": 2}); !errors.As(err, &nm) || len(nm.Params) != 2 || nm.Params[0] != "a" {
		t.Errorf("unknown name: %v (params must be sorted)", err)
	}
}

func TestURLPathForMountAndHost(t *testing.T) {
	t.Parallel()
	childD, err := New([]Item{{Kind: KindRoute, Name: "leaf", Pattern: mustCompile(t, "/leaf/{n}"), Handler: text("")}}, true)
	if err != nil {
		t.Fatal(err)
	}
	d, err := New([]Item{
		{Kind: KindMount, Name: "sub", Pattern: mustMount(t, "/sub/{v}"), Handler: text(""), Child: childD.URLPathFor},
		{Kind: KindMount, Pattern: mustMount(t, "/anon"), Handler: text(""), Child: childD.URLPathFor},
		{Kind: KindHost, Name: "h", Pattern: mustCompile(t, "{x}.example.org"), Handler: text(""), Child: childD.URLPathFor},
		{Kind: KindMount, Name: "nochild", Pattern: mustMount(t, "/nc"), Handler: text("")},
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	type tc = struct {
		name   string
		params map[string]any
		want   datastructures.URLPath
		fail   bool
	}
	for _, c := range []tc{
		{"sub:leaf", map[string]any{"v": "a", "n": "1"}, datastructures.NewURLPath("/sub/a/leaf/1", "http", ""), false},
		{"leaf", map[string]any{"n": "1"}, datastructures.NewURLPath("/anon/leaf/1", "http", ""), false},
		{"sub", map[string]any{"v": "a", "path": "/x/y"}, datastructures.NewURLPath("/sub/a/x/y", "", ""), false},
		{"h:leaf", map[string]any{"x": "api", "n": "2"}, datastructures.NewURLPath("/leaf/2", "http", "api.example.org"), false},
		{"h", map[string]any{"x": "api", "path": "/p"}, datastructures.NewURLPath("/p", "", "api.example.org"), false},
		{"nochild:leaf", map[string]any{"n": "1"}, datastructures.URLPath{}, true},
		{"sub:leaf", map[string]any{"v": "a"}, datastructures.URLPath{}, true},
	} {
		got, err := d.URLPathFor(c.name, c.params)
		if c.fail {
			var nm *routing.NoMatchFound
			if !errors.As(err, &nm) {
				t.Errorf("%s: err = %v, want NoMatchFound", c.name, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: %+v, %v; want %+v", c.name, got, err, c.want)
		}
	}
}

func TestNoMatchSortsParams(t *testing.T) {
	t.Parallel()
	err := NoMatch("x", map[string]any{"b": 1, "a": 2})
	var nm *routing.NoMatchFound
	if !errors.As(err, &nm) || nm.Name != "x" || len(nm.Params) != 2 || nm.Params[0] != "a" || nm.Params[1] != "b" {
		t.Fatalf("NoMatch = %#v", err)
	}
}
