package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"

	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

type part struct{ name, filename, content, ctype string }

func multipartBody(parts ...part) (string, string) {
	var b strings.Builder
	for _, p := range parts {
		fmt.Fprintf(&b, "--B\r\nContent-Disposition: form-data; name=%q", p.name)
		if p.filename != "" || p.ctype != "" {
			fmt.Fprintf(&b, "; filename=%q", p.filename)
		}
		b.WriteString("\r\n")
		if p.ctype != "" {
			fmt.Fprintf(&b, "Content-Type: %s\r\n", p.ctype)
		}
		b.WriteString("\r\n" + p.content + "\r\n")
	}
	b.WriteString("--B--\r\n")
	return "multipart/form-data; boundary=B", b.String()
}

func upload(t *testing.T, tutorial, target string, parts ...part) (int, map[string]any) {
	t.Helper()
	ct, body := multipartBody(parts...)
	rec := fastapitest.New(t, tutorials[tutorial]()).Post(target, fastapitest.Body([]byte(body), ct))
	var got map[string]any
	rec.JSON(&got)
	return rec.StatusCode, got
}

// test_tutorial/test_request_files/test_tutorial001 of FastAPI.
func TestPostFiles(t *testing.T) {
	code, got := upload(t, "001", "/files/", part{"file", "test.txt", "<file content>", "text/plain"})
	if code != 200 || got["file_size"] != float64(14) {
		t.Fatalf("= %d %v", code, got)
	}
	code, got = upload(t, "001", "/uploadfile/", part{"file", "test.txt", "<file content>", "text/plain"})
	if code != 200 || got["filename"] != "test.txt" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestPostFilesRequired(t *testing.T) {
	for _, target := range []string{"/files/", "/uploadfile/"} {
		code, got := upload(t, "001", target)
		if code != 422 {
			t.Fatalf("%s = %d %v", target, code, got)
		}
		e := got["detail"].([]any)[0].(map[string]any)
		if e["type"] != "missing" || e["loc"].([]any)[1] != "file" || e["input"] != nil {
			t.Errorf("%s: detail = %v", target, e)
		}
	}
	// A text field where a file is expected: UploadFile says so, bytes accepts it.
	code, got := upload(t, "001", "/uploadfile/", part{name: "file", content: "plain"})
	if code != 422 || got["detail"].([]any)[0].(map[string]any)["msg"] != "Value error, Expected UploadFile, received: <class 'str'>" {
		t.Errorf("text for UploadFile = %d %v", code, got)
	}
	if code, got := upload(t, "001", "/files/", part{name: "file", content: "plain"}); code != 200 || got["file_size"] != float64(5) {
		t.Errorf("text for bytes = %d %v", code, got)
	}
}

// test_tutorial001_02: the file is optional, and an empty file input (what a
// browser sends when nothing was chosen) is "no file".
func TestOptionalFiles(t *testing.T) {
	code, got := upload(t, "001_02", "/files/")
	if code != 200 || got["message"] != "No file sent" {
		t.Fatalf("= %d %v", code, got)
	}
	code, got = upload(t, "001_02", "/uploadfile/", part{"file", "", "", "application/octet-stream"})
	if code != 200 || got["message"] != "No upload file sent" {
		t.Fatalf("empty input = %d %v", code, got)
	}
	code, got = upload(t, "001_02", "/uploadfile/", part{"file", "a.txt", "x", "text/plain"})
	if code != 200 || got["filename"] != "a.txt" {
		t.Fatalf("= %d %v", code, got)
	}
}

func TestMetadata001_03(t *testing.T) {
	code, got := upload(t, "001_03", "/files/", part{"file", "test.txt", "abc", "text/plain"})
	if code != 200 || got["file_size"] != float64(3) {
		t.Fatalf("= %d %v", code, got)
	}
}

// test_tutorial002: several files in one field.
func TestMultipleFiles(t *testing.T) {
	files := []part{{"files", "a.txt", "1", "text/plain"}, {"files", "b.txt", "22", "text/plain"}}
	code, got := upload(t, "002", "/files/", files...)
	if code != 200 || fmt.Sprint(got["file_sizes"]) != "[1 2]" {
		t.Fatalf("= %d %v", code, got)
	}
	code, got = upload(t, "002", "/uploadfiles/", files...)
	if code != 200 || fmt.Sprint(got["filenames"]) != "[a.txt b.txt]" {
		t.Fatalf("= %d %v", code, got)
	}
	if code, _ := upload(t, "002", "/uploadfiles/"); code != 422 {
		t.Errorf("no files = %d", code)
	}
}

// The client chooses the file name: only its last element is ever used.
func TestSaveUploadSanitizesTheFileName(t *testing.T) {
	dir := t.TempDir()
	app := saveApp(dir)
	send := func(name string) (int, string) {
		ct, body := multipartBody(part{"file", name, "data", "text/plain"})
		rec := fastapitest.New(t, app).Post("/save/", fastapitest.Body([]byte(body), ct))
		return rec.StatusCode, rec.Text()
	}
	for name, want := range map[string]string{
		"../../etc/passwd": "passwd", `..\..\boot.ini`: "boot.ini", "/abs/path.txt": "path.txt", "plain.txt": "plain.txt",
	} {
		if code, body := send(name); code != 200 || body != `{"saved":"`+want+`"}` {
			t.Errorf("%q: = %d %s", name, code, body)
		}
		if b, err := os.ReadFile(filepath.Join(dir, want)); err != nil || string(b) != "data" {
			t.Errorf("%q: %q, %v", name, b, err)
		}
	}
	// Nothing was written outside dir, and names that are no name are refused.
	if code, _ := send("plain.txt"); code != 400 {
		t.Errorf("overwriting an existing file = %d", code)
	}
	for _, name := range []string{"..", "dir/", "x/.."} {
		if code, _ := send(name); code != 400 {
			t.Errorf("%q = %d", name, code)
		}
	}
}

// TestGolden replays compat/cases/request-files/* against the real FastAPI's answers
// (status, headers, body and /openapi.json).
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "request-files", tutorials, nil)
}
