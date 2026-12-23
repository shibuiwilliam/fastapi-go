package fastapitest_test

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// bodyEcho reports what a server would see of the body.
func bodyEcho() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		out := map[string]any{
			"contentType": r.Header.Get("Content-Type"),
			"contentLen":  r.ContentLength,
			"headerLen":   r.Header.Get("Content-Length"),
			"auth":        r.Header.Get("Authorization"),
			"body":        string(b),
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	})
}

type bodySeen struct {
	ContentType string `json:"contentType"`
	ContentLen  int64  `json:"contentLen"`
	HeaderLen   string `json:"headerLen"`
	Auth        string `json:"auth"`
	Body        string `json:"body"`
}

func send(t *testing.T, opts ...fastapitest.RequestOption) bodySeen {
	t.Helper()
	var s bodySeen
	fastapitest.New(t, bodyEcho()).Post("/", opts...).AssertStatus(200).JSON(&s)
	return s
}

func TestJSONBody(t *testing.T) {
	t.Parallel()
	s := send(t, fastapitest.JSON(map[string]any{"name": "<Foo & Bar>", "price": 1.5, "tags": []string{"a", "é"}}))
	if s.ContentType != "application/json" {
		t.Errorf("Content-Type = %q", s.ContentType)
	}
	// Compact separators and no HTML escaping, as httpx's json=.
	const want = `{"name":"<Foo & Bar>","price":1.5,"tags":["a","é"]}`
	if s.Body != want {
		t.Errorf("body = %s, want %s", s.Body, want)
	}
	if s.ContentLen != int64(len(want)) || s.HeaderLen != strconv.Itoa(len(want)) {
		t.Errorf("Content-Length = %d / %q", s.ContentLen, s.HeaderLen)
	}
}

func TestJSONBodyOfNil(t *testing.T) {
	t.Parallel()
	if s := send(t, fastapitest.JSON(nil)); s.Body != "null" {
		t.Fatalf("body = %q, want null", s.Body)
	}
}

func TestJSONBodyUnmarshalableFailsTheTest(t *testing.T) {
	t.Parallel()
	mustFail(t, "JSON", func(ft *fakeTB) {
		fastapitest.New(ft, bodyEcho()).Post("/", fastapitest.JSON(make(chan int)))
	})
}

func TestFormBody(t *testing.T) {
	t.Parallel()
	s := send(t, fastapitest.Form("username", "johndoe"), fastapitest.Form("password", "a b&c"), fastapitest.Form("tag", "x"), fastapitest.Form("tag", "y"))
	if s.ContentType != "application/x-www-form-urlencoded" {
		t.Errorf("Content-Type = %q", s.ContentType)
	}
	if s.Body != "username=johndoe&password=a+b%26c&tag=x&tag=y" {
		t.Errorf("body = %q", s.Body)
	}
	v, err := url.ParseQuery(s.Body)
	if err != nil || v.Get("password") != "a b&c" {
		t.Errorf("parsed = %v %v", v, err)
	}
}

func TestMultipartBody(t *testing.T) {
	t.Parallel()
	s := send(t,
		fastapitest.Form("note", "hello"),
		fastapitest.File("upload", "a.txt", []byte("file one"), "text/plain"),
		fastapitest.File("upload", `we"ird.png`, []byte("PNGDATA"), ""),
		fastapitest.File("other", "no-type", []byte("x"), ""))
	mt, params, err := mime.ParseMediaType(s.ContentType)
	if err != nil || mt != "multipart/form-data" || params["boundary"] == "" {
		t.Fatalf("Content-Type = %q (%v)", s.ContentType, err)
	}
	mr := multipart.NewReader(strings.NewReader(s.Body), params["boundary"])
	type part struct{ name, file, ctype, data string }
	var got []part
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		got = append(got, part{p.FormName(), p.FileName(), p.Header.Get("Content-Type"), string(b)})
	}
	want := []part{
		{"note", "", "", "hello"}, // data fields come first, as in httpx
		{"upload", "a.txt", "text/plain", "file one"},
		{"upload", `we%22ird.png`, "image/png", "PNGDATA"}, // the type is guessed; a quote is %22 as in httpx
		{"other", "no-type", "application/octet-stream", "x"},
	}
	if len(got) != len(want) {
		t.Fatalf("parts = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("part %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestRawBody(t *testing.T) {
	t.Parallel()
	s := send(t, fastapitest.Body([]byte("raw bytes"), "application/octet-stream"))
	if s.Body != "raw bytes" || s.ContentType != "application/octet-stream" {
		t.Errorf("= %+v", s)
	}
	if s := send(t, fastapitest.Body([]byte("x"), "")); s.ContentType != "" {
		t.Errorf("an empty content type sends no header: %q", s.ContentType)
	}
}

func TestBasicAuth(t *testing.T) {
	t.Parallel()
	// RFC 7617 example.
	if s := send(t, fastapitest.BasicAuth("Aladdin", "open sesame")); s.Auth != "Basic QWxhZGRpbjpvcGVuIHNlc2FtZQ==" {
		t.Errorf("Authorization = %q", s.Auth)
	}
	c := fastapitest.New(t, bodyEcho(), fastapitest.BasicAuth("u", "p"))
	var s bodySeen
	c.Get("/").JSON(&s)
	if s.Auth != "Basic dTpw" {
		t.Errorf("client default auth = %q", s.Auth)
	}
	c.Get("/", fastapitest.BasicAuth("a", "b")).JSON(&s)
	if s.Auth != "Basic YTpi" {
		t.Errorf("request auth must replace the default: %q", s.Auth)
	}
}

func TestConflictingBodiesFailTheTest(t *testing.T) {
	t.Parallel()
	for name, opts := range map[string][]fastapitest.RequestOption{
		"json and form":   {fastapitest.JSON(1), fastapitest.Form("a", "b")},
		"json and body":   {fastapitest.JSON(1), fastapitest.Body(nil, "")},
		"form and body":   {fastapitest.Form("a", "b"), fastapitest.Body(nil, "")},
		"file and body":   {fastapitest.File("f", "f", nil, ""), fastapitest.Body(nil, "")},
		"two json bodies": {fastapitest.JSON(1), fastapitest.JSON(2)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mustFail(t, "body", func(ft *fakeTB) { fastapitest.New(ft, bodyEcho()).Post("/", opts...) })
		})
	}
}

func TestCustomContentTypeHeaderWins(t *testing.T) {
	t.Parallel()
	s := send(t, fastapitest.JSON(map[string]int{"a": 1}), fastapitest.Header("Content-Type", "application/vnd.api+json"))
	if s.ContentType != "application/vnd.api+json" {
		t.Fatalf("Content-Type = %q", s.ContentType)
	}
}
