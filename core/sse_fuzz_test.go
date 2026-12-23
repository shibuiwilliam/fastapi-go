package core

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// A small event-stream parser, written from the algorithm of the HTML standard (section 9.2,
// "Parsing an event stream"): lines end at CR, LF or CRLF, an empty line dispatches, a line
// that starts with ":" is a comment, "field: value" drops one space after the colon, and the
// fields are event, data, id and retry. It is the oracle of FuzzSSEEventParsesBack.
type sseParsed struct {
	events   []sseDispatched
	blank    int
	lastID   *string
	retry    *string
	complete bool // the input ended after a line terminator
}

type sseDispatched struct{ typ, data, id string }

func parseEventStream(in string) sseParsed {
	var p sseParsed
	var data strings.Builder
	var typ string
	var lastID string
	lines := splitEventStreamLines(in, &p.complete)
	for _, line := range lines {
		if line == "" {
			p.blank++
			if data.Len() == 0 {
				typ = ""
				continue
			}
			d := strings.TrimSuffix(data.String(), "\n")
			et := typ
			if et == "" {
				et = "message"
			}
			p.events = append(p.events, sseDispatched{et, d, lastID})
			data.Reset()
			typ = ""
			continue
		}
		if line[0] == ':' {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if found {
			value = strings.TrimPrefix(value, " ")
		}
		switch field {
		case "event":
			typ = value
		case "data":
			data.WriteString(value)
			data.WriteByte('\n')
		case "id":
			if !strings.Contains(value, "\x00") {
				lastID = value
				v := value
				p.lastID = &v
			}
		case "retry":
			digits := value != ""
			for _, c := range value {
				digits = digits && c >= '0' && c <= '9'
			}
			if digits {
				v := value
				p.retry = &v
			}
		}
	}
	return p
}

// splitEventStreamLines returns the complete lines of in (the last one is dropped when no
// terminator follows it, as the standard does for the end of the stream).
func splitEventStreamLines(in string, complete *bool) []string {
	var lines []string
	start := 0
	for i := 0; i < len(in); i++ {
		switch in[i] {
		case '\n':
			lines = append(lines, in[start:i])
			start = i + 1
		case '\r':
			lines = append(lines, in[start:i])
			if i+1 < len(in) && in[i+1] == '\n' {
				i++
			}
			start = i + 1
		}
	}
	*complete = start == len(in)
	return lines
}

// FuzzSSEEventParsesBack formats an event that passed Validate and reads the bytes back with
// the parser: exactly one event ends (one blank line, at the end), and it is dispatched if
// and only if it has data, with the event name, the ID and the data that were set, and with
// the retry; the comment never shows up as anything but a comment. A value with a line
// break cannot add a field or a second event.
func FuzzSSEEventParsesBack(f *testing.F) {
	f.Add("name", "7", "x\ny", "c\nevent: injected\ndata: injected", 1500, uint8(1))
	f.Add("e", "", "multi\r\nline\rraw\n", "\r\r", 0, uint8(2))
	f.Add("", "i d", "", "c1\r\nc2", -1, uint8(3))
	f.Add("a: b", " lead", " \v\f", ":x", 5, uint8(0))
	p := &routePlan{label: "GET /fuzz"}
	f.Fuzz(func(t *testing.T, event, id, payload, comment string, retry int, kind uint8) {
		ev := responses.ServerSentEvent{Event: event, ID: id, Comment: comment}
		if retry >= -1 {
			ev.Retry = &retry
		}
		wantData := ""
		switch kind % 4 {
		case 1:
			ev.Data = payload
		case 2:
			ev.RawData = payload
			wantData = strings.ReplaceAll(strings.ReplaceAll(payload, "\r\n", "\n"), "\r", "\n")
		case 3:
			ev.EmptyData = true
		}
		ev.ResetID = kind&4 != 0
		if err := ev.Validate(); err != nil {
			return
		}
		b, err := p.formatEvent(&ev)
		if err != nil {
			t.Fatalf("formatEvent(%+v): %v", ev, err)
		}
		got := parseEventStream(string(b))
		if !got.complete || got.blank != 1 || !strings.HasSuffix(string(b), "\n\n") && string(b) != "\n" {
			t.Fatalf("not exactly one event in %q: %+v", b, got)
		}
		hasData := ev.RawData != "" || ev.EmptyData || ev.HasData()
		if !hasData {
			if len(got.events) != 0 {
				t.Fatalf("an event without data was dispatched: %q -> %+v", b, got)
			}
		} else {
			if len(got.events) != 1 {
				t.Fatalf("%d events dispatched from %q (%+v)", len(got.events), b, ev)
			}
			d := got.events[0]
			wantType := "message"
			if ev.Event != "" {
				wantType = ev.Event
			}
			if d.typ != wantType {
				t.Fatalf("event type %q, want %q in %q", d.typ, wantType, b)
			}
			if kind%4 == 1 {
				var s string
				if err := json.Unmarshal([]byte(d.data), &s); err != nil || s != string([]rune(payload)) {
					t.Fatalf("data %q is not the JSON of %q (%v) in %q", d.data, payload, err, b)
				}
			} else if d.data != wantData {
				t.Fatalf("data %q, want %q in %q", d.data, wantData, b)
			}
			wantID := ""
			if ev.ID != "" {
				wantID = ev.ID
			}
			if d.id != wantID {
				t.Fatalf("last event ID at dispatch %q, want %q in %q", d.id, wantID, b)
			}
		}
		// The ID and the retry are observable whether or not the event is dispatched.
		if (ev.ID != "" || ev.ResetID) && (got.lastID == nil || *got.lastID != ev.ID) {
			t.Fatalf("id %v, want %q in %q", got.lastID, ev.ID, b)
		}
		if ev.ID == "" && !ev.ResetID && got.lastID != nil {
			t.Fatalf("an id appeared in %q: %q", b, *got.lastID)
		}
		if ev.Retry != nil && (got.retry == nil || *got.retry != strconv.Itoa(*ev.Retry)) {
			t.Fatalf("retry %v, want %d in %q", got.retry, *ev.Retry, b)
		}
		if ev.Retry == nil && got.retry != nil {
			t.Fatalf("a retry appeared in %q", b)
		}
	})
}

// ResetID sends an empty "id:" which the parser reads as the empty last event ID.
func TestSSEResetIDAndEmptyDataParseBack(t *testing.T) {
	t.Parallel()
	p := &routePlan{label: "GET /x"}
	b, err := p.formatEvent(&responses.ServerSentEvent{ResetID: true, EmptyData: true})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "data: \nid: \n\n" {
		t.Fatalf("%q", b)
	}
	got := parseEventStream(string(b))
	if len(got.events) != 1 || got.events[0].data != "" || got.lastID == nil || *got.lastID != "" {
		t.Fatalf("%+v", got)
	}
}
