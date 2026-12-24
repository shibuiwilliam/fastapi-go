// Command stream-data ports the FastAPI tutorial page "Stream Data"
// (docs/en/docs/advanced/stream-data.md, docs_src/stream_data/tutorial001.py and
// tutorial002.py).
//
// A handler that returns an iter.Seq of strings or bytes is streamed untouched when
// its response class is StreamingResponse: each yielded value is one chunk. Go has no
// async/sync split, so the async and plain generators of the Python tutorial share a
// handler; a generator without an annotation is the same iter.Seq.
//
// tutorial002 streams an image with a custom response class, PNGStreamingResponse,
// whose media type is image/png. The image of the Python tutorial is a 29x29 PNG
// that is not copied here: the app takes the image as a parameter, and the golden test
// feeds it the bytes that FastAPI sent (see main_test.go); main uses a generated PNG.
//
//	go run ./examples/stream-data
package main

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"iter"
	"strings"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

const message = `
Rick: (stumbles in drunkenly, and turns on the lights) Morty! You gotta come on. You got--... you gotta come with me.
Morty: (rubs his eyes) What, Rick? What's going on?
Rick: I got a surprise for you, Morty.
Morty: It's the middle of the night. What are you talking about?
Rick: (spills alcohol on Morty's bed) Come on, I got a surprise for you. (drags Morty by the ankle) Come on, hurry up. (pulls Morty out of his bed and into the hall)
Morty: Ow! Ow! You're tugging me too hard!
Rick: We gotta go, gotta get outta here, come on. Got a surprise for you Morty.
`

// lines is message.splitlines(): the lines without their line breaks.
func lines() []string {
	s := strings.TrimSuffix(message, "\n")
	return strings.Split(s, "\n")
}

// tutorial001: eight generators, each yielding the lines of the story as strings
// or as bytes, with response_class=StreamingResponse.
func tutorial001() *fastapi.App {
	app := fastapi.New()
	//docs:start text-stream
	text := func(ctx context.Context, _ struct{}) (iter.Seq[string], error) {
		return func(yield func(string) bool) {
			for _, line := range lines() {
				if !yield(line) {
					return
				}
			}
		}, nil
	}
	//docs:end text-stream
	//docs:start bytes-stream
	data := func(ctx context.Context, _ struct{}) (iter.Seq[[]byte], error) {
		return func(yield func([]byte) bool) {
			for _, line := range lines() {
				if !yield([]byte(line)) {
					return
				}
			}
		}, nil
	}
	//docs:end bytes-stream

	//docs:start stream-class
	class := fastapi.ResponseClass[fastapi.StreamingResponse]()
	for _, name := range []string{"stream", "stream-no-async", "stream-no-annotation", "stream-no-async-no-annotation"} {
		fastapi.Get(app, "/story/"+name, text, fastapi.Name("stream_story"+strings.ReplaceAll(strings.TrimPrefix(name, "stream"), "-", "_")), class)
	}
	//docs:end stream-class
	for _, name := range []string{"stream-bytes", "stream-no-async-bytes", "stream-no-annotation-bytes", "stream-no-async-no-annotation-bytes"} {
		fastapi.Get(app, "/story/"+name, data, fastapi.Name("stream_story"+strings.ReplaceAll(strings.TrimPrefix(name, "stream"), "-", "_")), class)
	}
	return app
}

// PNGStreamingResponse is
//
//	class PNGStreamingResponse(StreamingResponse):
//	    media_type = "image/png"
//
//docs:start png-class
type PNGStreamingResponse struct{ fastapi.StreamingResponse }

// ResponseClass implements fastapi.ResponseClassType: the streaming rendering of
// StreamingResponse with the media type image/png.
func (PNGStreamingResponse) ResponseClass() fastapi.ResponseClassInfo {
	info := fastapi.StreamingResponse{}.ResponseClass()
	info.MediaType = "image/png"
	return info
}

//docs:end png-class

// newImageApp is tutorial002 for the image: the handlers yield its chunks (a
// BytesIO iterates by lines in Python; the chunk boundaries do not show in the body).
func newImageApp(data []byte) *fastapi.App {
	app := fastapi.New()
	//docs:start image-stream
	stream := func(ctx context.Context, _ struct{}) (iter.Seq[[]byte], error) {
		return func(yield func([]byte) bool) {
			for rest := data; len(rest) > 0; {
				n := min(len(rest), 1024)
				if !yield(rest[:n]) {
					return
				}
				rest = rest[n:]
			}
		}, nil
	}
	class := fastapi.ResponseClass[PNGStreamingResponse]()
	fastapi.Get(app, "/image/stream", stream, fastapi.Name("stream_image"), class)
	//docs:end image-stream
	fastapi.Get(app, "/image/stream-no-async", stream, fastapi.Name("stream_image_no_async"), class)
	fastapi.Get(app, "/image/stream-no-async-yield-from", stream, fastapi.Name("stream_image_no_async_yield_from"), class)
	fastapi.Get(app, "/image/stream-no-annotation", stream, fastapi.Name("stream_image_no_annotation"), class)
	fastapi.Get(app, "/image/stream-no-async-no-annotation", stream, fastapi.Name("stream_image_no_async_no_annotation"), class)
	return app
}

// generatedPNG is a small PNG for the main program.
func generatedPNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 29, 29))
	for y := range 29 {
		for x := range 29 {
			img.Set(x, y, color.RGBA{R: uint8(x * 8), G: uint8(y * 8), B: 128, A: 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func tutorial002() *fastapi.App { return newImageApp(generatedPNG()) }

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial002())
}
