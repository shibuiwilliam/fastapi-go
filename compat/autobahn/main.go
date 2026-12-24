// Command autobahn is the WebSocket echo server that the Autobahn TestSuite
// (fuzzingclient) runs against; see scripts/autobahn.sh and
// docs/conformance-websocket.md.
//
// It echoes every text and binary message as it is received, with
// permessage-deflate enabled (the uvicorn default), through the same stack as
// an application: fastapi.WebSocketRoute on uvicorn.Run.
//
//	go run ./compat/autobahn -host 0.0.0.0 -port 9001 [-log-level debug]
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// newApp returns the echo application: every path is an echo endpoint, because
// the Autobahn client connects to "/".
func newApp() *fastapi.App {
	app := fastapi.New()
	echo := func(ctx context.Context, ws *fastapi.WebSocket, in struct{}) error {
		if err := ws.Accept(ctx); err != nil {
			return err
		}
		for {
			data, binary, err := ws.ReceiveMessage(ctx)
			if err != nil {
				return err // *fastapi.WebSocketDisconnect: the client left or failed the connection
			}
			if binary {
				err = ws.SendBytes(ctx, data)
			} else {
				err = ws.SendText(ctx, string(data))
			}
			if err != nil {
				return err
			}
		}
	}
	fastapi.WebSocketRoute(app, "/", echo, fastapi.Name("echo"))
	return app
}

func main() {
	host := flag.String("host", "127.0.0.1", "interface to bind")
	port := flag.Int("port", 9001, "port to bind")
	logLevel := flag.String("log-level", "warning", "uvicorn log level")
	flag.Parse()
	cfg := uvicorn.Config{
		Host:        *host,
		Port:        *port,
		LogLevel:    *logLevel,
		NoAccessLog: true,
		// Autobahn case 9.* sends messages of up to 16 MiB.
		WSMaxSize: 64 << 20,
	}
	if err := uvicorn.Run(newApp(), cfg); err != nil {
		fmt.Fprintln(os.Stderr, "autobahn echo server:", err)
		os.Exit(1)
	}
}
