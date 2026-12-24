package params

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
	"github.com/shibuiwilliam/fastapi-go/core/exceptions"
	"github.com/shibuiwilliam/fastapi-go/core/responses"
	"github.com/shibuiwilliam/fastapi-go/internal/jsonx"
	"github.com/shibuiwilliam/fastapi-go/internal/multipart"
	"github.com/shibuiwilliam/fastapi-go/internal/srverr"
	"github.com/shibuiwilliam/fastapi-go/schema"
)

// BodyKind says what readBody found in the request body (FastAPI: the value of
// `body` in get_request_handler).
type BodyKind uint8

const (
	// BodyUndefined: no body was read or it was empty (FastAPI: Undefined).
	BodyUndefined BodyKind = iota
	// BodyValue: the body was parsed as JSON.
	BodyValue
	// BodyRaw: the body is not JSON by its Content-Type and is passed as bytes.
	BodyRaw
	// BodyFormData: a form (urlencoded or multipart).
	BodyFormData
)

// RequestBody is the body of a request as the route's body parameters see it.
type RequestBody struct {
	Kind BodyKind
	// value is the parsed JSON of a BodyValue (*jsonx.Object, []any, string, int64, ...),
	// built by tree when something needs it. raw is the text of a BodyValue, which
	// is checked to be valid JSON before the body is bound, and the bytes of a BodyRaw.
	value any
	// parse guards value: the body is shared by every branch of the dependency
	// solver, including the ones that run in parallel (ParallelDependencies,
	// Concurrent providers), and any of them may be the first to need the tree.
	parse sync.Once
	raw   []byte
	Form  *datastructures.FormData
}

// tree returns the parsed JSON of a BodyValue, parsing it on first use. A body that
// is decoded straight from its text (schema.Decoder.DecodeJSON) is never parsed
// unless it has an error to report or a parameter needs the tree.
func (b *RequestBody) tree() any {
	b.parse.Do(func() {
		b.value, _ = jsonx.ParseOrdered(b.raw) // checked by readBody: it cannot fail
	})
	return b.value
}

// Value returns the body for RequestValidationError.Body: the parsed JSON, the
// raw bytes, or nil for a form and for no body (FastAPI: body=None if body is
// Undefined else body; a form is the FormData).
func (b *RequestBody) Value() any {
	if b == nil {
		return nil
	}
	switch b.Kind {
	case BodyValue:
		return b.tree()
	case BodyRaw:
		return b.raw
	case BodyFormData:
		return b.Form
	}
	return nil
}

// BodyJSONError is the 422 of a body that is not JSON (FastAPI: the
// RequestValidationError built from a json.JSONDecodeError in
// get_request_handler): one json_invalid error at ["body", position]. It is
// raised before any parameter is validated, so it carries no other error.
type BodyJSONError struct {
	detail schema.ErrorDetail
	// Doc is the body text that failed to parse (RequestValidationError.Body).
	Doc []byte
}

// Errors returns the one error.
func (e *BodyJSONError) Errors() []schema.ErrorDetail { return []schema.ErrorDetail{e.detail} }

// Error implements error.
func (e *BodyJSONError) Error() string {
	return fmt.Sprintf("fastapi: invalid JSON body: %v", e.detail.Ctx["error"])
}

// errParsingBody is HTTPException(400, "There was an error parsing the body").
func errParsingBody() *exceptions.HTTPException {
	return exceptions.NewHTTPException(http.StatusBadRequest, "There was an error parsing the body")
}

// isJSONContentType reports whether a Content-Type header value names a JSON body:
// type application with subtype json or *+json. FastAPI reads the type with
// email.message.Message.get_content_type: the part before ";" stripped and lower
// cased, and anything that does not have exactly one "/" is "text/plain".
func isJSONContentType(v string) bool {
	ct, _, _ := strings.Cut(v, ";")
	ct = strings.ToLower(strings.TrimSpace(ct))
	main, sub, ok := strings.Cut(ct, "/")
	if !ok || strings.Contains(sub, "/") {
		return false
	}
	return main == "application" && (sub == "json" || strings.HasSuffix(sub, "+json"))
}

// readBody reads the request body as a route with body parameters of the given
// media needs it (FastAPI: the body read at the top of get_request_handler's app).
// A route without body parameters does not read the body at all.
//
//   - Form (and multipart, with a file parameter): the form is parsed with the
//     route's limits.
//   - Otherwise a non-empty body is parsed as JSON when the Content-Type is
//     application/json or application/*+json, or when there is no Content-Type and
//     strict_content_type is off (lenient); any other body is kept as bytes. An
//     empty body is Undefined whatever the Content-Type.
//
// Errors: see BindInput. Every failure to read or parse the body except the ones
// named there is HTTPException(400) "There was an error parsing the body"
// (FastAPI: `except Exception`). The failures of the form parser that Starlette
// reports (a limit, a malformed multipart body) are already an HTTPException(400)
// with Starlette's detail when FormData returns them.
func readBody(req Request, media BodyMedia, lenient bool) (*RequestBody, error) {
	switch media {
	case BodyNone:
		return nil, nil
	case BodyForm, BodyMultipart:
		form, err := req.FormData()
		if err != nil {
			// A limit or a malformed body is an HTTPException(400); anything else
			// (an I/O error, a temporary file that cannot be created) is "an error
			// parsing the body", as in FastAPI.
			return nil, bodyReadError(req.HTTPRequest().Context(), err)
		}
		return &RequestBody{Kind: BodyFormData, Form: form}, nil
	}
	raw, err := req.BodyBytes()
	if err != nil {
		return nil, bodyReadError(req.HTTPRequest().Context(), err)
	}
	if len(raw) == 0 {
		return &RequestBody{}, nil
	}
	ct := req.HTTPRequest().Header.Get("Content-Type")
	asJSON := lenient
	if ct != "" {
		asJSON = isJSONContentType(ct)
	}
	if !asJSON {
		return &RequestBody{Kind: BodyRaw, raw: raw}, nil
	}
	if err := schema.CheckJSON(raw, "body"); err != nil {
		var ve *schema.ValidationError
		if errors.As(err, &ve) {
			return nil, &BodyJSONError{detail: ve.Errors()[0], Doc: raw}
		}
		return nil, errParsingBody() // *schema.JSONParseError: not UTF-8, too deep, ...
	}
	return &RequestBody{Kind: BodyValue, raw: raw}, nil
}

// bodyReadError classifies a failure of reading the body. An *HTTPException (a
// form limit) passes through as FastAPI re-raises it. A body limit error and a
// client disconnect are not "an error parsing the body": they pass through for the
// layers that own them (413, aborting the request).
//
// What is left is the client's 400 "There was an error parsing the body" (FastAPI:
// `except Exception`). The cause is not shown to the client but it is not lost
// either: an I/O failure on the server side (no space or descriptors left for an
// upload, a temporary file that cannot be created) goes to the server-error
// reporter of the request, or to the log.
func bodyReadError(ctx context.Context, err error) error {
	var he *exceptions.HTTPException
	var mbe *http.MaxBytesError
	if errors.As(err, &he) || errors.As(err, &mbe) || errors.Is(err, responses.ErrClientDisconnect) {
		return err
	}
	var me *multipart.Error
	if errors.As(err, &me) {
		return errParsingBody() // the client's own malformed input: nothing to report
	}
	if !srverr.Report(ctx, err) {
		slog.ErrorContext(ctx, "fastapi: the request body could not be read or parsed", "error", err)
	}
	return errParsingBody()
}

// bindBody binds the body, form and file parameters of dep (FastAPI:
// request_body_to_args).
func (b *binder) bindBody(dep *Dependant, body *RequestBody, o BindOptions) {
	if len(dep.Body) == 0 {
		return
	}
	switch dep.media {
	case BodyForm, BodyMultipart:
		var form *datastructures.FormData
		if body != nil {
			form = body.Form
		}
		b.bindForm(dep.Body, form)
	default:
		if body == nil {
			body = &RequestBody{}
		}
		b.bindJSON(dep, body, o)
	}
}

// bindJSON binds the JSON body parameters. One parameter that is not embedded
// takes the whole body; otherwise each takes the member of the body object that
// has its name.
func (b *binder) bindJSON(dep *Dependant, body *RequestBody, o BindOptions) {
	if len(dep.Body) == 1 && !dep.embed && !o.EmbedBody {
		p := dep.Body[0]
		b.bodyValue(p, body, schema.Loc{"body"}, p.of(b.root))
		return
	}
	for _, p := range dep.Body {
		loc := p.bind.loc
		dst := p.of(b.root)
		switch body.Kind {
		case BodyValue:
			obj, ok := body.tree().(*jsonx.Object)
			if !ok {
				// Embedded fields need an object: a list, a scalar or null has no
				// .get (FastAPI catches the AttributeError as a missing field).
				b.errs = append(b.errs, missingError(loc))
				continue
			}
			v, found := obj.Get(p.Alias)
			if !found {
				b.absent(p, dst, loc)
				continue
			}
			b.decode(p, dst, v, loc)
		default:
			// Undefined, or bytes (the body is not JSON): there are no members.
			b.absent(p, dst, loc)
		}
	}
}

// bodyValue validates the whole body (a parameter that is not embedded).
func (b *binder) bodyValue(p *Param, body *RequestBody, loc schema.Loc, dst reflect.Value) {
	switch body.Kind {
	case BodyValue:
		// The text is valid JSON. Most bodies need no conversion and break no constraint,
		// and are decoded without a tree; the others are decoded from the tree, which is
		// where their errors come from.
		if p.bind.dec.DecodeJSON(dst, body.raw) {
			return
		}
		b.decode(p, dst, body.tree(), loc)
	case BodyRaw:
		b.decode(p, dst, body.raw, loc)
	default:
		b.absent(p, dst, loc)
	}
}

// decode validates v for p with p's decoder.
func (b *binder) decode(p *Param, dst reflect.Value, v any, loc schema.Loc) {
	if errs := p.bind.dec.Decode(dst, v, loc); len(errs) > 0 {
		b.errs = append(b.errs, errs...)
	}
}

// bindForm binds the form and file parameters from the parsed form.
func (b *binder) bindForm(ps []*Param, form *datastructures.FormData) {
	if form == nil {
		form = datastructures.NewFormData()
	}
	md := multiDict{kind: mdForm, req: b.req, f: form}
	var texts []*Param
	flush := func() {
		if len(texts) > 0 {
			b.bindFrom(texts, &md)
			texts = texts[:0]
		}
	}
	// Errors keep declaration order, so runs of text fields are bound together and
	// a file field is bound where it stands.
	for _, p := range ps {
		if p.Source == schema.SourceFile {
			flush()
			b.bindFile(p, form)
			continue
		}
		texts = append(texts, p)
	}
	flush()
}

// uploadExpected is the error pydantic reports when a text value is given for an
// UploadFile (fastapi.datastructures.UploadFile._validate).
func uploadExpected(loc schema.Loc, s string) schema.ErrorDetail {
	cause := errors.New("Expected UploadFile, received: <class 'str'>") //nolint:staticcheck // ST1005: pydantic's own message
	e := schema.NewErrorDetail("value_error", s, map[string]any{"error": cause})
	e.Loc = slices.Clone(loc)
	return e
}

// bindFile binds a file parameter (FastAPI: _extract_form_body with params.File,
// then validation). A file is a part with a filename; a plain form field of the
// same name is text, which a bytes parameter accepts and an UploadFile does not.
// Empty file inputs (what browsers send when no file was chosen) and empty strings
// are absent.
func (b *binder) bindFile(p *Param, form *datastructures.FormData) {
	loc := p.bind.loc
	dst := p.of(b.root)
	switch p.file {
	case fileUpload:
		it, ok := form.Get(p.Alias)
		if !ok || (it.File == nil && it.Value == "") || isEmptyFile(it.File) {
			b.absent(p, dst, loc)
			return
		}
		if it.File == nil {
			b.errs = append(b.errs, uploadExpected(loc, it.Value))
			return
		}
		dst.Set(reflect.ValueOf(it.File))
	case fileUploads:
		var files []*datastructures.UploadFile
		var bad []schema.ErrorDetail
		for _, it := range form.GetList(p.Alias) {
			if isEmptyFile(it.File) {
				continue
			}
			if it.File == nil {
				e := uploadExpected(append(slices.Clone(loc), len(files)+len(bad)), it.Value)
				bad = append(bad, e)
				continue
			}
			files = append(files, it.File)
		}
		switch {
		case len(files)+len(bad) == 0:
			b.absent(p, dst, loc)
		case len(bad) > 0:
			b.errs = append(b.errs, bad...)
		default:
			sv := reflect.ValueOf(files)
			if dst.Kind() == reflect.Pointer {
				ptr := reflect.New(dst.Type().Elem())
				ptr.Elem().Set(sv)
				dst.Set(ptr)
			} else {
				dst.Set(sv)
			}
		}
	case fileBytes:
		it, ok := form.Get(p.Alias)
		if !ok || (it.File == nil && it.Value == "") || isEmptyFile(it.File) {
			b.absent(p, dst, loc)
			return
		}
		b.decode(p, dst, formBytesInput(it), loc)
	case fileBytesList:
		var in []any
		for _, it := range form.GetList(p.Alias) {
			if isEmptyFile(it.File) {
				continue
			}
			in = append(in, formBytesInput(it))
		}
		if len(in) == 0 {
			b.absent(p, dst, loc)
			return
		}
		b.decode(p, dst, in, loc)
	}
}

// formBytesInput is the value a bytes parameter validates for a form item: the
// file's contents, or the text.
func formBytesInput(it datastructures.FormItem) any {
	if it.File == nil {
		return it.Value
	}
	data, err := it.File.ReadAll()
	if err != nil {
		return it.File // not bytes: reported as a type error
	}
	return data
}
