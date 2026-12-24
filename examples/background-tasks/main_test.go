package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "background-tasks")
	if err != nil {
		panic(err)
	}
	logPath = filepath.Join(dir, "log.txt")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// TestGolden replays compat/cases/background-tasks/* (the requests of
// FastAPI's tests/test_tutorial/test_background_tasks plus edge cases) and compares
// status, headers, body and /openapi.json with what the real FastAPI answered.
func TestGolden(t *testing.T) {
	t.Parallel()
	golden.RunPage(t, "../../compat", "background-tasks", tutorials, nil)
}

func readLog(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// FastAPI's test_tutorial001: the task has run when the client call returns (the test
// client waits for the background tasks, as Starlette's does).
//
//docs:start test-notification
func TestTutorial001WritesTheNotification(t *testing.T) {
	os.Remove(logPath)
	c := fastapitest.New(t, tutorial001())
	resp := c.Post("/send-notification/foo@example.com")
	if resp.StatusCode != 200 || resp.Text() != `{"message":"Notification sent in the background"}` {
		t.Fatalf("= %d %s", resp.StatusCode, resp.Text())
	}
	if got := readLog(t); got != "notification for foo@example.com: some notification" {
		t.Fatalf("log = %q", got)
	}
}

//docs:end test-notification

// FastAPI's test_tutorial002: the dependency's task runs first, then the function's.
//
//docs:start test-order
func TestTutorial002TasksRunInOrder(t *testing.T) {
	os.Remove(logPath)
	c := fastapitest.New(t, tutorial002())
	if resp := c.Post("/send-notification/foo@example.com?q=query"); resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := readLog(t); got != "found query: query\nmessage to foo@example.com\n" {
		t.Fatalf("log = %q", got)
	}
}

//docs:end test-order

// With a real server: Shutdown waits for the task that is still running (or queued) when
// the response is complete.
//
//docs:start test-shutdown
func TestTaskRunsAfterTheResponseAndShutdownWaits(t *testing.T) {
	os.Remove(logPath)
	app := tutorial001()
	srv := httptest.NewServer(app)
	defer srv.Close()
	resp, err := http.Post(srv.URL+"/send-notification/a@b.c", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := app.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	if got := readLog(t); got != "notification for a@b.c: some notification" {
		t.Fatalf("log = %q", got)
	}
}

//docs:end test-shutdown
