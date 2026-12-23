package schema

import "testing"

// The ctx of an error is written in pydantic's declaration order (ErrorCtxKeys), which
// json.dumps keeps for a dict; a Go map would sort the keys.
func TestEncodeErrorDetailCtxOrder(t *testing.T) {
	t.Parallel()
	e := ErrorDetail{
		Type: "union_tag_invalid", Loc: Loc{"body"}, Msg: "m", Input: "x",
		Ctx: map[string]any{"discriminator": "'k'", "tag": "x", "expected_tags": "'a', 'b'"},
	}
	const want = `{"type":"union_tag_invalid","loc":["body"],"msg":"m","input":"x","ctx":{"discriminator":"'k'","tag":"x","expected_tags":"'a', 'b'"}}`
	if got := mustDumpJSONable(t, e); got != want {
		t.Errorf("jsonable:\n got %s\nwant %s", got, want)
	}
	if got := mustDump(t, []ErrorDetail{e}); got != "["+want+"]" {
		t.Errorf("dump: %s", got)
	}
	// Keys the catalog does not list follow, sorted; a type without ctx keys sorts all.
	e2 := ErrorDetail{Type: "too_short", Loc: Loc{"a"}, Msg: "m", Input: 1,
		Ctx: map[string]any{"z": 1, "actual_length": 0, "field_type": "List", "min_length": 1, "b": 2}}
	if got := mustDumpJSONable(t, e2); got != `{"type":"too_short","loc":["a"],"msg":"m","input":1,"ctx":{"field_type":"List","min_length":1,"actual_length":0,"b":2,"z":1}}` {
		t.Errorf("too_short: %s", got)
	}
	e3 := ErrorDetail{Type: "custom", Loc: Loc{"a"}, Msg: "m", Input: 1, Ctx: map[string]any{"b": 1, "a": 2}}
	if got := mustDumpJSONable(t, e3); got != `{"type":"custom","loc":["a"],"msg":"m","input":1,"ctx":{"a":2,"b":1}}` {
		t.Errorf("custom: %s", got)
	}
}
