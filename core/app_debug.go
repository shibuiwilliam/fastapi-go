package core

import (
	"context"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"

	"github.com/shibuiwilliam/fastapi-go/core/responses"
)

// The development aids of debug mode besides the traceback page of app_stack_debug.go:
// the route table that Startup logs and the page that answers a request when the app
// failed to build. Starlette has neither (its debug flag only switches the traceback
// page); both are FastAPI Go additions, and like the traceback page they are for
// development only.

// debugRouteTable lists the routes of the app, one per line, in the order the router
// matches them: the methods (WS for a WebSocket route, MOUNT, HOST and FRONTEND for
// the others), the path as written with the include prefixes, and the route name.
// The docs routes (FastAPI.setup) come first, as in the routing table.
func (a *App) debugRouteTable() string {
	type line struct{ kind, path, name string }
	var lines []line
	w := routerWalk{visit: func(v routeVisit) {
		rr, _ := v.entry.resolveAs(v.mode, v.prefix, v.parent)
		if rr == nil {
			return
		}
		switch v.entry.kind {
		case routeWebSocket:
			lines = append(lines, line{"WS", rr.path, rr.name})
		case routeFrontend:
			lines = append(lines, line{"FRONTEND", rr.path, ""})
		default:
			lines = append(lines, line{strings.Join(v.entry.methods, ","), rr.path, rr.name})
		}
	}, mount: func(mv mountVisit) {
		e := mv.entry
		l := line{"MOUNT", mv.routeVisit.prefix + e.path, fmt.Sprintf("%T", e.handler)}
		if e.kind == routeHost {
			l.kind, l.path = "HOST", e.path
		}
		lines = append(lines, l)
	}}
	if a.docs != nil && a.docs.router != nil {
		dw := routerWalk{visit: w.visit}
		dw.walk(a.docs.router, resolveTable, "", a.cfg.common, nil)
	}
	w.walk(a.router, resolveTable, "", a.cfg.common, nil)

	kindW, pathW := 0, 0
	for _, l := range lines {
		kindW, pathW = max(kindW, len(l.kind)), max(pathW, len(l.path))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d route(s):", len(lines))
	for _, l := range lines {
		row := fmt.Sprintf("\n  %-*s  %-*s  %s", kindW, l.kind, pathW, l.path, l.name)
		b.WriteString(strings.TrimRight(row, " "))
	}
	return b.String()
}

// logDebugStartup is what Startup does in debug mode: a reminder that the mode is
// for development and the route table, logged with log/slog at Info level.
func (a *App) logDebugStartup(ctx context.Context) {
	if !a.cfg.debug {
		return
	}
	slog.InfoContext(ctx, "fastapi: debug mode is on: tracebacks are shown to clients, use it for development and never in production\n"+a.debugRouteTable())
}

// debugBuildFailure answers a request on an app that failed to build, in debug mode:
// the definition errors in the format of *exceptions.BuildError, as plain text, or as
// an HTML page when the client accepts text/html. Without debug the client gets the
// plain "Internal Server Error" (serveBuildFailure) and the errors only go to the log.
func debugBuildFailure(r *http.Request, err error) responses.Responder {
	const headline = "The app failed to build"
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		var b strings.Builder
		b.WriteString("\n<html>\n    <head>\n        <style type='text/css'>\n            ")
		b.WriteString(debugStyles)
		b.WriteString("\n        </style>\n        <title>FastAPI Go Debugger</title>\n    </head>\n    <body>\n        <h1>500 Server Error</h1>\n        <h2>")
		b.WriteString(html.EscapeString(headline))
		b.WriteString("</h2>\n        <pre>")
		b.WriteString(html.EscapeString(err.Error()))
		b.WriteString("</pre>\n    </body>\n</html>\n")
		return responses.NewHTMLResponse(http.StatusInternalServerError, b.String())
	}
	return responses.NewPlainTextResponse(http.StatusInternalServerError, headline+"\n\n"+err.Error()+"\n")
}
