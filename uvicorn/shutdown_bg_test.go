package uvicorn

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	fastapi "github.com/shibuiwilliam/fastapi-go"
)

// helperBackground is the value of helperEnv that makes the test binary a program that
// serves backgroundHelperApp through Main (the BackgroundTasks shutdown tests).
const helperBackground = "background"

// helperPID1Env makes the helper process behave as the process with PID 1 (see isPID1).
const helperPID1Env = "FASTAPI_GO_TEST_PID1"

// backgroundHelperApp has one route, POST /task/{mode}/{ms}, whose response adds a
// BackgroundTasks task that lasts ms milliseconds. mode "ctx" watches the context of the task,
// mode "ignore" sleeps and never looks at it. The task reports on stderr.
func backgroundHelperApp() *fastapi.App {
	// The lifespan shutdown function takes a second and reports whether its context is
	// still alive at the end: the graceful timeout must not bound it.
	app := fastapi.New(fastapi.Lifespan(func(context.Context, *fastapi.App) (fastapi.State, fastapi.ShutdownFunc, error) {
		return nil, func(ctx context.Context) error {
			time.Sleep(time.Second)
			if err := ctx.Err(); err != nil {
				fmt.Fprintf(os.Stderr, "SHUTDOWN-CTX-ENDED %v\n", context.Cause(ctx))
				return err
			}
			fmt.Fprintln(os.Stderr, "SHUTDOWN-OK")
			return nil
		}, nil
	}))
	// GET /hang is a request that ends only when its context does.
	fastapi.Get(app, "/hang", func(ctx context.Context, _ struct{}) (any, error) {
		<-ctx.Done()
		return "gone", nil
	}, fastapi.Name("hang"))
	fastapi.Post(app, "/task/{mode}/{ms}", func(_ context.Context, in struct {
		Mode string `path:"mode"`
		MS   int    `path:"ms"`
		BG   *fastapi.BackgroundTasks
	}) (any, error) {
		d := time.Duration(in.MS) * time.Millisecond
		in.BG.AddTask(func(ctx context.Context) error {
			fmt.Fprintln(os.Stderr, "TASK-STARTED")
			if in.Mode == "ignore" {
				time.Sleep(d)
				fmt.Fprintln(os.Stderr, "TASK-DONE")
				return nil
			}
			select {
			case <-time.After(d):
				fmt.Fprintln(os.Stderr, "TASK-DONE")
			case <-ctx.Done():
				fmt.Fprintf(os.Stderr, "TASK-CANCELLED cause=%q\n", context.Cause(ctx))
				return ctx.Err()
			}
			return nil
		})
		return map[string]string{"ok": "yes"}, nil
	}, fastapi.Name("task"))
	return app
}

// lifespanProbe is a handler with a Lifespan and a WaitBackground that record the contexts
// they get. waitBG is what WaitBackground does with its context (it returns the cause when
// nil); shutdown is what Shutdown does (it returns nil when nil).
type lifespanProbe struct {
	http.Handler
	bgCtx    chan context.Context
	shutCtx  chan context.Context
	waitBG   func(ctx context.Context) error
	shutdown func(ctx context.Context) error
}

func newProbe() *lifespanProbe {
	return &lifespanProbe{Handler: plainHandler(), bgCtx: make(chan context.Context, 1), shutCtx: make(chan context.Context, 1)}
}

func (p *lifespanProbe) Startup(context.Context) error { return nil }

func (p *lifespanProbe) WaitBackground(ctx context.Context) error {
	p.bgCtx <- ctx
	if p.waitBG != nil {
		return p.waitBG(ctx)
	}
	<-ctx.Done()
	return context.Cause(ctx)
}

func (p *lifespanProbe) Shutdown(ctx context.Context) error {
	p.shutCtx <- ctx
	if p.shutdown != nil {
		return p.shutdown(ctx)
	}
	return nil
}

func TestBackgroundWaitEndsWithGracefulTimeoutButShutdownContextDoesNot(t *testing.T) {
	h := newProbe()
	var shutdownSaw [2]error
	h.shutdown = func(ctx context.Context) error {
		shutdownSaw[0] = ctx.Err()
		time.Sleep(150 * time.Millisecond) // longer than what is left of the graceful timeout
		shutdownSaw[1] = ctx.Err()
		return nil
	}
	r := startRun(t, h, Config{TimeoutGracefulShutdown: 300 * time.Millisecond})
	begin := time.Now()
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(begin); d < 250*time.Millisecond || d > 3*time.Second {
		t.Errorf("Run returned after %v", d)
	}
	bg := <-h.bgCtx
	if !errors.Is(context.Cause(bg), ErrGracefulTimeout) {
		t.Errorf("the background wait ended with cause %v, want ErrGracefulTimeout", context.Cause(bg))
	}
	<-h.shutCtx
	// The lifespan shutdown is not bounded by the graceful timeout (uvicorn: lifespan.shutdown
	// runs after the tasks were cancelled): the shutdown functions may take their time.
	if shutdownSaw[0] != nil || shutdownSaw[1] != nil {
		t.Errorf("the Shutdown context ended: %v, %v", shutdownSaw[0], shutdownSaw[1])
	}
	log := r.logs.String()
	if !strings.Contains(log, "timeout graceful shutdown exceeded") ||
		strings.Contains(log, "Application shutdown failed") || !strings.Contains(log, "Application shutdown complete.") {
		t.Errorf("log:\n%s", log)
	}
}

func TestBackgroundWaitCauseIsRecognizedWhenWrapped(t *testing.T) {
	// A WaitBackground that wraps the cause (or returns the ctx.Err() of a context that ended
	// with it) reports the timeout, not a failed lifespan.
	for name, wrap := range map[string]func(context.Context) error{
		"%w": func(ctx context.Context) error { return fmt.Errorf("background: %w", context.Cause(ctx)) },
		"joined": func(ctx context.Context) error {
			return errors.Join(errors.New("note"), fmt.Errorf("x: %w", context.Cause(ctx)))
		},
		"ctx.Err()": func(ctx context.Context) error { return ctx.Err() },
	} {
		t.Run(name, func(t *testing.T) {
			h := newProbe()
			h.waitBG = func(ctx context.Context) error { <-ctx.Done(); return wrap(ctx) }
			r := startRun(t, h, Config{TimeoutGracefulShutdown: 200 * time.Millisecond})
			r.sigs <- os.Interrupt
			if err := r.wait(5 * time.Second); err != nil {
				t.Fatal(err)
			}
			log := r.logs.String()
			if strings.Contains(log, "Application shutdown failed") || !strings.Contains(log, "timeout graceful shutdown exceeded") {
				t.Errorf("log:\n%s", log)
			}
			if name == "joined" && !strings.Contains(log, "note") {
				t.Errorf("the other error of the join must be logged:\n%s", log)
			}
		})
	}
}

func TestForcedExitCancelsBackgroundWorkAndSkipsLifespanShutdown(t *testing.T) {
	h := newProbe()
	r := startRun(t, h, Config{})
	r.sigs <- os.Interrupt
	bg := <-h.bgCtx
	select {
	case <-bg.Done():
		t.Fatal("the background wait ended without a timeout or a forced exit")
	case <-time.After(100 * time.Millisecond):
	}
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(context.Cause(bg), ErrForcedExit) {
		t.Errorf("cause = %v, want ErrForcedExit", context.Cause(bg))
	}
	select {
	case <-h.shutCtx:
		t.Error("the lifespan shutdown ran after a forced exit")
	default:
	}
}

func TestForcedExitDuringLifespanShutdownIsLoggedAsAborted(t *testing.T) {
	h := newProbe()
	h.waitBG = func(context.Context) error { return nil }
	h.shutdown = func(ctx context.Context) error {
		<-ctx.Done()
		return fmt.Errorf("closing: %w", context.Cause(ctx))
	}
	r := startRun(t, h, Config{})
	r.sigs <- os.Interrupt
	ctx := <-h.shutCtx
	r.sigs <- os.Interrupt
	if err := r.wait(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(context.Cause(ctx), ErrForcedExit) {
		t.Errorf("cause = %v, want ErrForcedExit", context.Cause(ctx))
	}
	log := r.logs.String()
	if !strings.Contains(log, "Application shutdown aborted by a forced exit.") ||
		strings.Contains(log, "Application shutdown complete.") || strings.Contains(log, "Application shutdown failed") {
		t.Errorf("log:\n%s", log)
	}
}
