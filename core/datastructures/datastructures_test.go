package datastructures

import (
	"net/http"
	"net/url"
	"reflect"
	"testing"
)

// Expected values are taken from Starlette's tests/test_datastructures.py.

func TestHeaders(t *testing.T) {
	t.Parallel()
	h := NewHeaders(KeyValue{"a", "123"}, KeyValue{"a", "456"}, KeyValue{"b", "789"})
	for _, k := range []string{"a", "A", "b", "B"} {
		if !h.Has(k) {
			t.Errorf("Has(%q) = false", k)
		}
	}
	if h.Has("c") {
		t.Error(`Has("c") = true`)
	}
	if v, ok := h.Get("a"); !ok || v != "123" {
		t.Errorf(`Get("a") = %q, %v; want the first value "123"`, v, ok)
	}
	if v, ok := h.Get("A"); !ok || v != "123" {
		t.Errorf(`Get("A") = %q, %v`, v, ok)
	}
	if v, ok := h.Get("nope"); ok || v != "" {
		t.Errorf(`Get("nope") = %q, %v`, v, ok)
	}
	if got := h.GetList("a"); !reflect.DeepEqual(got, []string{"123", "456"}) {
		t.Errorf("GetList = %q", got)
	}
	if got := h.GetList("A"); !reflect.DeepEqual(got, []string{"123", "456"}) {
		t.Errorf("GetList(A) = %q", got)
	}
	if got := h.GetList("zzz"); len(got) != 0 {
		t.Errorf("GetList(zzz) = %q", got)
	}
	if got := h.Keys(); !reflect.DeepEqual(got, []string{"a", "a", "b"}) {
		t.Errorf("Keys = %q", got)
	}
	if got := h.Values(); !reflect.DeepEqual(got, []string{"123", "456", "789"}) {
		t.Errorf("Values = %q", got)
	}
	wantItems := []KeyValue{{"a", "123"}, {"a", "456"}, {"b", "789"}}
	if got := h.Items(); !reflect.DeepEqual(got, wantItems) {
		t.Errorf("Items = %v", got)
	}
	if h.Len() != 3 {
		t.Errorf("Len = %d", h.Len())
	}
	if got := h.Map(); !reflect.DeepEqual(got, map[string]string{"a": "123", "b": "789"}) {
		t.Errorf("Map = %v", got)
	}
	// Equality compares the sorted lists.
	if !h.Equal(NewHeaders(KeyValue{"a", "123"}, KeyValue{"b", "789"}, KeyValue{"a", "456"})) {
		t.Error("equal headers reported unequal")
	}
	if h.Equal(NewHeaders(KeyValue{"a", "123"}, KeyValue{"b", "789"})) {
		t.Error("different headers reported equal")
	}

	// Names are lower-cased on construction.
	h2 := NewHeaders(KeyValue{"A", "123"}, KeyValue{"B", "789"})
	if v, _ := h2.Get("a"); v != "123" {
		t.Errorf("got %q", v)
	}
	if got := h2.Keys(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("Keys = %q", got)
	}

	var zero Headers
	if zero.Has("a") || zero.Len() != 0 || len(zero.Items()) != 0 {
		t.Error("zero Headers must be empty")
	}
}

func TestHeadersFromHTTP(t *testing.T) {
	t.Parallel()
	hh := http.Header{}
	hh.Add("Content-Type", "text/html")
	hh.Add("Accept", "a")
	hh.Add("Accept", "b")
	// A value with bytes >= 0x80 is decoded as latin-1 like Starlette does: the
	// two UTF-8 bytes of e-acute become two characters.
	hh.Add("X-Name", "\xc3\xa9")
	h := HeadersFromHTTP(hh)
	if got := h.GetList("accept"); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("accept = %q", got)
	}
	if v, _ := h.Get("content-type"); v != "text/html" {
		t.Errorf("content-type = %q", v)
	}
	if v, _ := h.Get("x-name"); v != "Ã©" {
		t.Errorf("x-name = %q, want latin-1 decoding", v)
	}
	// Deterministic order: sorted by name.
	if got := h.Keys(); !reflect.DeepEqual(got, []string{"accept", "accept", "content-type", "x-name"}) {
		t.Errorf("Keys = %q", got)
	}
}

func TestQueryParams(t *testing.T) {
	t.Parallel()
	q := ParseQueryParams("a=123&a=456&b=789")
	if !q.Has("a") || q.Has("A") || q.Has("c") {
		t.Error("Has is case sensitive")
	}
	if v, ok := q.Get("a"); !ok || v != "456" {
		t.Errorf(`Get("a") = %q, %v; want the last value "456"`, v, ok)
	}
	if v, ok := q.Get("nope"); ok || v != "" {
		t.Errorf(`Get("nope") = %q, %v`, v, ok)
	}
	if got := q.GetList("a"); !reflect.DeepEqual(got, []string{"123", "456"}) {
		t.Errorf("GetList = %q", got)
	}
	if got := q.Keys(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("Keys = %q", got)
	}
	if got := q.Values(); !reflect.DeepEqual(got, []string{"456", "789"}) {
		t.Errorf("Values = %q", got)
	}
	if got := q.Items(); !reflect.DeepEqual(got, []KeyValue{{"a", "456"}, {"b", "789"}}) {
		t.Errorf("Items = %v", got)
	}
	if got := q.MultiItems(); !reflect.DeepEqual(got, []KeyValue{{"a", "123"}, {"a", "456"}, {"b", "789"}}) {
		t.Errorf("MultiItems = %v", got)
	}
	if q.Len() != 2 {
		t.Errorf("Len = %d, want 2 (distinct keys)", q.Len())
	}
	if q.String() != "a=123&a=456&b=789" {
		t.Errorf("String = %q", q.String())
	}
	if got := q.URLValues(); !reflect.DeepEqual(got, url.Values{"a": {"123", "456"}, "b": {"789"}}) {
		t.Errorf("URLValues = %v", got)
	}

	a := QueryParamsFromValues(url.Values{"a": {"123"}, "b": {"456"}})
	if !a.Equal(NewQueryParams(KeyValue{"a", "123"}, KeyValue{"b", "456"})) {
		t.Error("from values != from pairs")
	}
	if !a.Equal(ParseQueryParams("a=123&b=456")) || !a.Equal(ParseQueryParams("b=456&a=123")) {
		t.Error("order of different keys must not matter")
	}
	var zero QueryParams
	if !zero.Equal(NewQueryParams()) {
		t.Error("empty params must be equal")
	}
	// The order of values within one key matters.
	if NewQueryParams(KeyValue{"a", "1"}, KeyValue{"a", "2"}).Equal(NewQueryParams(KeyValue{"a", "2"}, KeyValue{"a", "1"})) {
		t.Error("value order within a key must matter")
	}
}

func TestQueryParamsBlankValues(t *testing.T) {
	t.Parallel()
	q := ParseQueryParams("a=123&abc&def&b=456")
	for _, k := range []string{"a", "abc", "def", "b"} {
		if !q.Has(k) {
			t.Errorf("Has(%q) = false", k)
		}
	}
	if v, ok := q.Get("abc"); !ok || v != "" {
		t.Errorf(`Get("abc") = %q, %v`, v, ok)
	}
	if v, _ := q.Get("a"); len(v) != 3 {
		t.Errorf(`Get("a") = %q`, v)
	}
	if got := q.Keys(); !reflect.DeepEqual(got, []string{"a", "abc", "def", "b"}) {
		t.Errorf("Keys = %q", got)
	}
}

func TestQueryParamsDecoding(t *testing.T) {
	t.Parallel()
	q := ParseQueryParams("q=hello%20world&r=a+b&bad=%ZZ&u=%FF&k%20ey=1")
	for k, want := range map[string]string{"q": "hello world", "r": "a b", "bad": "%ZZ", "u": "�", "k ey": "1"} {
		if v, _ := q.Get(k); v != want {
			t.Errorf("Get(%q) = %q, want %q", k, v, want)
		}
	}
	if got := NewQueryParams(KeyValue{"a b", "c&d=e"}, KeyValue{"x", "é"}).String(); got != "a+b=c%26d%3De&x=%C3%A9" {
		t.Errorf("String = %q", got)
	}
}

func TestFormData(t *testing.T) {
	t.Parallel()
	upload := NewUploadFile("file", nil)
	if _, err := upload.Write([]byte("data")); err != nil {
		t.Fatal(err)
	}
	form := NewFormData(
		FormItem{Key: "a", Value: "123"},
		FormItem{Key: "a", Value: "456"},
		FormItem{Key: "b", File: upload},
	)
	if !form.Has("a") || form.Has("A") || form.Has("c") {
		t.Error("Has")
	}
	if v, ok := form.Value("a"); !ok || v != "456" {
		t.Errorf(`Value("a") = %q, %v; want the last value`, v, ok)
	}
	if v, ok := form.Value("b"); ok {
		t.Errorf(`Value("b") = %q, true; a file is not a text value`, v)
	}
	if got := form.Values("a"); !reflect.DeepEqual(got, []string{"123", "456"}) {
		t.Errorf("Values = %q", got)
	}
	if f, ok := form.File("b"); !ok || f != upload {
		t.Errorf("File(b) = %v, %v", f, ok)
	}
	if _, ok := form.File("a"); ok {
		t.Error(`File("a") must not match a text value`)
	}
	if got := form.Files("b"); len(got) != 1 || got[0] != upload {
		t.Errorf("Files = %v", got)
	}
	if got := form.Keys(); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("Keys = %q", got)
	}
	if form.Len() != 2 {
		t.Errorf("Len = %d", form.Len())
	}
	if it, ok := form.Get("a"); !ok || it.Value != "456" || it.File != nil {
		t.Errorf("Get(a) = %+v, %v", it, ok)
	}
	if got := form.GetList("a"); len(got) != 2 || got[0].Value != "123" {
		t.Errorf("GetList = %v", got)
	}
	if got := form.Items(); len(got) != 3 {
		t.Errorf("Items = %v", got)
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := upload.Read(make([]byte, 1)); err == nil {
		t.Error("Close must close the uploaded files")
	}
	// Close is idempotent.
	if err := form.Close(); err != nil {
		t.Errorf("second Close: %v", err)
	}

	var empty *FormData
	if empty.Has("x") || empty.Len() != 0 {
		t.Error("nil FormData must be empty")
	}
}

func TestFormDataEqual(t *testing.T) {
	t.Parallel()
	fa, fb := NewUploadFile("a.txt", nil), NewUploadFile("b.txt", nil)
	form := NewFormData(FormItem{Key: "files", File: fa}, FormItem{Key: "files", File: fb}, FormItem{Key: "name", Value: "x"})
	if !form.Equal(NewFormData(form.Items()...)) {
		t.Error("copy must be equal")
	}
	if !form.Equal(NewFormData(FormItem{Key: "name", Value: "x"}, FormItem{Key: "files", File: fa}, FormItem{Key: "files", File: fb})) {
		t.Error("order across keys must not matter")
	}
	if form.Equal(NewFormData(FormItem{Key: "files", File: fb}, FormItem{Key: "files", File: fa}, FormItem{Key: "name", Value: "x"})) {
		t.Error("order within a key must matter")
	}
}

func TestState(t *testing.T) {
	t.Parallel()
	s := State{"old": "foo"}
	c := s.Clone()
	c["new"] = "value"
	if _, ok := s["new"]; ok {
		t.Error("Clone must be a copy")
	}
	if c["old"] != "foo" || c["new"] != "value" {
		t.Errorf("clone = %v", c)
	}
	var nilState State
	if got := nilState.Clone(); got == nil {
		t.Error("Clone of nil must return a usable map")
	}
}

func TestAddressString(t *testing.T) {
	t.Parallel()
	if got := (Address{"client", 42}).String(); got != "client:42" {
		t.Errorf("got %q", got)
	}
	if got := (Address{"::1", 80}).String(); got != "[::1]:80" {
		t.Errorf("got %q", got)
	}
	if got := (Address{}).String(); got != "" {
		t.Errorf("got %q", got)
	}
}

func BenchmarkHeadersGet(b *testing.B) {
	hh := http.Header{}
	for _, k := range []string{"Accept", "Accept-Encoding", "Accept-Language", "Cache-Control", "Connection", "Content-Length", "Content-Type", "Cookie", "User-Agent", "X-Request-Id", "X-Token"} {
		hh.Set(k, "value")
	}
	h := HeadersFromHTTP(hh)
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := h.Get("x-token"); !ok {
			b.Fatal("missing")
		}
		if _, ok := h.Get("X-Token"); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkHeadersFromHTTP(b *testing.B) {
	hh := http.Header{}
	for _, k := range []string{"Accept", "Accept-Encoding", "Accept-Language", "Cache-Control", "Connection", "Content-Length", "Content-Type", "Cookie", "User-Agent", "X-Request-Id", "X-Token"} {
		hh.Set(k, "value")
	}
	b.ReportAllocs()
	for b.Loop() {
		_ = HeadersFromHTTP(hh)
	}
}

func BenchmarkQueryParamsGet(b *testing.B) {
	q := ParseQueryParams("a=1&b=2&c=3&d=4&e=5&f=6&g=7&h=8")
	b.ReportAllocs()
	for b.Loop() {
		if _, ok := q.Get("h"); !ok {
			b.Fatal("missing")
		}
		if _, ok := q.Get("a"); !ok {
			b.Fatal("missing")
		}
	}
}

func BenchmarkParseQueryParams(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		_ = ParseQueryParams("a=1&b=hello%20world&c=3&d=4&e=5&e=6")
	}
}

func TestFormDataOfTakesTheSlice(t *testing.T) {
	t.Parallel()
	items := make([]FormItem, 0, 40)
	for i := range 40 {
		items = append(items, FormItem{Key: "k" + string(rune('a'+i%5)), Value: string(rune('A' + i%26))})
	}
	f := FormDataOf(items)
	if v, ok := f.Value("ka"); !ok || v != string(rune('A'+35%26)) {
		t.Errorf("last value of ka = %q, %v", v, ok)
	}
	if got := len(f.Values("kb")); got != 8 {
		t.Errorf("kb values = %d", got)
	}
	if f.Len() != 5 || len(FormItems(f)) != 40 {
		t.Errorf("Len = %d, items = %d", f.Len(), len(FormItems(f)))
	}
	// The same behaviour as NewFormData, which copies.
	g := NewFormData(items...)
	if !f.Equal(g) {
		t.Error("FormDataOf and NewFormData differ")
	}
}
