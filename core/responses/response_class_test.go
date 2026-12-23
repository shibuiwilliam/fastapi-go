package responses

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// RedirectResponse and FileResponse as response classes (FastAPI: response_class=
// RedirectResponse / FileResponse): the handler returns the URL or the path.
func TestRedirectAndFileResponseClasses(t *testing.T) {
	t.Parallel()
	rc := RedirectResponse{}.ResponseClass()
	if rc.StatusCode != http.StatusTemporaryRedirect || rc.MediaType != "" || rc.Render == nil {
		t.Fatalf("RedirectResponse class = %+v", rc)
	}
	for _, tc := range []struct {
		status int
		want   int
	}{{0, 307}, {302, 302}} {
		r, err := rc.Render(tc.status, "/x y")
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		if err := r.WriteResponse(rec, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
			t.Fatal(err)
		}
		if rec.Code != tc.want || rec.Header().Get("Location") != "/x%20y" {
			t.Errorf("status %d: got %d %q", tc.status, rec.Code, rec.Header().Get("Location"))
		}
	}
	if _, err := rc.Render(0, 42); err == nil {
		t.Error("a non-string URL must be an error")
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	fc := FileResponse{}.ResponseClass()
	if fc.StatusCode != 0 || fc.MediaType != "" || fc.Render == nil {
		t.Fatalf("FileResponse class = %+v", fc)
	}
	r, err := fc.Render(0, path)
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := r.WriteResponse(rec, httptest.NewRequest(http.MethodGet, "/", nil)); err != nil {
		t.Fatal(err)
	}
	if rec.Code != 200 || rec.Body.String() != "hello" {
		t.Errorf("file: %d %q", rec.Code, rec.Body.String())
	}
	if _, err := fc.Render(0, nil); err == nil {
		t.Error("a non-string path must be an error")
	}
}
