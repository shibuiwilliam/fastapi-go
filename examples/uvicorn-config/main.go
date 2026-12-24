// Command uvicorn-config runs an app with its own uvicorn.Config instead of the command-line
// flags of uvicorn.Main (docs: Deployment, "Server Settings and Options", "Graceful Shutdown",
// "Limits and Timeouts").
//
// A uvicorn.Config sets the same options as the flags, and the ones that have no flag, such as
// ReadHeaderTimeout. The shutdown settings here are meant for a container platform whose stop
// timeout is 30 seconds (the Kubernetes default terminationGracePeriodSeconds): the server
// keeps accepting connections for 5 seconds so that the load balancer notices the shutdown,
// then waits up to 20 seconds for the requests in flight and the background tasks, and then
// cancels what is left. That is done 25 seconds after the signal, before the platform kills
// the process.
//
//	go run ./examples/uvicorn-config
//	curl -X POST localhost:8000/reports   # a background task starts
//	kill -TERM <pid>                      # the task sees its context end after 25 s at most
//
// The task that /reports starts watches its context, as every background task should: a task
// that ignores it is not waited for after the timeout (and its goroutine is only ended by the
// exit of the process).
package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

type none struct{}

type message struct {
	Message string `json:"message"`
}

// reportDuration is how long the background task works (a variable for the tests).
var reportDuration = time.Minute

// buildReport is a background task that takes a while. It returns when it is done or when its
// context ends: the context is cancelled when the graceful timeout of the server expires, and
// context.Cause says why.
func buildReport(ctx context.Context) error {
	select {
	case <-time.After(reportDuration):
		slog.Info("report built")
		return nil
	case <-ctx.Done():
		if errors.Is(context.Cause(ctx), uvicorn.ErrGracefulTimeout) {
			slog.Warn("report abandoned: the server is shutting down and ran out of time")
		}
		return ctx.Err()
	}
}

func newApp() *fastapi.App {
	app := fastapi.New()
	fastapi.Get(app, "/", func(context.Context, none) (message, error) {
		return message{"Hello World"}, nil
	}, fastapi.Name("read_root"))
	fastapi.Post(app, "/reports", func(_ context.Context, in struct {
		BackgroundTasks *fastapi.BackgroundTasks
	}) (message, error) {
		in.BackgroundTasks.AddTask(buildReport)
		return message{"The report is being built"}, nil
	}, fastapi.Name("create_report"), fastapi.Status(202))
	return app
}

//docs:start config

// config is the server configuration of this program. The shutdown times add up to less
// than the 30 seconds that the platform gives a container to stop.
func config() uvicorn.Config {
	return uvicorn.Config{
		Host: "0.0.0.0",
		Port: 8000,

		// Graceful shutdown: keep accepting connections for 5 s (every response says
		// Connection: close), then wait up to 20 s for the requests and the background
		// tasks, then cancel what is left.
		TimeoutLameDuck:         5 * time.Second,
		TimeoutGracefulShutdown: 20 * time.Second,

		// A client that has not sent its request headers within 5 s is cut off
		// (the default is 10 s; there is no command-line flag for it).
		ReadHeaderTimeout: 5 * time.Second,
	}
}

func main() {
	if err := uvicorn.Run(newApp(), config()); err != nil {
		var exit *uvicorn.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.Code) // already logged
		}
		log.Fatal(err)
	}
}

//docs:end config
