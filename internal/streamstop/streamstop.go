// Package streamstop lets the code that builds the content of a StreamingResponse
// learn that the response has stopped consuming it.
//
// The producer goroutine of a StreamingResponse is told to stop by the return value
// false of its yield. A producer that is blocked somewhere else (waiting for a
// channel, for example) never calls yield, and the response waits for the producer to
// return. The framework puts a stop function in the context of the request it writes
// the response for; the response calls it when it is done with the stream, for any
// reason, before it waits for the producer. The function cancels a context that the
// content watches.
package streamstop

import "context"

type key struct{}

// With returns a context that carries stop. The response class calls it, at most
// once per stream, when it stops consuming the content.
func With(ctx context.Context, stop func()) context.Context {
	return context.WithValue(ctx, key{}, stop)
}

// From returns the stop function of ctx, or nil.
func From(ctx context.Context) func() {
	stop, _ := ctx.Value(key{}).(func())
	return stop
}
