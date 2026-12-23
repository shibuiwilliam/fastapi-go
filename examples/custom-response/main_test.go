package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
)

// video is the content of large-video-file.mp4, the same bytes that
// compat/python/gen.py wrote for FastAPI.
var video = bytes.Repeat([]byte("0123456789abcdef"), 200)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "custom-response")
	if err != nil {
		panic(err)
	}
	someFilePath = filepath.Join(dir, "large-video-file.mp4")
	if err := os.WriteFile(someFilePath, video, 0o644); err != nil {
		panic(err)
	}
	mtime := time.Unix(1700000000, 0)
	_ = os.Chtimes(someFilePath, mtime, mtime)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// TestGolden replays compat/cases/custom-response/* (the requests of FastAPI's
// tests/test_tutorial/test_custom_response plus edge cases) and compares status,
// headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "custom-response", tutorials, nil)
}
