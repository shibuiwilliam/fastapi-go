package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func multipart(fields ...[4]string) (string, string) {
	var b strings.Builder
	for _, f := range fields { // name, filename, content, content type
		fmt.Fprintf(&b, "--B\r\nContent-Disposition: form-data; name=%q", f[0])
		if f[1] != "" {
			fmt.Fprintf(&b, "; filename=%q", f[1])
		}
		b.WriteString("\r\n")
		if f[3] != "" {
			fmt.Fprintf(&b, "Content-Type: %s\r\n", f[3])
		}
		b.WriteString("\r\n" + f[2] + "\r\n")
	}
	b.WriteString("--B--\r\n")
	return "multipart/form-data; boundary=B", b.String()
}

func post(t *testing.T, app *fastapi.App, fields ...[4]string) (int, map[string]any) {
	t.Helper()
	ct, body := multipart(fields...)
	rec := fastapitest.New(t, app).Post("/files/", fastapitest.Body([]byte(body), ct))
	var got map[string]any
	_ = json.Unmarshal(rec.Body, &got)
	return rec.StatusCode, got
}

// test_tutorial/test_request_forms_and_files/test_tutorial001 of FastAPI.
func TestPostFormsAndFiles(t *testing.T) {
	code, got := post(t, newApp(),
		[4]string{"file", "a.bin", "abcd", "application/octet-stream"},
		[4]string{"fileb", "b.txt", "xy", "text/plain"},
		[4]string{"token", "", "Foo", ""})
	if code != 200 || got["file_size"] != float64(4) || got["token"] != "Foo" || got["fileb_content_type"] != "text/plain" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestMissingParts(t *testing.T) {
	code, got := post(t, newApp())
	if code != 422 || len(got["detail"].([]any)) != 3 {
		t.Fatalf("= %d %v", code, got)
	}
	names := []string{}
	for _, e := range got["detail"].([]any) {
		names = append(names, e.(map[string]any)["loc"].([]any)[1].(string))
	}
	if strings.Join(names, ",") != "file,fileb,token" {
		t.Errorf("order of the errors = %v", names)
	}
}

func TestFormLimits(t *testing.T) {
	// At most 2 files, 3 text fields (token counts as one) and 8 bytes per text field.
	app := newApp(fastapi.MaxFormFiles(2), fastapi.MaxFormFields(3), fastapi.MaxFormPartSize(8))
	base := [][4]string{{"file", "a", "1", ""}, {"fileb", "b", "2", ""}, {"token", "", "t", ""}}
	with := func(extra ...[4]string) [][4]string { return append(append([][4]string{}, base...), extra...) }

	if code, got := post(t, app, base...); code != 200 {
		t.Fatalf("within the limits = %d %v", code, got)
	}
	for _, tc := range []struct {
		name   string
		fields [][4]string
		detail string
	}{
		{"files", with([4]string{"extra", "c", "3", ""}), "Too many files. Maximum number of files is 2."},
		{"fields", with([4]string{"x", "", "1", ""}, [4]string{"y", "", "2", ""}, [4]string{"z", "", "3", ""}), "Too many fields. Maximum number of fields is 3."},
		{"part size", with([4]string{"x", "", "0123456789", ""}), "Part exceeded maximum size of 0KB."},
	} {
		code, got := post(t, app, tc.fields...)
		if code != 400 || got["detail"] != tc.detail {
			t.Errorf("%s: = %d %v", tc.name, code, got)
		}
	}
}

// TestGolden replays compat/cases/request-forms-and-files/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "request-forms-and-files", tutorials, nil)
}
