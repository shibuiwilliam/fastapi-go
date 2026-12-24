package graphql

import (
	"testing"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

func TestParseWSMessage(t *testing.T) {
	ok := func(t *testing.T, data string) wsClientMsg {
		t.Helper()
		m, v := parseWSMessage([]byte(data))
		if v != nil {
			t.Fatalf("%s: violation %+v", data, *v)
		}
		return m
	}
	m := ok(t, `{"type":"connection_init","payload":{"a":{"b":[1,"x",null]}}}`)
	if m.typ != msgConnectionInit || m.payload == nil {
		t.Errorf("%+v", m)
	}
	if got := plainObject(m.payload); got["a"].(map[string]any)["b"].([]any)[1] != "x" {
		t.Errorf("plain payload %v", got)
	}
	if m := ok(t, `{"type":"connection_init","payload":null}`); m.payload != nil {
		t.Errorf("a null payload is no payload")
	}
	if m := ok(t, `{"type":"ping"}`); m.typ != msgPing {
		t.Errorf("%+v", m)
	}
	m = ok(t, `{"id":"7","type":"subscribe","payload":{"query":"{ a }","operationName":"Q","variables":{"x":1},"extensions":{"e":true}}}`)
	if m.id != "7" || m.params.query != "{ a }" || m.params.operationName != "Q" || m.params.variables == nil || m.params.extensions == nil {
		t.Errorf("%+v", m)
	}
	// null variables, operationName and extensions are as good as absent.
	ok(t, `{"id":"7","type":"subscribe","payload":{"query":"{ a }","operationName":null,"variables":null,"extensions":null}}`)
	if m := ok(t, `{"id":"7","type":"complete"}`); m.id != "7" {
		t.Errorf("%+v", m)
	}
	// An unknown key is ignored.
	ok(t, `{"type":"pong","extra":1}`)

	for _, bad := range []string{``, `{`, `[]`, `1`, `"x"`, `{"type":1}`, `{"type":"nope"}`,
		`{"type":"subscribe"}`, `{"type":"subscribe","id":"1","payload":{"query":null}}`,
		`{"type":"complete","id":""}`, "\xff\xfe", `{"type":"ping","payload":[]}`} {
		if _, v := parseWSMessage([]byte(bad)); v == nil || v.code != closeBadRequest {
			t.Errorf("%q: violation %v, want 4400", bad, v)
		}
	}
}

func TestAppendServerMsg(t *testing.T) {
	for _, tc := range []struct {
		id, typ string
		payload []byte
		want    string
	}{
		{"", "connection_ack", nil, `{"type":"connection_ack"}`},
		{"", "connection_ack", []byte(`{"a":1}`), `{"type":"connection_ack","payload":{"a":1}}`},
		{"1", "next", []byte(`{"data":null}`), `{"id":"1","type":"next","payload":{"data":null}}`},
		{"a\"b", "complete", nil, `{"id":"a\"b","type":"complete"}`},
	} {
		if got := string(appendServerMsg(nil, tc.id, tc.typ, tc.payload)); got != tc.want {
			t.Errorf("got %s, want %s", got, tc.want)
		}
	}
}

func FuzzParseWSMessage(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `[]`, `null`, `{"type":"connection_init"}`, `{"type":"connection_init","payload":{"a":1}}`,
		`{"type":"ping","payload":{}}`, `{"type":"pong"}`, `{"id":"1","type":"complete"}`,
		`{"id":"1","type":"subscribe","payload":{"query":"{ a }"}}`,
		`{"id":"1","type":"subscribe","payload":{"query":"{ a }","variables":{"x":[1,{"y":null}]},"operationName":"A","extensions":{}}}`,
		`{"type":"next"}`, `{"type":"error","id":"1","payload":[]}`, `{"type":"\u0000"}`, `{"id":1,"type":"subscribe"}`,
		"{\"type\":\"ping\"}\xff", `{"type":"subscribe","id":"` + string(make([]byte, 300)) + `"}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		m, v := parseWSMessage(data)
		if v != nil {
			if v.code != closeBadRequest {
				t.Fatalf("code %d for %q", v.code, data)
			}
			if len(v.reason) > maxCloseReason || !utf8.ValidString(v.reason) || v.reason == "" {
				t.Fatalf("reason %q for %q", v.reason, data)
			}
			return
		}
		switch m.typ {
		case msgConnectionInit, msgPing, msgPong:
		case msgSubscribe:
			if m.id == "" || !m.params.hasQuery {
				t.Fatalf("a subscribe without id or query was accepted: %q", data)
			}
		case msgComplete:
			if m.id == "" {
				t.Fatalf("a complete without id was accepted: %q", data)
			}
		default:
			t.Fatalf("type %q accepted from %q", m.typ, data)
		}
		if m.payload != nil {
			// the plain conversion must not fail on anything the parser makes
			_ = plainObject(m.payload)
			if _, err := jsonx.Marshal(plainObject(m.payload)); err != nil {
				t.Fatalf("payload of %q: %v", data, err)
			}
		}
	})
}
