package graphql

// Tests of multipart upload (graphql-multipart-request-spec, docs/design/graphql.md
// 8.6.3) and of the CSRF prevention it needs.

import (
	"bytes"
	"mime/multipart"
	"strconv"
	"strings"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

const csrfHeader = "Apollo-Require-Preflight"

// mp sends a multipart request: the fields operations and map ("-" leaves one out), and
// the files (name, filename, content triples). The body is built by hand because the
// test client sends urlencoded when there are no files.
func (e *tpEnv) mp(operations, mapJSON string, hdr []string, files ...string) *fastapitest.Response {
	e.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	if operations != "-" {
		_ = w.WriteField("operations", operations)
	}
	if mapJSON != "-" {
		_ = w.WriteField("map", mapJSON)
	}
	for i := 0; i+2 < len(files); i += 3 {
		fw, err := w.CreateFormFile(files[i], files[i+1])
		if err != nil {
			e.t.Fatal(err)
		}
		_, _ = fw.Write([]byte(files[i+2]))
	}
	_ = w.Close()
	opts := []fastapitest.RequestOption{fastapitest.Body(buf.Bytes(), w.FormDataContentType())}
	for i := 0; i+1 < len(hdr); i += 2 {
		opts = append(opts, fastapitest.Header(hdr[i], hdr[i+1]))
	}
	return e.c.Post("/graphql", opts...)
}

// The example of the graphql-multipart-request-spec: a single file.
func TestMultipartSingleFile(t *testing.T) {
	e := tpMount(t)
	ops := `{ "query": "mutation ($file: Upload!) { upload(file: $file) }", "variables": { "file": null } }`
	r := e.mp(ops, `{ "0": ["variables.file"] }`, []string{csrfHeader, "true"}, "0", "a.txt", "A")
	wantBody(t, r, 200, `{"data":{"upload":"a.txt:A"}}`)
	wantHeader(t, r, "Content-Type", "application/json")
}

// Several files in a list variable.
func TestMultipartFileList(t *testing.T) {
	e := tpMount(t)
	ops := `{ "query": "mutation ($files: [Upload!]!) { uploadMany(files: $files) }", "variables": { "files": [null, null] } }`
	r := e.mp(ops, `{ "0": ["variables.files.0"], "1": ["variables.files.1"] }`, []string{csrfHeader, "1"},
		"0", "a.txt", "A", "1", "b.txt", "B")
	wantBody(t, r, 200, `{"data":{"uploadMany":["a.txt:A","b.txt:B"]}}`)
}

// One part for two places is refused: an UploadFile has one read position and is not safe
// for concurrent use, and the resolvers of a list run in parallel.
func TestMultipartOnePartTwoPlaces(t *testing.T) {
	e := tpMount(t, Batching(5))
	hdr := []string{csrfHeader, "1"}
	const msg = `Invalid map: the file part \"0\" is mapped to 2 places; map each part to one place`
	t.Run("list", func(t *testing.T) {
		ops := `{ "query": "mutation ($files: [Upload!]!) { uploadMany(files: $files) }", "variables": { "files": [null, null] } }`
		r := e.mp(ops, `{ "0": ["variables.files.0", "variables.files.1"] }`, hdr, "0", "a.txt", "A")
		wantBody(t, r, 400, `{"errors":[{"message":"`+msg+`"}]}`)
	})
	t.Run("two variables", func(t *testing.T) {
		ops := `{"query":"mutation ($a: Upload!, $b: Upload!) { x: upload(file: $a) y: upload(file: $b) }","variables":{"a":null,"b":null}}`
		r := e.mp(ops, `{"0":["variables.a","variables.b"]}`, hdr, "0", "a.txt", "A")
		wantBody(t, r, 400, `{"errors":[{"message":"`+msg+`"}]}`)
	})
	t.Run("two operations of a batch", func(t *testing.T) {
		op := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
		r := e.mp("["+op+","+op+"]", `{"0":["0.variables.file","1.variables.file"]}`, hdr, "0", "a.txt", "A")
		wantBody(t, r, 400, `{"errors":[{"message":"`+msg+`"}]}`)
	})
}

// The resolvers of a list of files run in parallel and each reads its own file: the
// files of a map are distinct parts, so no read position is shared (run with -race).
func TestMultipartParallelReadsOfDistinctFiles(t *testing.T) {
	e := tpMount(t, Batching(5))
	hdr := []string{csrfHeader, "1"}
	big := strings.Repeat("x", 3<<20) // spooled to a temporary file
	ops := `{"query":"mutation ($files: [Upload!]!) { a: uploadMany(files: $files) b: uploadMany(files: $files) }","variables":{"files":[null,null]}}`
	r := e.mp(ops, `{"0":["variables.files.0"],"1":["variables.files.1"]}`, hdr, "0", "a.txt", big, "1", "b.txt", "B")
	wantBody(t, r, 200, "")
	if strings.Contains(r.Text(), `"errors"`) {
		t.Errorf("body = %.200s", r.Text())
	}
}

func TestMultipartGraphQLResponseMediaType(t *testing.T) {
	e := tpMount(t)
	ops := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
	r := e.mp(ops, `{"0":["variables.file"]}`, []string{"X-Apollo-Operation-Name", "u", "Accept", mtGR}, "0", "a.txt", "A")
	wantBody(t, r, 200, `{"data":{"upload":"a.txt:A"}}`)
	wantHeader(t, r, "Content-Type", mtGR+"; charset=utf-8")
}

func TestMultipartCSRFPrevention(t *testing.T) {
	ops := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
	m := `{"0":["variables.file"]}`
	e := tpMount(t)
	t.Run("no header", func(t *testing.T) {
		r := e.mp(ops, m, nil, "0", "a.txt", "A")
		wantBody(t, r, 400, "")
		if !strings.Contains(r.Text(), "Missing a header that triggers a CORS preflight request") {
			t.Errorf("body = %s", r.Text())
		}
	})
	t.Run("empty header", func(t *testing.T) {
		wantBody(t, e.mp(ops, m, []string{csrfHeader, ""}, "0", "a.txt", "A"), 400, "")
	})
	for _, h := range []string{"GraphQL-Require-Preflight", "Apollo-Require-Preflight", "X-Apollo-Operation-Name"} {
		t.Run(h, func(t *testing.T) {
			wantBody(t, e.mp(ops, m, []string{h, "x"}, "0", "a.txt", "A"), 200, `{"data":{"upload":"a.txt:A"}}`)
		})
	}
	t.Run("disabled", func(t *testing.T) {
		e := tpMount(t, UploadCSRFPrevention(false))
		wantBody(t, e.mp(ops, m, nil, "0", "a.txt", "A"), 200, `{"data":{"upload":"a.txt:A"}}`)
	})
	t.Run("JSON posts need no header", func(t *testing.T) {
		wantBody(t, e.post(userQuery), 200, userData)
	})
}

func TestMultipartWithoutUploadInSchema(t *testing.T) {
	e := tpMountSchema(t, tpSchemaNoUpload(), nil)
	r := e.mp(`{"query":"{ user { name } }"}`, `{}`, []string{csrfHeader, "1"})
	wantBody(t, r, 415, `{"errors":[{"message":"Unsupported media type"}]}`)
}

func TestMultipartMalformed(t *testing.T) {
	e := tpMount(t)
	hdr := []string{csrfHeader, "1"}
	okOps := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
	tests := []struct {
		name         string
		ops, mapJSON string
		files        []string
		msg          string
	}{
		{"no operations", "-", `{}`, nil, "Missing multipart field 'operations'"},
		{"no map", okOps, "-", nil, "Missing multipart field 'map'"},
		{"operations not JSON", `{`, `{}`, nil, "Invalid operations: Unparsable JSON"},
		{"operations not an object", `"x"`, `{}`, nil, "Invalid operations: JSON body must be an object"},
		{"operations without query", `{}`, `{}`, nil, "Missing query"},
		{"map not JSON", okOps, `{`, nil, "Invalid map: Unparsable JSON"},
		{"map not an object", okOps, `[]`, nil, "Invalid map: must be an object"},
		{"map value not an array", okOps, `{"0":"variables.file"}`, []string{"0", "a", "A"}, "Invalid map: the value of \"0\" must be an array of paths"},
		{"map path not a string", okOps, `{"0":[1]}`, []string{"0", "a", "A"}, "Invalid map: the value of \"0\" must be an array of paths"},
		{"file part missing", okOps, `{"0":["variables.file"]}`, nil, "Missing file part \"0\" of the map"},
		{"path does not exist", okOps, `{"0":["variables.nope"]}`, []string{"0", "a", "A"}, "Invalid map: variables.nope does not point to a null in operations"},
		{"path is not null", `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":"x"}}`,
			`{"0":["variables.file"]}`, []string{"0", "a", "A"}, "Invalid map: variables.file does not point to a null in operations"},
		{"path through a scalar", okOps, `{"0":["query.x"]}`, []string{"0", "a", "A"}, "Invalid map: query.x does not point to a null in operations"},
		{"empty path", okOps, `{"0":[""]}`, []string{"0", "a", "A"}, "Invalid map: \"\" does not point to a null in operations"},
		{"list index out of range", `{"query":"q","variables":{"files":[null]}}`, `{"0":["variables.files.3"]}`, []string{"0", "a", "A"},
			"Invalid map: variables.files.3 does not point to a null in operations"},
		{"batch without batching", `[{"query":"{ user { name } }"}]`, `{}`, nil, "Invalid operations: JSON body must be an object"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := e.mp(tc.ops, tc.mapJSON, hdr, tc.files...)
			want := `{"errors":[{"message":` + strconv.Quote(tc.msg) + `}]}`
			if tc.name == "operations not JSON" || tc.name == "map not JSON" {
				// the detail of the syntax error is not part of the contract
				wantBody(t, r, 400, "")
				if !strings.HasPrefix(r.Text(), `{"errors":[{"message":"`+tc.msg) {
					t.Errorf("body = %s", r.Text())
				}
				return
			}
			wantBody(t, r, 400, want)
		})
	}
}

func TestMultipartUnmappedFilesAreIgnored(t *testing.T) {
	e := tpMount(t)
	ops := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
	r := e.mp(ops, `{"0":["variables.file"]}`, []string{csrfHeader, "1"}, "0", "a.txt", "A", "1", "b.txt", "B")
	wantBody(t, r, 200, `{"data":{"upload":"a.txt:A"}}`)
}

func TestMultipartMissingUploadIsAnError(t *testing.T) {
	e := tpMount(t)
	ops := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
	r := e.mp(ops, `{}`, []string{csrfHeader, "1"})
	wantBody(t, r, 200, "")
	if !strings.HasPrefix(r.Text(), `{"errors":[`) {
		t.Errorf("body = %s", r.Text())
	}
}

func TestMultipartBatch(t *testing.T) {
	e := tpMount(t, Batching(5))
	ops := `[{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}},
	         {"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}]`
	r := e.mp(ops, `{"0":["0.variables.file"],"1":["1.variables.file"]}`, []string{csrfHeader, "1"},
		"0", "a.txt", "A", "1", "b.txt", "B")
	wantBody(t, r, 200, `[{"data":{"upload":"a.txt:A"}},{"data":{"upload":"b.txt:B"}}]`)
}

func TestMultipartFormLimits(t *testing.T) {
	e := tpMount(t, RouteOptions(fastapi.MaxFormFiles(1)))
	ops := `{"query":"mutation ($files: [Upload!]!) { uploadMany(files: $files) }","variables":{"files":[null,null]}}`
	r := e.mp(ops, `{"0":["variables.files.0"],"1":["variables.files.1"]}`, []string{csrfHeader, "1"},
		"0", "a.txt", "A", "1", "b.txt", "B")
	wantBody(t, r, 400, "")
	if !strings.Contains(r.Text(), "Too many files") {
		t.Errorf("body = %s", r.Text())
	}
}

func TestMultipartBodyLimit(t *testing.T) {
	e := tpMount(t, RouteOptions(fastapi.MaxBodySize(100)))
	ops := `{"query":"mutation ($file: Upload!) { upload(file: $file) }","variables":{"file":null}}`
	r := e.mp(ops, `{"0":["variables.file"]}`, []string{csrfHeader, "1"}, "0", "a.txt", strings.Repeat("A", 500))
	wantBody(t, r, 413, "")
}

// An explicit null for a required file is a BAD_USER_INPUT error, as a missing one is.
func TestMultipartNullRequiredFile(t *testing.T) {
	e := tpMount(t)
	r := e.post(`{"query":"mutation { upload(file: null) }"}`)
	wantBody(t, r, 200, "")
	if !strings.Contains(r.Text(), `"code":"BAD_USER_INPUT"`) || !strings.Contains(r.Text(), `"type":"missing"`) {
		t.Errorf("body = %s", r.Text())
	}
}
