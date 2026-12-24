// Command server-sent-events ports the FastAPI tutorial page "Server-Sent Events (SSE)"
// (docs/en/docs/tutorial/server-sent-events.md, docs_src/server_sent_events/tutorial00x.py).
//
// A handler that returns an iter.Seq (or an iter.Seq2 that yields an error, or a receive
// channel) with ResponseClass[EventSourceResponse]() streams text/event-stream: every item
// is one event, flushed as soon as it is yielded, and a ": ping" comment is sent after 15
// seconds without one. An item is the data of an event (validated against the item type and
// written as JSON), or a ServerSentEvent that sets the fields itself. SSE works with any
// HTTP method.
//
//	go run ./examples/server-sent-events
package main

import (
	"context"
	"iter"
	"slices"
	"strconv"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

func text(s string) *string { return &s }

// Item is the pydantic model
//
//	class Item(BaseModel):
//	    name: str
//	    description: str | None
//
//docs:start item
type Item struct {
	Name        string  `json:"name"`
	Description *string `json:"description" required:""`
}

//docs:end item

var items = []Item{
	{"Plumbus", text("A multi-purpose household device.")},
	{"Portal Gun", text("A portal opening device.")},
	{"Meeseeks Box", text("A box that summons a Meeseeks.")},
}

// tutorial001: four generators, annotated or not, async or not; each item becomes
// "data: {json}". Go has no async/sync split, so the pairs share a handler, and a
// generator without a return annotation is an iter.Seq[any], whose items are written the
// way Python's json.dumps writes them.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start sse-class
	sse := fastapi.ResponseClass[fastapi.EventSourceResponse]()
	//docs:end sse-class
	//docs:start typed
	typed := func(ctx context.Context, in struct{}) (iter.Seq[Item], error) {
		return slices.Values(items), nil
	}
	//docs:end typed
	//docs:start untyped
	untyped := func(ctx context.Context, in struct{}) (iter.Seq[any], error) {
		return func(yield func(any) bool) {
			for _, item := range items {
				if !yield(item) {
					return
				}
			}
		}, nil
	}
	//docs:end untyped
	//docs:start register
	fastapi.Get(app, "/items/stream", typed, fastapi.Name("sse_items"), sse)
	//docs:end register
	fastapi.Get(app, "/items/stream-no-async", typed, fastapi.Name("sse_items_no_async"), sse)
	//docs:start register-untyped
	fastapi.Get(app, "/items/stream-no-annotation", untyped, fastapi.Name("sse_items_no_annotation"), sse)
	//docs:end register-untyped
	fastapi.Get(app, "/items/stream-no-async-no-annotation", untyped, fastapi.Name("sse_items_no_async_no_annotation"), sse)
	return app
}

// pricedItem is the model of tutorial002 and tutorial004
//
//	class Item(BaseModel):
//	    name: str
//	    price: float
//
//docs:start priced-item
type pricedItem struct {
	Name  string  `json:"name"`
	Price float64 `json:"price"`
}

//docs:end priced-item

var pricedItems = []pricedItem{{"Plumbus", 32.99}, {"Portal Gun", 999.99}, {"Meeseeks Box", 49.99}}

func retry(n int) *int { return &n }

// tutorial002: ServerSentEvent sets the event name, the ID and the reconnection time, and
// a comment (ignored by EventSource clients) opens the stream.
func tutorial002() *fastapi.App {
	app := fastapi.New()
	//docs:start server-sent-event
	fastapi.Get(app, "/items/stream", func(ctx context.Context, in struct{}) (iter.Seq[fastapi.ServerSentEvent], error) {
		return func(yield func(fastapi.ServerSentEvent) bool) {
			if !yield(fastapi.ServerSentEvent{Comment: "stream of item updates"}) {
				return
			}
			for i, item := range pricedItems {
				if !yield(fastapi.ServerSentEvent{Data: item, Event: "item_update", ID: strconv.Itoa(i + 1), Retry: retry(5000)}) {
					return
				}
			}
		}, nil
	}, fastapi.Name("stream_items"), fastapi.ResponseClass[fastapi.EventSourceResponse]())
	//docs:end server-sent-event
	return app
}

// tutorial003: RawData is sent as it is, not JSON-encoded (Data would quote it).
func tutorial003() *fastapi.App {
	app := fastapi.New()
	//docs:start raw-data
	fastapi.Get(app, "/logs/stream", func(ctx context.Context, in struct{}) (iter.Seq[fastapi.ServerSentEvent], error) {
		logs := []string{
			"2025-01-01 INFO  Application started",
			"2025-01-01 DEBUG Connected to database",
			"2025-01-01 WARN  High memory usage detected",
		}
		return func(yield func(fastapi.ServerSentEvent) bool) {
			for _, line := range logs {
				if !yield(fastapi.ServerSentEvent{RawData: line}) {
					return
				}
			}
		}, nil
	}, fastapi.Name("stream_logs"), fastapi.ResponseClass[fastapi.EventSourceResponse]())
	//docs:end raw-data
	return app
}

// tutorial004: a client that reconnects sends the ID of the last event it got in the
// Last-Event-ID header (last_event_id: Annotated[int | None, Header()] = None); the
// handler resumes after it.
func tutorial004() *fastapi.App {
	app := fastapi.New()
	//docs:start last-event-id
	fastapi.Get(app, "/items/stream", func(ctx context.Context, in struct {
		LastEventID *int `header:"last-event-id"`
	}) (iter.Seq[fastapi.ServerSentEvent], error) {
		start := 0
		if in.LastEventID != nil {
			start = *in.LastEventID + 1
		}
		return func(yield func(fastapi.ServerSentEvent) bool) {
			for i, item := range pricedItems {
				if i < start {
					continue
				}
				if !yield(fastapi.ServerSentEvent{Data: item, ID: strconv.Itoa(i)}) {
					return
				}
			}
		}, nil
	}, fastapi.Name("stream_items"), fastapi.ResponseClass[fastapi.EventSourceResponse]())
	//docs:end last-event-id
	return app
}

// Prompt is the pydantic model
//
//	class Prompt(BaseModel):
//	    text: str
//
//docs:start prompt
type Prompt struct {
	Text string `json:"text"`
}

//docs:end prompt

// tutorial005: SSE over POST, for protocols such as MCP and chat completions.
func tutorial005() *fastapi.App {
	app := fastapi.New()
	//docs:start post
	fastapi.Post(app, "/chat/stream", func(ctx context.Context, in struct {
		Prompt Prompt `body:""`
	}) (iter.Seq[fastapi.ServerSentEvent], error) {
		return func(yield func(fastapi.ServerSentEvent) bool) {
			for _, word := range strings.Fields(in.Prompt.Text) {
				if !yield(fastapi.ServerSentEvent{Data: word, Event: "token"}) {
					return
				}
			}
			yield(fastapi.ServerSentEvent{RawData: "[DONE]", Event: "done"})
		}, nil
	}, fastapi.Name("stream_chat"), fastapi.ResponseClass[fastapi.EventSourceResponse]())
	//docs:end post
	return app
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "002": tutorial002, "003": tutorial003, "004": tutorial004, "005": tutorial005,
}

func main() {
	uvicorn.Main(tutorial002())
}
