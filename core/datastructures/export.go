package datastructures

import (
	"net/http"
	"net/textproto"
	"os"
	"slices"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/internal/urlx"
)

// This file holds the identifiers that the framework's own packages (core)
// need from the unexported state of this package. Each one is marked
// //fastapi:internal: it is not part of the public API and may change at any
// time. The public types get no extra methods for this, because the root
// package re-exports them as aliases.

// HeaderItems returns the pairs of h, lower case names, without copying them.
// The caller must not modify the result. [Headers.Items] returns a copy.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func HeaderItems(h Headers) []KeyValue { return h.items }

// QueryItems returns the pairs of q in order, without copying them. The caller
// must not modify the result. [QueryParams.MultiItems] returns a copy.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func QueryItems(q QueryParams) []KeyValue { return q.items }

// FormItems returns the items of f in order, without copying them. The caller
// must not modify the result. [FormData.Items] returns a copy.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func FormItems(f *FormData) []FormItem {
	if f == nil {
		return nil
	}
	return f.items
}

// HeadersFromRequest is [HeadersFromHTTP] plus the Host header and the transfer
// encodings that net/http keeps outside the header map. It is what a request's
// headers are built with.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func HeadersFromRequest(host string, h http.Header, transferEncoding []string) Headers {
	n := len(h)
	for _, vs := range h {
		n += len(vs) - 1
	}
	items := make([]KeyValue, 0, n+2)
	if host != "" {
		items = append(items, KeyValue{"host", host})
	}
	start := len(items)
	for k, vs := range h {
		k = lowerHeaderName(k)
		for _, v := range vs {
			items = append(items, KeyValue{k, urlx.Latin1(v)})
		}
	}
	// Stable: values of the same name stay in order. net/http canonicalises the
	// names, so names that differ only in case in a hand-built map are rare.
	slices.SortStableFunc(items[start:], func(a, b KeyValue) int { return strings.Compare(a.Key, b.Key) })
	if len(transferEncoding) > 0 {
		items = append(items, KeyValue{"transfer-encoding", strings.Join(transferEncoding, ", ")})
	}
	return Headers{items: items}
}

// NewURLPath is the constructor of URLPath: it normalizes the path.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func NewURLPath(path, protocol, host string) URLPath {
	return URLPath{Path: normalizeURLPath(path), Protocol: protocol, Host: host}
}

// AdoptUploadFile builds an UploadFile over content that a parser has already
// spooled, without copying it: mem holds the content, or file does when it
// spilled to a temporary file (at most one is set; file must be positioned at
// its start and the UploadFile takes ownership of its descriptor). Close removes
// the temporary file by name unless unlinked says it has none (a Unix temporary
// file that was unlinked at creation). size is the content size and the read position starts at
// 0, as after Starlette's parser seeks to the start of a part.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func AdoptUploadFile(filename string, header textproto.MIMEHeader, size int64, mem []byte, file *os.File, unlinked bool, opts ...UploadFileOption) *UploadFile {
	f := NewUploadFile(filename, header, opts...)
	f.mem, f.file, f.Size, f.unlinked = mem, file, size, unlinked
	return f
}

// FormDataOf builds a FormData that takes ownership of items: the caller must not
// modify the slice afterwards. [NewFormData] copies it.
//
// It is for the framework's own packages and is not part of the public API.
//
//fastapi:internal
func FormDataOf(items []FormItem) *FormData {
	f := &FormData{items: items}
	f.index()
	return f
}
