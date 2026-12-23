package responses

import (
	"strings"
	"testing"
)

func sp(s string) *string { return &s }
func ip(n int) *int       { return &n }

// The cases of FastAPI's tests/test_sse.py for format_sse_event (and the example of
// docs/reference/fastapi-core.md §6, verified against fastapi 0.168.4).
func TestFormatSSEEvent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   SSEFields
		want string
	}{
		{"data newline", SSEFields{Data: sp("Hello\n")}, "data: Hello\ndata: \n\n"},
		{"data two newlines", SSEFields{Data: sp("Hello\n\n")}, "data: Hello\ndata: \ndata: \n\n"},
		{"data only newline", SSEFields{Data: sp("\n")}, "data: \ndata: \n\n"},
		{"crlf", SSEFields{Data: sp("Hello\r\nWorld")}, "data: Hello\ndata: World\n\n"},
		{"cr", SSEFields{Data: sp("Hello\rWorld")}, "data: Hello\ndata: World\n\n"},
		{"line separator is not a line break", SSEFields{Data: sp("A B")}, "data: A B\n\n"},
		{"vertical tab is not a line break", SSEFields{Data: sp("A\vB")}, "data: A\x0bB\n\n"},
		{"empty data", SSEFields{Data: sp("")}, "data: \n\n"},
		{"comment newline", SSEFields{Comment: sp("hi\n")}, ": hi\n: \n\n"},
		{"all fields", SSEFields{Comment: sp("c\nd"), Event: sp("e"), Data: sp(`"hi"`), ID: sp("1"), Retry: ip(5)},
			": c\n: d\nevent: e\ndata: \"hi\"\nid: 1\nretry: 5\n\n"},
		{"json data", SSEFields{Data: sp(`{"x":1}`)}, "data: {\"x\":1}\n\n"},
		{"retry zero", SSEFields{Retry: ip(0)}, "retry: 0\n\n"},
		{"empty id is sent", SSEFields{ID: sp("")}, "id: \n\n"},
		{"nothing", SSEFields{}, "\n"},
	} {
		if got := string(FormatSSEEvent(tc.in)); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestServerSentEventValidate(t *testing.T) {
	t.Parallel()
	neg := -1
	for _, tc := range []struct {
		name string
		ev   ServerSentEvent
		want string // "" = valid
	}{
		{"valid", ServerSentEvent{Data: "x", Event: "e", ID: "1", Retry: ip(0), Comment: "a\nb"}, ""},
		{"event lf", ServerSentEvent{Event: "a\nb"}, "SSE 'event' must be a single line"},
		{"event cr", ServerSentEvent{Event: "a\rb"}, "SSE 'event' must be a single line"},
		{"event crlf", ServerSentEvent{Event: "a\r\nb"}, "SSE 'event' must be a single line"},
		{"id lf", ServerSentEvent{ID: "a\nb"}, "SSE 'id' must be a single line"},
		{"id cr", ServerSentEvent{ID: "a\rb"}, "SSE 'id' must be a single line"},
		{"id nul", ServerSentEvent{ID: "a\x00b"}, "SSE 'id' must not contain null characters"},
		{"negative retry", ServerSentEvent{Retry: &neg}, "SSE 'retry' must be greater than or equal to 0"},
		{"data and raw", ServerSentEvent{Data: "a", RawData: "b"}, "cannot set both 'data' and 'raw_data'"},
		{"data zero value and raw", ServerSentEvent{Data: 0, RawData: "b"}, "cannot set both 'data' and 'raw_data'"},
		{"nil data and raw", ServerSentEvent{Data: (*int)(nil), RawData: "b"}, ""},
		{"nil map data and raw", ServerSentEvent{Data: map[string]int(nil), RawData: "b"}, ""},
		{"empty list and raw", ServerSentEvent{Data: []int{}, RawData: "b"}, "cannot set both 'data' and 'raw_data'"},
		{"reset id", ServerSentEvent{ResetID: true, Data: "x"}, ""},
		{"reset id with an id", ServerSentEvent{ResetID: true, ID: "1"}, "cannot set both 'ID' and 'ResetID'"},
		{"empty data", ServerSentEvent{EmptyData: true, ID: "1"}, ""},
		{"empty data with data", ServerSentEvent{EmptyData: true, Data: "x"}, "'EmptyData'"},
		{"empty data with zero data", ServerSentEvent{EmptyData: true, Data: 0}, "'EmptyData'"},
		{"empty data with raw data", ServerSentEvent{EmptyData: true, RawData: "x"}, "'EmptyData'"},
		{"empty data with a nil slice", ServerSentEvent{EmptyData: true, Data: []string(nil)}, ""},
		{"other separators are allowed", ServerSentEvent{Event: "a\vb\fc\u0085d\u2028e\u2029f", ID: "\u2028"}, ""},
	} {
		err := tc.ev.Validate()
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: %v, want %q", tc.name, err, tc.want)
		}
	}
}

// The invariant of the wire format: whatever the data and comment are, no line break
// stays inside a field, so a value cannot add a field of its own: every line of the output
// is empty or starts with the name of one of the fields, and the event ends with a blank
// line.
func FuzzFormatSSEEvent(f *testing.F) {
	f.Add("a\nevent: x", "c\r\nid: 1", "e", "1", 5, true)
	f.Add("\r", "\r\r", "", "", 0, false)
	f.Add(" ", "\x00", "ev", "i", -3, true)
	f.Fuzz(func(t *testing.T, data, comment, event, id string, retry int, useRetry bool) {
		in := SSEFields{Data: &data, Comment: &comment}
		if !strings.ContainsAny(event, "\r\n") {
			in.Event = &event
		}
		if !strings.ContainsAny(id, "\r\n") {
			in.ID = &id
		}
		if useRetry {
			in.Retry = &retry
		}
		out := string(FormatSSEEvent(in))
		if !strings.HasSuffix(out, "\n\n") {
			t.Fatalf("not terminated by a blank line: %q", out)
		}
		if strings.Contains(out, "\r") {
			t.Fatalf("a carriage return is left in %q", out)
		}
		lines := strings.Split(strings.TrimSuffix(out, "\n\n"), "\n")
		for _, l := range lines {
			if l == "" && len(lines) == 1 {
				continue // an event without a field is a single blank line
			}
			known := false
			for _, prefix := range []string{"data: ", ": ", "event: ", "id: ", "retry: "} {
				known = known || strings.HasPrefix(l, prefix)
			}
			if !known {
				t.Fatalf("line %q of %q starts with no field", l, out)
			}
		}
		// The number of data lines is the number of lines of the data.
		if n, want := strings.Count(out, "\ndata: ")+btoi(strings.HasPrefix(out, "data: ")), countLines(data); n < want {
			t.Fatalf("%d data lines, want at least %d in %q", n, want, out)
		}
	})
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func countLines(s string) int {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	return strings.Count(s, "\n") + 1
}

// Data is "not set" for the values that stand for None; an empty list is data.
func TestServerSentEventHasData(t *testing.T) {
	t.Parallel()
	var np *struct{}
	for _, tc := range []struct {
		data any
		want bool
	}{
		{nil, false}, {np, false}, {map[string]int(nil), false}, {[]int(nil), false}, {any(nil), false},
		{[]int{}, true}, {map[string]int{}, true}, {"", true}, {0, true}, {false, true}, {&struct{}{}, true}, {struct{}{}, true},
	} {
		if got := (&ServerSentEvent{Data: tc.data}).HasData(); got != tc.want {
			t.Errorf("HasData(%#v) = %v, want %v", tc.data, got, tc.want)
		}
	}
}
