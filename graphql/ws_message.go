package graphql

import (
	"fmt"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
)

// The messages of graphql-transport-ws (docs/design/graphql.md 8.6.5), the protocol of
// the graphql-ws library: parsing of what a client sends and the encoding of what the
// server sends. The parsing is a pure function so that it can be fuzzed.

// The messages that a client sends.
const (
	msgConnectionInit = "connection_init"
	msgPing           = "ping"
	msgPong           = "pong"
	msgSubscribe      = "subscribe"
	msgComplete       = "complete"
)

// The messages that a server sends (a client that sends one of them is refused).
const (
	msgConnectionAck = "connection_ack"
	msgNext          = "next"
	msgError         = "error"
)

// The close codes of the protocol (graphql-ws: CloseCode).
const (
	closeBadRequest         = 4400
	closeUnauthorized       = 4401
	closeForbidden          = 4403
	closeSubprotocol        = 4406
	closeInitTimeout        = 4408
	closeSubscriberExists   = 4409
	closeTooManyInitialises = 4429
)

// wsViolation is a protocol violation: the connection is closed with the code.
type wsViolation struct {
	code   int
	reason string
}

// maxCloseReason is the most that a close frame can carry (RFC 6455 section 5.5).
const maxCloseReason = 123

// closeReasonOf cuts s to what a close frame can carry, at a character boundary.
func closeReasonOf(s string) string {
	if len(s) <= maxCloseReason {
		return s
	}
	n := maxCloseReason
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// wsClientMsg is a message of a client, validated.
type wsClientMsg struct {
	typ string
	id  string
	// payload is the "payload" of connection_init, ping and pong: an *jsonx.Object, or nil.
	payload *jsonx.Object
	// params are the operation of a subscribe.
	params gqlParams
}

const invalidMessage = "Invalid message received"

// parseWSMessage reads and validates one message of a client with the rules of graphql-ws
// (validateMessage): an object with a string "type"; for connection_init, ping and
// pong a "payload" that is an object or absent; for subscribe a non-empty string "id"
// and a "payload" object with a string "query" and, when present, an object
// "variables", a string "operationName" and an object "extensions"; for complete a
// non-empty string "id". A message of a type that only a server sends is refused with
// the wording of graphql-ws; anything else that is wrong is "Invalid message received".
func parseWSMessage(data []byte) (wsClientMsg, *wsViolation) {
	bad := &wsViolation{closeBadRequest, invalidMessage}
	v, err := jsonx.ParseOrdered(data)
	if err != nil {
		return wsClientMsg{}, bad
	}
	o, ok := v.(*jsonx.Object)
	if !ok {
		return wsClientMsg{}, bad
	}
	tv, _ := o.Get("type")
	typ, ok := tv.(string)
	if !ok || typ == "" {
		return wsClientMsg{}, bad
	}
	m := wsClientMsg{typ: typ}
	switch typ {
	case msgConnectionInit, msgPing, msgPong:
		pv, _ := o.Get("payload")
		switch p := pv.(type) {
		case nil:
		case *jsonx.Object:
			m.payload = p
		default:
			return wsClientMsg{}, bad
		}
	case msgSubscribe:
		id, ok := stringProp(o, "id")
		if !ok || id == "" {
			return wsClientMsg{}, bad
		}
		m.id = id
		pv, _ := o.Get("payload")
		po, ok := pv.(*jsonx.Object)
		if !ok {
			return wsClientMsg{}, bad
		}
		p, herr := paramsFromValue(po)
		if herr != nil || !p.hasQuery {
			return wsClientMsg{}, bad
		}
		m.params = p
	case msgComplete:
		id, ok := stringProp(o, "id")
		if !ok || id == "" {
			return wsClientMsg{}, bad
		}
		m.id = id
	case msgConnectionAck, msgNext, msgError:
		return wsClientMsg{}, &wsViolation{closeBadRequest, closeReasonOf(fmt.Sprintf("Unexpected message of type %s received", typ))}
	default:
		return wsClientMsg{}, bad
	}
	return m, nil
}

func stringProp(o *jsonx.Object, key string) (string, bool) {
	v, _ := o.Get(key)
	s, ok := v.(string)
	return s, ok
}

// plainValue converts what jsonx.ParseOrdered made to the plain values of encoding/json
// (maps and slices), the form that a Go callback expects.
func plainValue(v any) any {
	switch x := v.(type) {
	case *jsonx.Object:
		m := make(map[string]any, x.Len())
		for k, val := range x.All() {
			m[k] = plainValue(val)
		}
		return m
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = plainValue(e)
		}
		return out
	}
	return v
}

// plainObject is plainValue of an object (nil for no object).
func plainObject(o *jsonx.Object) map[string]any {
	if o == nil {
		return nil
	}
	return plainValue(o).(map[string]any)
}

// ---- what the server sends ------------------------------------------------------

// appendServerMsg appends {"id":..., "type":..., "payload":...}; id is omitted when
// empty and payload when nil.
func appendServerMsg(dst []byte, id, typ string, payload []byte) []byte {
	dst = append(dst, '{')
	if id != "" {
		dst = append(dst, `"id":`...)
		dst = jsonx.AppendString(dst, id)
		dst = append(dst, ',')
	}
	dst = append(dst, `"type":`...)
	dst = jsonx.AppendString(dst, typ)
	if payload != nil {
		dst = append(dst, `,"payload":`...)
		dst = append(dst, payload...)
	}
	return append(dst, '}')
}
