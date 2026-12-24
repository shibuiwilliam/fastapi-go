// Command json-base64-bytes ports the FastAPI advanced page "JSON with Bytes as
// Base64" (docs/en/docs/advanced/json-base64-bytes.md,
// docs_src/json_base64_bytes/tutorial001.py).
//
// JSON cannot hold raw bytes, so a model that has a bytes member can say, in its
// config, that the member is a base64 string in the JSON: val_json_bytes="base64"
// for the input, ser_json_bytes="base64" for the output. In Go the config is the
// tags of the blank member (docs/design/api.md 4.3):
//
//	_ struct{} `val_json_bytes:"base64" ser_json_bytes:"base64"`
//
// The base64 is the URL-safe alphabet with padding when written; when read, both
// alphabets are accepted and the padding is optional, as in pydantic-core. A text
// that is not base64 is a 422 with the type bytes_invalid_encoding. The schema of
// the member is {"type": "string", "contentEncoding": "base64",
// "contentMediaType": "application/octet-stream"}.
//
//	go run ./examples/json-base64-bytes --port 8000
package main

import (
	"context"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// DataInput is
//
//	class DataInput(BaseModel):
//	    description: str
//	    data: bytes
//
//	    model_config = {"val_json_bytes": "base64"}
//
//docs:start data-input
type DataInput struct {
	_           struct{} `val_json_bytes:"base64"`
	Description string   `json:"description"`
	Data        []byte   `json:"data"`
}

//docs:end data-input

// DataOutput is the same model with model_config = {"ser_json_bytes": "base64"}.
//
//docs:start data-output
type DataOutput struct {
	_           struct{} `ser_json_bytes:"base64"`
	Description string   `json:"description"`
	Data        []byte   `json:"data"`
}

//docs:end data-output

// DataInputOutput has both val_json_bytes and ser_json_bytes.
//
//docs:start data-input-output
type DataInputOutput struct {
	_           struct{} `val_json_bytes:"base64" ser_json_bytes:"base64"`
	Description string   `json:"description"`
	Data        []byte   `json:"data"`
}

//docs:end data-input-output

// tutorial001:
//
//	@app.post("/data")
//	def post_data(body: DataInput):
//	    content = body.data.decode("utf-8")
//	    return {"description": body.description, "content": content}
//
//	@app.get("/data")
//	def get_data() -> DataOutput:
//	    data = "hello".encode("utf-8")
//	    return DataOutput(description="A plumbus", data=data)
//
//	@app.post("/data-in-out")
//	def post_data_in_out(body: DataInputOutput) -> DataInputOutput:
//	    return body
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/data", func(_ context.Context, in struct {
		Body DataInput `body:""`
	}) (any, error) {
		// body.data.decode("utf-8"): Python raises UnicodeDecodeError, a 500, for
		// bytes that are not UTF-8; a Go string holds them as they are.
		// the dict keeps its order: a struct, not a map
		return struct {
			Description string `json:"description"`
			Content     string `json:"content"`
		}{in.Body.Description, string(in.Body.Data)}, nil
	}, fastapi.Name("post_data"))
	fastapi.Get(app, "/data", func(_ context.Context, _ struct{}) (DataOutput, error) {
		return DataOutput{Description: "A plumbus", Data: []byte("hello")}, nil
	}, fastapi.Name("get_data"))
	fastapi.Post(app, "/data-in-out", func(_ context.Context, in struct {
		Body DataInputOutput `body:""`
	}) (DataInputOutput, error) {
		return in.Body, nil
	}, fastapi.Name("post_data_in_out"))
	return app
}

//docs:end tutorial001

var tutorials = map[string]func() *fastapi.App{"001": tutorial001}

func main() {
	uvicorn.Main(tutorial001())
}
