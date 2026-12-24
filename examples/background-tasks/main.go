// Command background-tasks ports the FastAPI tutorial page "Background Tasks"
// (docs/en/tutorial/background-tasks.md, docs_src/background_tasks/tutorial00x.py).
//
// A *BackgroundTasks field in the input struct receives the task list of the request,
// which the handler and all its dependencies share. The tasks run one after the other
// after the response has been sent, with a context that the end of the request does
// not cancel; App.Shutdown waits for them.
//
//	go run ./examples/background-tasks
package main

import (
	"context"
	"fmt"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// logPath is the file the tasks write to ("log.txt" in the tutorial). The tests
// point it at a temporary file.
//
//docs:start log-path
var logPath = "log.txt"

//docs:end log-path

// writeNotification is
//
//	def write_notification(email: str, message=""):
//	    with open("log.txt", mode="w") as email_file:
//	        content = f"notification for {email}: {message}"
//	        email_file.write(content)
//
//docs:start write-notification
func writeNotification(email, message string) error {
	return os.WriteFile(logPath, []byte(fmt.Sprintf("notification for %s: %s", email, message)), 0o644)
}

//docs:end write-notification

type message struct {
	Message string `json:"message"`
}

// tutorial001: one task, added by the path operation function.
//
//docs:start tutorial001
func tutorial001() *fastapi.App {
	app := fastapi.New()
	fastapi.Post(app, "/send-notification/{email}", func(ctx context.Context, in struct {
		Email           string `path:"email"`
		BackgroundTasks *fastapi.BackgroundTasks
	}) (any, error) {
		in.BackgroundTasks.AddTask(func(context.Context) error {
			return writeNotification(in.Email, "some notification")
		})
		return message{"Notification sent in the background"}, nil
	}, fastapi.Name("send_notification"))
	return app
}

//docs:end tutorial001

// writeLog is
//
//	def write_log(message: str):
//	    with open("log.txt", mode="a") as log:
//	        log.write(message)
//
//docs:start write-log
func writeLog(msg string) error {
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString(msg)
	return err
}

//docs:end write-log

// query is what get_query returns: the q parameter, None when it is missing.
type query struct{ Q *string }

// tutorial002: the dependency get_query adds a task, and so does the path operation
// function; both use the same BackgroundTasks, and the tasks run in the order they
// were added (the dependency's first).
//
//docs:start tutorial002
func tutorial002() *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, func(ctx context.Context, in struct {
		BackgroundTasks *fastapi.BackgroundTasks
		Q               *string `query:"q"`
	}) (query, error) {
		if in.Q != nil && *in.Q != "" {
			msg := fmt.Sprintf("found query: %s\n", *in.Q)
			in.BackgroundTasks.AddTask(func(context.Context) error { return writeLog(msg) })
		}
		return query{in.Q}, nil
	})
	fastapi.Post(app, "/send-notification/{email}", func(ctx context.Context, in struct {
		Email           string `path:"email"`
		BackgroundTasks *fastapi.BackgroundTasks
		Q               query `depends:""`
	}) (any, error) {
		msg := fmt.Sprintf("message to %s\n", in.Email)
		in.BackgroundTasks.AddTask(func(context.Context) error { return writeLog(msg) })
		return message{"Message sent"}, nil
	}, fastapi.Name("send_notification"))
	return app
}

//docs:end tutorial002

var tutorials = map[string]func() *fastapi.App{"001": tutorial001, "002": tutorial002}

func main() {
	uvicorn.Main(tutorial002())
}
