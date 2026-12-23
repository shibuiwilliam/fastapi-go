package core

import (
	"slices"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

type btHdrModel struct {
	XClientName string
	Version     string
	Token       string `json:"x-token"`
}

type btHdrIn struct {
	H btHdrModel `header:""`
}

// The input a header model's "missing" error echoes names the members that were
// found by the member name (x_client_name), not by the header name
// (x-client-name): FastAPI hands the model a dict keyed by the validation alias
// (dependencies/utils.py, _get_multidict_value callers). A name that was given
// explicitly with a hyphen is the alias, and stays. The extras keep the header
// names.
func TestBindHeaderModelMissingInputKeysAreMemberNames(t *testing.T) {
	t.Parallel()
	_, errs, _ := btBind[btHdrIn](t, btReq("GET", "/", "", "X-Client-Name", "curl", "Version", "1", "X-Token", "t", "X-Other", "o"))
	if len(errs) != 0 {
		t.Fatalf("errors = %+v", errs)
	}
	_, errs, _ = btBind[btHdrIn](t, btReq("GET", "/", "", "X-Client-Name", "curl", "X-Token", "t", "X-Other", "o"))
	if got, want := btLocs(errs), []string{"missing [header version]"}; !slices.Equal(got, want) {
		t.Fatalf("errors = %q, want %q", got, want)
	}
	obj, ok := errs[0].Input.(*jsonx.Object)
	if !ok {
		t.Fatalf("input is %T", errs[0].Input)
	}
	var keys []string
	for k := range obj.Keys() {
		keys = append(keys, k)
	}
	if want := []string{"x_client_name", "x-token"}; !slices.Equal(keys[:2], want) {
		t.Errorf("keys = %q, want a prefix %q", keys, want)
	}
	if v, ok := obj.Get("x-other"); !ok || v != "o" {
		t.Errorf("extra x-other = %v %v", v, ok)
	}
	if _, ok := obj.Get("x-client-name"); ok {
		t.Errorf("the header name is echoed: %v", keys)
	}
}
