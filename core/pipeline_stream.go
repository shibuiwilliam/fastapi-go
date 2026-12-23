package core

import (
	"bytes"
	"context"
	"fmt"
	"iter"
	"math"
	"net/http"
	"reflect"
	"strings"
	"unicode/utf8"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/reflectx"
	"github.com/shibuiwilliam/fastapi-go/internal/streamstop"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// Handlers that return a stream (FastAPI: generator endpoints; the part of
// get_request_handler that builds a StreamingResponse for is_json_stream and for
// a generator with an explicit response class). docs/design/api.md §6:
//
//   - The result is an iter.Seq[T], an iter.Seq2[T, error] or a <-chan T.
//   - With no response class every item is written as one line of JSON Lines
//     (application/jsonl). An item of the declared type T is validated against it
//     and written compactly, as pydantic's dump_json does (FastAPI: stream_item_field);
//     an item of an interface type (iter.Seq[any], which stands for a generator
//     without a return annotation) goes through jsonable_encoder and is written the
//     way json.dumps writes it, with ", " and ": " separators and non-ASCII escaped.
//   - With ResponseClass[StreamingResponse]() the items are strings or []byte and
//     are sent as they are.
//   - The status and the headers of the injected *Response are applied; the
//     BackgroundTasks of the request run after the stream.
//
// The sequence is iterated in the producer goroutine of the StreamingResponse
// (core/responses/response_stream.go), which hands the chunks to the request's
// goroutine over a channel of capacity one: a slow client slows the producer. The
// producer is stopped, and awaited, when the client goes away.

// streamPlan is the compiled stream of a route.
type streamPlan struct {
	// chanOut: the result is a receive channel.
	chanOut bool
	// yield is the type of the yield function of an iterator function.
	yield reflect.Type
	// two: the iterator yields (item, error).
	two bool
	// model validates and serializes the items of a typed JSON Lines stream; nil
	// for the untyped stream and the raw stream.
	model *respModel
	// raw: the items are chunks (strings or []byte).
	raw bool
	// sse: Server-Sent Events (pipeline_sse.go).
	sse bool
	// mediaType is the media type of the response.
	mediaType string
}

const (
	// jsonlMediaType is the media type of a JSON Lines stream (FastAPI:
	// media_type="application/jsonl").
	jsonlMediaType = "application/jsonl"
	// nonFiniteHint is the text of the error that the jsonable encoder returns for a NaN
	// or an infinity; schema has no exported value for it.
	nonFiniteHint = "out of range float values are not JSON compliant"
)

// embedsStruct reports whether t is the struct target or embeds it, directly or
// through other embedded structs (FastAPI: lenient_issubclass).
func embedsStruct(t, target reflect.Type, seen map[reflect.Type]bool) bool {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == nil || seen[t] {
		return false
	}
	seen[t] = true
	if t == target {
		return true
	}
	if t.Kind() != reflect.Struct {
		return false
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.Anonymous && embedsStruct(f.Type, target, seen) {
			return true
		}
	}
	return false
}

// compileStream compiles the stream of a route whose result is an iter.Seq or a
// channel.
func (p *routePlan) compileStream() error {
	e := p.entry
	sp := &streamPlan{chanOut: e.out.isChan}
	if !sp.chanOut {
		sp.yield = e.out.typ.In(0)
		sp.two = sp.yield.NumIn() == 2
	}
	p.stream = sp
	switch p.rr.stream {
	case streamJSONL:
		sp.mediaType = jsonlMediaType
		if t := e.out.item; p.rr.streamItem != nil && !isEmptyInterface(t) {
			m, err := p.buildModel(t, e.out.rawItem, true)
			if err != nil {
				return fmt.Errorf("fastapi: %s: stream item %s: %w", p.label, reflectx.TypeString(t), err)
			}
			sp.model = m
		}
	case streamSSE:
		sp.sse = true
		sp.mediaType = sseMediaType
		// The items that are not a ServerSentEvent are validated against T like the
		// ones of a JSON Lines stream (FastAPI: stream_item_field; none when T is
		// ServerSentEvent, which rr.streamItem leaves unset).
		if t := e.out.item; p.rr.streamItem != nil && !isEmptyInterface(t) {
			m, err := p.buildModel(t, e.out.rawItem, true)
			if err != nil {
				return fmt.Errorf("fastapi: %s: stream item %s: %w", p.label, reflectx.TypeString(t), err)
			}
			sp.model = m
		}
	case streamRaw:
		if !p.class.streaming {
			return fmt.Errorf("fastapi: %s: a route that returns a stream can use the response class StreamingResponse or EventSourceResponse, not %s",
				p.label, p.class.name)
		}
		item := e.out.rawItem
		if !isChunkType(item) {
			return fmt.Errorf("fastapi: %s: a stream with the response class StreamingResponse must yield string or []byte, not %s",
				p.label, reflectx.TypeString(item))
		}
		sp.raw = true
		sp.mediaType = p.class.contentType
	default:
		return fmt.Errorf("fastapi: %s: internal error: the stream has no kind", p.label)
	}
	return nil
}

// isEmptyInterface reports whether t is any.
func isEmptyInterface(t reflect.Type) bool {
	return t.Kind() == reflect.Interface && t.NumMethod() == 0
}

// isChunkType reports whether t can be the item type of a raw stream: a string, a
// []byte, or any (checked for each item).
func isChunkType(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.String:
		return true
	case reflect.Slice:
		return t.Elem().Kind() == reflect.Uint8
	}
	return isEmptyInterface(t)
}

// respondStream writes the stream out as the response (FastAPI: the
// StreamingResponse of the generator branch).
func (p *routePlan) respondStream(w http.ResponseWriter, r *http.Request, out any, iv *injectValues) {
	sp := p.stream
	status := p.status
	var hdr http.Header
	if iv.response != nil {
		if iv.response.StatusCode != 0 {
			status = iv.response.StatusCode
		}
		hdr = iv.response.Headers
	}
	if sp.sse {
		hdr = sseHeaders(hdr)
	}
	// The producer gets a context of its own, which the response cancels when it stops
	// consuming (streamstop), so that a producer that waits for a channel returns. It is
	// not the context of the request: that one is not cancelled by the end of the
	// stream (writeFailed reads it to tell a disconnect from a failure).
	pctx, stop := context.WithCancel(r.Context())
	defer stop()
	r = r.WithContext(streamstop.With(r.Context(), stop))
	resp := &responses.StreamingResponse{
		StatusCode: status,
		MediaType:  sp.mediaType,
		Headers:    hdr,
	}
	if sp.sse {
		resp.Content = p.sseContent(pctx, out)
	} else {
		resp.Content = p.streamContent(pctx, out)
	}
	p.writeResponder(w, r, resp, iv)
}

// streamContent turns the result of the handler into the chunks of a StreamingResponse.
// The returned function runs in the producer goroutine.
func (p *routePlan) streamContent(ctx context.Context, out any) iter.Seq2[[]byte, error] {
	sp := p.stream
	return func(yield func([]byte, error) bool) {
		sp.each(ctx, out, func(item any, err error) bool {
			if err != nil {
				yield(nil, err)
				return false
			}
			var b []byte
			if sp.raw {
				b, err = p.rawChunk(item)
			} else {
				b, err = p.jsonlLine(item)
			}
			if err != nil {
				yield(nil, err)
				return false
			}
			return yield(b, nil)
		})
	}
}

// each calls fn for every item of the stream until it ends or fn returns false. An
// error that the iterator yields (iter.Seq2), and the cancellation of ctx while a
// channel is read, are passed to fn, which ends the stream by returning false.
func (s *streamPlan) each(ctx context.Context, out any, fn func(item any, err error) bool) {
	if out == nil {
		return
	}
	v := reflect.ValueOf(out)
	if v.IsNil() {
		return // a nil stream is an empty one
	}
	if s.chanOut {
		cases := []reflect.SelectCase{
			{Dir: reflect.SelectRecv, Chan: v},
			{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ctx.Done())},
		}
		for {
			chosen, item, ok := reflect.Select(cases)
			if chosen == 1 {
				fn(nil, ctx.Err())
				return
			}
			if !ok || !fn(item.Interface(), nil) {
				return
			}
		}
	}
	yes := []reflect.Value{reflect.ValueOf(true)}
	no := []reflect.Value{reflect.ValueOf(false)}
	stopped := false
	y := reflect.MakeFunc(s.yield, func(args []reflect.Value) []reflect.Value {
		if stopped {
			return no
		}
		var err error
		if len(args) == 2 && !args[1].IsNil() {
			err, _ = args[1].Interface().(error)
		}
		if !fn(args[0].Interface(), err) {
			stopped = true
			return no
		}
		return yes
	})
	v.Call([]reflect.Value{y})
}

// jsonlLine serializes one item as one line of JSON Lines. The result is owned by
// the caller.
func (p *routePlan) jsonlLine(item any) ([]byte, error) {
	bp := getBodyBuf()
	defer putBodyBuf(bp)
	b, err := p.appendItemJSON(*bp, item)
	if err != nil {
		return nil, err
	}
	b = append(b, '\n')
	*bp = b
	return bytes.Clone(b), nil
}

// appendItemJSON appends the JSON of an item of a stream (JSON Lines and Server-Sent
// Events share it; FastAPI: _serialize_data): validated against the item type and
// written compactly when there is one, otherwise through jsonable_encoder and written
// as json.dumps does.
func (p *routePlan) appendItemJSON(dst []byte, item any) ([]byte, error) {
	if m := p.stream.model; m != nil {
		// FastAPI: stream_item_field.validate, then serialize_json.
		v, err := p.valueWith(m, item)
		if err != nil {
			return dst, err
		}
		return schema.AppendJSON(dst, v, m.opts...)
	}
	return appendPyDumps(dst, item)
}

// appendPyDumps appends json.dumps(_normalize_non_finite_floats(jsonable_encoder(item))).
func appendPyDumps(dst []byte, item any) ([]byte, error) {
	bp := getBodyBuf()
	defer putBodyBuf(bp)
	b, err := schema.AppendJSONable(*bp, item)
	if err != nil {
		if !strings.Contains(err.Error(), nonFiniteHint) {
			return dst, err
		}
		if b, err = appendNonFinite((*bp)[:0], item); err != nil {
			return dst, err
		}
	}
	*bp = b
	return appendPyJSON(dst, b), nil
}

// rawChunk is a chunk of a stream with the response class StreamingResponse: a
// string or []byte, sent as it is.
func (p *routePlan) rawChunk(item any) ([]byte, error) {
	// The response owns a chunk once it is yielded, but the iterator may reuse its
	// buffer (a []byte it keeps filling), so a []byte is copied.
	switch v := item.(type) {
	case []byte:
		return bytes.Clone(v), nil
	case string:
		return []byte(v), nil
	}
	if item != nil {
		switch rv := reflect.ValueOf(item); {
		case rv.Kind() == reflect.String:
			return []byte(rv.String()), nil
		case rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8:
			return bytes.Clone(rv.Bytes()), nil
		}
	}
	return nil, fmt.Errorf("fastapi: %s: a stream with the response class StreamingResponse must yield string or []byte, not %s",
		p.label, reflectx.TypeString(reflect.TypeOf(item)))
}

// appendPyJSON appends the compact JSON document src the way Python's json.dumps
// writes it with its default arguments: ", " and ": " as separators and every
// non-ASCII character escaped as \uXXXX (ensure_ascii=True). src must be valid
// JSON as the encoders of the schema package write it (an escaped string is
// copied as it is).
func appendPyJSON(dst, src []byte) []byte {
	const hex = "0123456789abcdef"
	inString := false
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case inString && c == '\\':
			// An escape: the backslash and the next byte (a \uXXXX goes on as plain
			// ASCII).
			dst = append(dst, c)
			i++
			if i < len(src) {
				dst = append(dst, src[i])
				i++
			}
		case inString && c == '"':
			inString = false
			dst = append(dst, c)
			i++
		case inString && c == 0x7f:
			// Not in " ".."~": ensure_ascii escapes DEL, too.
			dst = append(dst, '\\', 'u', '0', '0', '7', 'f')
			i++
		case inString && c >= utf8.RuneSelf:
			r, size := utf8.DecodeRune(src[i:])
			i += size
			if r >= 0x10000 {
				r -= 0x10000
				hi, lo := 0xD800+(r>>10), 0xDC00+(r&0x3FF)
				dst = appendU(dst, hi, hex)
				dst = appendU(dst, lo, hex)
				continue
			}
			dst = appendU(dst, r, hex)
		case inString:
			dst = append(dst, c)
			i++
		case c == '"':
			inString = true
			dst = append(dst, c)
			i++
		case c == ',':
			dst = append(dst, ',', ' ')
			i++
		case c == ':':
			dst = append(dst, ':', ' ')
			i++
		default:
			dst = append(dst, c)
			i++
		}
	}
	return dst
}

func appendU(dst []byte, r rune, hex string) []byte {
	return append(dst, '\\', 'u', hex[r>>12&0xF], hex[r>>8&0xF], hex[r>>4&0xF], hex[r&0xF])
}

// appendNonFinite is the retry of AppendJSONable for an item that holds a NaN or an
// infinity. jsonable_encoder passes them through and _normalize_non_finite_floats turns
// them into null, but the encoder of the schema package reports them as an error (a
// JSONResponse could not render them), and it has no option to write null instead.
//
// First the non-finite floats that are reachable through maps, slices and pointers are
// replaced by nil and the item goes through the same encoder again, which keeps its
// jsonable_encoder semantics (a datetime outside a model is isoformat with +00:00, and
// so on). A non-finite float inside a struct cannot be replaced without copying the
// struct; there the pydantic writer, which writes null for them and is what
// jsonable_encoder uses for a model anyway, is used, and its output is read back and
// written again in the format of json.dumps (floats as repr writes them).
func appendNonFinite(dst []byte, item any) ([]byte, error) {
	if b, err := schema.AppendJSONable(dst, nullNonFinite(reflect.ValueOf(item))); err == nil {
		return b, nil
	} else if !strings.Contains(err.Error(), nonFiniteHint) {
		return dst, err
	}
	b, err := schema.AppendJSON(nil, item)
	if err != nil {
		return dst, err
	}
	tree, err := jsonx.ParseOrdered(b)
	if err != nil {
		return dst, err
	}
	return jsonx.AppendMarshal(dst, tree)
}

// nullNonFinite returns the value of v with every NaN and infinity that is reachable
// through interfaces, pointers, slices, arrays and maps with string keys replaced by
// nil. Values of any other kind are returned as they are.
func nullNonFinite(v reflect.Value) any {
	if !v.IsValid() {
		return nil
	}
	switch v.Kind() {
	case reflect.Float32, reflect.Float64:
		if f := v.Float(); math.IsNaN(f) || math.IsInf(f, 0) {
			return nil
		}
	case reflect.Interface, reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		if v.Kind() == reflect.Pointer && v.Elem().Kind() == reflect.Struct {
			return v.Interface()
		}
		return nullNonFinite(v.Elem())
	case reflect.Slice, reflect.Array:
		if v.Type().Elem().Kind() == reflect.Uint8 {
			break // bytes
		}
		out := make([]any, v.Len())
		for i := range out {
			out[i] = nullNonFinite(v.Index(i))
		}
		return out
	case reflect.Map:
		if v.Type().Key().Kind() != reflect.String || v.Type().Key().NumMethod() != 0 {
			break
		}
		out := make(map[string]any, v.Len())
		for it := v.MapRange(); it.Next(); {
			out[it.Key().String()] = nullNonFinite(it.Value())
		}
		return out
	}
	if !v.CanInterface() {
		return nil
	}
	return v.Interface()
}
