package responses

import (
	"strconv"
	"strings"
)

// SSEKeepAliveComment is the comment that a Server-Sent Events stream sends when it
// has been idle for 15 seconds, so that proxies and load balancers do not close the
// connection (FastAPI: fastapi.sse.KEEPALIVE_COMMENT).
const SSEKeepAliveComment = ": ping\n\n"

// SSEFields are the fields of one event with the data already serialized (the
// arguments of FastAPI's fastapi.sse.format_sse_event). A nil field is not sent; a
// non-nil one is sent even when it is empty.
type SSEFields struct {
	// Data is the data string: one data line per line of it.
	Data *string
	// Event is the event type name.
	Event *string
	// ID is the event ID.
	ID *string
	// Retry is the reconnection time in milliseconds.
	Retry *int
	// Comment is one or more comment lines.
	Comment *string
}

// FormatSSEEvent builds the wire format of one event (FastAPI:
// fastapi.sse.format_sse_event): the comment lines (": "), event, data lines
// ("data: " for each line of Data), id and retry, in that order, ending with a blank
// line. The result always ends with "\n\n" (an event without fields is "\n", as in
// FastAPI).
//
// A value is cut into lines at "\n", "\r\n" and "\r" only (not at U+2028, U+000B and
// the other separators that Python's str.splitlines knows), and a trailing line
// terminator makes an empty last line. Event and ID are written as they are: use
// ServerSentEvent.Validate, which the framework calls for the events it writes, to
// reject values that contain a line break.
func FormatSSEEvent(f SSEFields) []byte {
	n := 2
	for _, p := range []*string{f.Data, f.Event, f.ID, f.Comment} {
		if p != nil {
			n += len(*p) + 8
		}
	}
	b := make([]byte, 0, n+16)
	if f.Comment != nil {
		b = appendSSELines(b, ": ", *f.Comment)
	}
	if f.Event != nil {
		b = append(b, "event: "...)
		b = append(b, *f.Event...)
		b = append(b, '\n')
	}
	if f.Data != nil {
		b = appendSSELines(b, "data: ", *f.Data)
	}
	if f.ID != nil {
		b = append(b, "id: "...)
		b = append(b, *f.ID...)
		b = append(b, '\n')
	}
	if f.Retry != nil {
		b = append(b, "retry: "...)
		b = strconv.AppendInt(b, int64(*f.Retry), 10)
		b = append(b, '\n')
	}
	// Python joins the lines, with two empty ones at the end, by "\n": the last real
	// line is ended by one of the newlines and the other one ends the event. With no
	// line at all the result is a single "\n".
	return append(b, '\n')
}

// appendSSELines appends prefix and every line of value, each ended by "\n".
func appendSSELines(dst []byte, prefix, value string) []byte {
	for {
		i := strings.IndexAny(value, "\r\n")
		line, rest, last := value, "", true
		if i >= 0 {
			line, last = value[:i], false
			rest = value[i+1:]
			if value[i] == '\r' && strings.HasPrefix(rest, "\n") {
				rest = rest[1:]
			}
		}
		dst = append(dst, prefix...)
		dst = append(dst, line...)
		dst = append(dst, '\n')
		if last {
			return dst
		}
		value = rest
	}
}
