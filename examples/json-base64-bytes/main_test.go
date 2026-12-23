package main

import (
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// test_tutorial/test_json_base64_bytes/test_tutorial001.py of FastAPI.

func TestPostData(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorials["001"]())
	c.Post("/data", fastapitest.JSON(map[string]any{"description": "A file", "data": "SGVsbG8sIFdvcmxkIQ=="})).
		AssertStatus(200).AssertJSON(`{"description":"A file","content":"Hello, World!"}`)
}

func TestGetData(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorials["001"]())
	c.Get("/data").AssertStatus(200).AssertJSON(`{"description":"A plumbus","data":"aGVsbG8="}`)
}

func TestPostDataInOut(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorials["001"]())
	c.Post("/data-in-out", fastapitest.JSON(map[string]any{"description": "A plumbus", "data": "SGVsbG8sIFdvcmxkIQ=="})).
		AssertStatus(200).AssertJSON(`{"description":"A plumbus","data":"SGVsbG8sIFdvcmxkIQ=="}`)
}

// pydantic-core accepts the URL-safe and the standard alphabet and does not need the
// padding; whatever else is a 422 bytes_invalid_encoding.
func TestBase64Variants(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorials["001"]())
	for in, want := range map[string]string{
		"aGVsbG8=": "aGVsbG8=", "aGVsbG8": "aGVsbG8=", "-_8=": "-_8=", "+/8=": "-_8=", "": "",
	} {
		c.Post("/data-in-out", fastapitest.JSON(map[string]any{"description": "d", "data": in})).
			AssertStatus(200).AssertJSON(map[string]any{"description": "d", "data": want})
	}
	c.Post("/data-in-out", fastapitest.JSON(map[string]any{"description": "d", "data": "not base64!"})).
		AssertStatus(422).AssertJSON(`{"detail":[{"type":"bytes_invalid_encoding","loc":["body","data"],
		"msg":"Data should be valid base64: Invalid symbol 32, offset 3.","input":"not base64!",
		"ctx":{"encoding":"base64","encoding_error":"Invalid symbol 32, offset 3."}}]}`)
	c.Post("/data-in-out", fastapitest.JSON(map[string]any{"description": "d", "data": 5})).
		AssertStatus(422).AssertJSON(`{"detail":[{"type":"bytes_type","loc":["body","data"],"msg":"Input should be a valid bytes","input":5}]}`)
}

func TestOpenAPISchema(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, tutorials["001"]())
	member := func(extra string) string {
		return `{"properties":{"description":{"type":"string","title":"Description"},
		  "data":{"type":"string","contentEncoding":"base64","contentMediaType":"application/octet-stream","title":"Data"}},
		  "type":"object","required":["description","data"],"title":"` + extra + `"}`
	}
	want := `{
	  "openapi":"3.1.0","info":{"title":"FastAPI","version":"0.1.0"},
	  "paths":{
	    "/data":{
	      "get":{"summary":"Get Data","operationId":"get_data_data_get","responses":{"200":{"description":"Successful Response",
	        "content":{"application/json":{"schema":{"$ref":"#/components/schemas/DataOutput"}}}}}},
	      "post":{"summary":"Post Data","operationId":"post_data_data_post",
	        "requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/DataInput"}}},"required":true},
	        "responses":{"200":{"description":"Successful Response","content":{"application/json":{"schema":{}}}},
	          "422":{"description":"Validation Error","content":{"application/json":{"schema":{"$ref":"#/components/schemas/HTTPValidationError"}}}}}}
	    },
	    "/data-in-out":{
	      "post":{"summary":"Post Data In Out","operationId":"post_data_in_out_data_in_out_post",
	        "requestBody":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/DataInputOutput"}}},"required":true},
	        "responses":{"200":{"description":"Successful Response","content":{"application/json":{"schema":{"$ref":"#/components/schemas/DataInputOutput"}}}},
	          "422":{"description":"Validation Error","content":{"application/json":{"schema":{"$ref":"#/components/schemas/HTTPValidationError"}}}}}}
	    }
	  },
	  "components":{"schemas":{
	    "DataInput":` + member("DataInput") + `,
	    "DataInputOutput":` + member("DataInputOutput") + `,
	    "DataOutput":` + member("DataOutput") + `,
	    "HTTPValidationError":{"properties":{"detail":{"items":{"$ref":"#/components/schemas/ValidationError"},"type":"array","title":"Detail"}},"type":"object","title":"HTTPValidationError"},
	    "ValidationError":{"properties":{"ctx":{"title":"Context","type":"object"},"input":{"title":"Input"},
	      "loc":{"items":{"anyOf":[{"type":"string"},{"type":"integer"}]},"type":"array","title":"Location"},
	      "msg":{"type":"string","title":"Message"},"type":{"type":"string","title":"Error Type"}},
	      "type":"object","required":["loc","msg","type"],"title":"ValidationError"}
	  }}
	}`
	c.Get("/openapi.json").AssertStatus(200).AssertJSON(want)
}

// TestGolden replays compat/cases/json-base64-bytes/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "json-base64-bytes", tutorials, nil)
}
