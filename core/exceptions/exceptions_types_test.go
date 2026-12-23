package exceptions

import (
	"errors"
	"fmt"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/schema"
)

func TestHTTPExceptionError(t *testing.T) {
	t.Parallel()
	// Starlette: str(exc) is f"{status_code}: {detail}", and a missing detail is the
	// reason phrase of http.client.responses ("" for an unknown status).
	tests := []struct {
		name string
		exc  *HTTPException
		want string
	}{
		{"detail", &HTTPException{StatusCode: 404, Detail: "Item not found"}, "404: Item not found"},
		{"phrase", &HTTPException{StatusCode: 404}, "404: Not Found"},
		{"teapot", &HTTPException{StatusCode: 418}, "418: I'm a Teapot"},
		{"unprocessable", &HTTPException{StatusCode: 422}, "422: Unprocessable Content"},
		{"unknown", &HTTPException{StatusCode: 499}, "499: "},
		{"empty detail is kept", &HTTPException{StatusCode: 404, Detail: ""}, "404: "},
		{"non-string", &HTTPException{StatusCode: 400, Detail: 42}, "400: 42"},
		{"error detail", &HTTPException{StatusCode: 400, Detail: errors.New("bad")}, "400: bad"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := tc.exc.Error(); got != tc.want {
				t.Errorf("Error() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStatusPhrase(t *testing.T) {
	t.Parallel()
	// http.client.responses of Python 3.13 (the phrases FastAPI/Starlette use).
	tests := map[int]string{
		200: "OK", 204: "No Content", 307: "Temporary Redirect", 400: "Bad Request",
		401: "Unauthorized", 403: "Forbidden", 404: "Not Found", 405: "Method Not Allowed",
		413: "Content Too Large", 414: "URI Too Long", 416: "Range Not Satisfiable",
		418: "I'm a Teapot", 422: "Unprocessable Content", 429: "Too Many Requests",
		500: "Internal Server Error", 503: "Service Unavailable", 499: "", 0: "", 999: "",
	}
	for code, want := range tests {
		if got := StatusPhrase(code); got != want {
			t.Errorf("StatusPhrase(%d) = %q, want %q", code, got, want)
		}
	}
}

func TestWebSocketExceptionError(t *testing.T) {
	t.Parallel()
	if got := NewWebSocketException(1008, "policy").Error(); got != "1008: policy" {
		t.Errorf("Error() = %q", got)
	}
	if got := NewWebSocketException(1000, "").Error(); got != "1000: " {
		t.Errorf("Error() = %q", got)
	}
}

func sampleErrors() []schema.ErrorDetail {
	return []schema.ErrorDetail{
		{Type: "missing", Loc: schema.Loc{"query", "q"}, Msg: "Field required", Input: nil},
		{Type: "int_parsing", Loc: schema.Loc{"path", "item_id"}, Msg: "Input should be a valid integer, unable to parse string as an integer", Input: "x"},
	}
}

func TestValidationErrorText(t *testing.T) {
	t.Parallel()
	// FastAPI: ValidationException.__str__.
	e := NewRequestValidationError(sampleErrors(), nil)
	want := "2 validation errors:\n" +
		"  {'type': 'missing', 'loc': ('query', 'q'), 'msg': 'Field required', 'input': None}\n" +
		"  {'type': 'int_parsing', 'loc': ('path', 'item_id'), 'msg': 'Input should be a valid integer, unable to parse string as an integer', 'input': 'x'}"
	if got := e.Error(); got != want {
		t.Errorf("Error() =\n%s\nwant\n%s", got, want)
	}

	one := NewRequestValidationError(sampleErrors()[:1], nil)
	one.Endpoint = EndpointContext{Function: "read", Path: "GET /items/{item_id}"}
	want = "1 validation error:\n" +
		"  {'type': 'missing', 'loc': ('query', 'q'), 'msg': 'Field required', 'input': None}\n" +
		"  Endpoint: GET /items/{item_id}"
	if got := one.Error(); got != want {
		t.Errorf("Error() =\n%s\nwant\n%s", got, want)
	}

	one.Endpoint = EndpointContext{Function: "read", Path: "GET /items/{item_id}", File: "main.go", Line: 12}
	want = "1 validation error:\n" +
		"  {'type': 'missing', 'loc': ('query', 'q'), 'msg': 'Field required', 'input': None}\n" +
		"  File \"main.go\", line 12, in read\n" +
		"    GET /items/{item_id}"
	if got := one.Error(); got != want {
		t.Errorf("Error() =\n%s\nwant\n%s", got, want)
	}

	if got := NewRequestValidationError(nil, nil).Error(); got != "0 validation errors:" {
		t.Errorf("empty: %q", got)
	}
}

func TestValidationErrorTextReprs(t *testing.T) {
	t.Parallel()
	e := NewResponseValidationError([]schema.ErrorDetail{{
		Type: "greater_than", Loc: schema.Loc{"response", 0, "n"}, Msg: "Input should be greater than 1",
		Input: 1, Ctx: map[string]any{"gt": 1},
	}, {
		Type: "string_type", Loc: schema.Loc{"body"}, Msg: "Input should be a valid string",
		Input: map[string]any{"a": []any{true, 1.5, "it's"}},
	}}, nil)
	want := "2 validation errors:\n" +
		"  {'type': 'greater_than', 'loc': ('response', 0, 'n'), 'msg': 'Input should be greater than 1', 'input': 1, 'ctx': {'gt': 1}}\n" +
		"  {'type': 'string_type', 'loc': ('body',), 'msg': 'Input should be a valid string', 'input': {'a': [True, 1.5, \"it's\"]}}"
	if got := e.Error(); got != want {
		t.Errorf("Error() =\n%s\nwant\n%s", got, want)
	}
}

func TestValidationExceptionInterface(t *testing.T) {
	t.Parallel()
	body := map[string]any{"title": "x"}
	req := NewRequestValidationError(sampleErrors(), body)
	if req.Body == nil || len(req.Errors()) != 2 {
		t.Errorf("request: %+v", req)
	}
	resp := NewResponseValidationError(sampleErrors(), body)
	ws := NewWebSocketRequestValidationError(sampleErrors())
	for _, err := range []error{req, resp, ws, fmt.Errorf("wrapped: %w", req)} {
		var ve ValidationException
		if !errors.As(err, &ve) || len(ve.Errors()) != 2 {
			t.Errorf("%T does not satisfy ValidationException", err)
		}
	}
	var rve *RequestValidationError
	if errors.As(resp, &rve) {
		t.Error("a ResponseValidationError is not a RequestValidationError")
	}
}

func TestDependencyScopeErrorIsFastAPIError(t *testing.T) {
	t.Parallel()
	// FastAPI: class DependencyScopeError(FastAPIError).
	var err error = &DependencyScopeError{Message: "bad scope"}
	var fe *FastAPIError
	if !errors.As(err, &fe) || fe.Error() != "bad scope" {
		t.Errorf("errors.As FastAPIError = %v", fe)
	}
	if got := (&FastAPIError{Message: "x"}).Error(); got != "x" {
		t.Errorf("FastAPIError.Error() = %q", got)
	}
	var ds *DependencyScopeError
	if !errors.As(fmt.Errorf("w: %w", err), &ds) {
		t.Error("errors.As DependencyScopeError through a wrapper")
	}
}

func TestHTTPExceptionThroughWrappers(t *testing.T) {
	t.Parallel()
	inner := &HTTPException{StatusCode: 401, Detail: "no", Headers: map[string]string{"WWW-Authenticate": "Bearer"}}
	err := fmt.Errorf("auth: %w", inner)
	var he *HTTPException
	if !errors.As(err, &he) || he != inner {
		t.Errorf("errors.As = %v", he)
	}
	if !errors.Is(err, inner) {
		t.Error("errors.Is must find the same pointer")
	}
}

func FuzzValidationText(f *testing.F) {
	f.Add("missing", "q", "Field required", "x", "main.go", "f", "GET /", 3)
	f.Add("a'b\"c", "\x00", "\n\t\\", "\xff", "", "", "", -1)
	f.Fuzz(func(t *testing.T, typ, loc, msg, input, file, fn, path string, line int) {
		e := NewRequestValidationError([]schema.ErrorDetail{{
			Type: typ, Loc: schema.Loc{loc, 1}, Msg: msg, Input: input, Ctx: map[string]any{"k": []any{input, nil, 1.5}},
		}}, input)
		e.Endpoint = EndpointContext{Function: fn, Path: path, File: file, Line: line}
		if e.Error() == "" {
			t.Fatal("empty text")
		}
	})
}

func TestDependencyScopeErrorIs(t *testing.T) {
	t.Parallel()
	err := fmt.Errorf("w: %w", &DependencyScopeError{Message: "bad scope"})
	if !errors.Is(err, &FastAPIError{Message: "bad scope"}) {
		t.Error("errors.Is must find the FastAPIError that the scope error is")
	}
	if errors.Is(err, &FastAPIError{Message: "other"}) {
		t.Error("a FastAPIError with another message is another error")
	}
}
