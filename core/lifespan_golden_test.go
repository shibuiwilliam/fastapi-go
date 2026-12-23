package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/shibuiwilliam/fastapi-go/core/datastructures"
)

// This file replays testdata/lifespan_golden.json, which testdata/gen_lifespan_golden.py
// recorded with real FastAPI 0.168.4 (events.md, testing-events.md, sub-applications.md,
// tests/test_router_events.py): the order of the lifespan events of an app and of the routers
// it includes, the merged request.state (the parent's keys win), what a failed startup or
// shutdown leaves, and that a mounted sub-application's lifespan is not started by the
// parent. There is no -update flag: only the generator writes the file.

type lgSpec struct {
	State     map[string]any `json:"state"`
	FailStart bool           `json:"fail_start"`
	FailStop  bool           `json:"fail_stop"`
}

type lgNode struct {
	ID       string    `json:"id"`
	LS       *lgSpec   `json:"ls"`
	Children []lgNode  `json:"children"`
	Mounts   []lgMount `json:"mounts"`
}

type lgMount struct {
	Path string `json:"path"`
	App  lgNode `json:"app"`
}

type lgResult struct {
	Events   []string       `json:"events"`
	Startup  *string        `json:"startup"`
	Shutdown *string        `json:"shutdown"`
	State    map[string]any `json:"state"`
	SubState map[string]any `json:"sub_state"`
}

type lgScenario struct {
	Name   string   `json:"name"`
	App    lgNode   `json:"app"`
	Result lgResult `json:"result"`
	// Known is set when FastAPI's events are known to differ from Go's (see
	// lgKnownDifferences).
	Known string `json:"known_difference"`
}

// lgKnownDifferences are the scenarios where Go differs from FastAPI by decision: a
// Python lifespan without try/finally skips the code after the yield when an inner
// lifespan fails, while the ShutdownFunc of every lifespan that started runs. The value
// is the events of Go; the golden's are FastAPI's. Errors are the same in both.
var lgKnownDifferences = map[string][]string{
	"nofinally_start_fails_in_router":     {"app:start", "r1:start", "app:stop"},
	"nofinally_start_fails_in_sub_router": {"app:start", "r1:start", "r1a:start", "r1:stop", "app:stop"},
	"nofinally_stop_fails_in_router":      {"app:start", "r1:start", "request", "r1:stop", "app:stop"},
}

// lgLog is the shared event log of one scenario run.
type lgLog struct{ events []string }

func (l *lgLog) add(s string) { l.events = append(l.events, s) }

func lgLifespan(l *lgLog, id string, s *lgSpec) LifespanFunc {
	return func(ctx context.Context, app *App) (datastructures.State, ShutdownFunc, error) {
		l.add(id + ":start")
		if s.FailStart {
			return nil, nil, errors.New(id + ":start")
		}
		var st datastructures.State
		if s.State != nil {
			st = datastructures.State{}
			for k, v := range s.State {
				st[k] = v
			}
		}
		return st, func(ctx context.Context) error {
			l.add(id + ":stop")
			if s.FailStop {
				return errors.New(id + ":stop")
			}
			return nil
		}, nil
	}
}

type lgOpt interface {
	AppOption
	RouterOption
}

func lgBuild(l *lgLog, n lgNode, routers map[string]*APIRouter, isApp bool) (*App, *APIRouter) {
	var opts []lgOpt
	if n.LS != nil {
		opts = append(opts, Lifespan(lgLifespan(l, n.ID, n.LS)))
	}
	var app *App
	var rt *APIRouter
	if isApp {
		var aopts []AppOption
		for _, o := range opts {
			aopts = append(aopts, o)
		}
		app = New(aopts...)
		rt = app.apiRouter()
	} else if r, ok := routers[n.ID]; ok {
		rt = r
	} else {
		var ropts []RouterOption
		for _, o := range opts {
			ropts = append(ropts, o)
		}
		rt = NewRouter(ropts...)
		routers[n.ID] = rt
	}
	for _, c := range n.Children {
		_, child := lgBuild(l, c, routers, false)
		rt.IncludeRouter(child)
	}
	if isApp {
		app.AddRoute("/state", []string{"GET"}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			l.add("request")
			st := map[string]any{}
			for k, v := range NewRequest(r).State().All() {
				st[k] = v
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(st)
		}))
		for _, m := range n.Mounts {
			sub, _ := lgBuild(l, m.App, map[string]*APIRouter{}, true)
			app.Mount(m.Path, sub)
		}
	}
	return app, rt
}

func lgGet(t *testing.T, a *App, path string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	a.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if rec.Code != 200 {
		t.Fatalf("GET %s = %d %s", path, rec.Code, rec.Body)
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestLifespanGolden(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("testdata/lifespan_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Scenarios []lgScenario `json:"scenarios"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Scenarios) < 25 {
		t.Fatalf("golden has %d scenarios", len(doc.Scenarios))
	}
	for name := range lgKnownDifferences {
		if !slices.ContainsFunc(doc.Scenarios, func(s lgScenario) bool { return s.Name == name && s.Known != "" }) {
			t.Errorf("lgKnownDifferences has %q, which is not a known difference of the golden", name)
		}
	}
	for _, scn := range doc.Scenarios {
		t.Run(scn.Name, func(t *testing.T) {
			t.Parallel()
			l := &lgLog{}
			app, _ := lgBuild(l, scn.App, map[string]*APIRouter{}, true)
			want := scn.Result
			if scn.Known != "" {
				pinned, ok := lgKnownDifferences[scn.Name]
				if !ok {
					t.Fatalf("scenario %q has a known difference (%s) that is not pinned", scn.Name, scn.Known)
				}
				if reflect.DeepEqual(pinned, want.Events) {
					t.Fatalf("the events of %q no longer differ from FastAPI's: remove it from lgKnownDifferences", scn.Name)
				}
				want.Events = pinned
			}
			ctx := context.Background()
			err := app.Startup(ctx)
			if want.Startup != nil {
				if err == nil || !strings.Contains(err.Error(), *want.Startup) {
					t.Fatalf("Startup() = %v, want an error with %q", err, *want.Startup)
				}
				// Python's TestClient does not run the shutdown of an app that failed to
				// start; neither does Shutdown here, and the unwinding is in the events.
				if serr := app.Shutdown(ctx); serr != nil {
					t.Errorf("Shutdown after a failed startup = %v", serr)
				}
				if !reflect.DeepEqual(l.events, want.Events) {
					t.Fatalf("events = %v, want %v", l.events, want.Events)
				}
				return
			}
			if err != nil {
				t.Fatalf("Startup() = %v", err)
			}
			state := lgGet(t, app, "/state")
			if !reflect.DeepEqual(state, orEmpty(want.State)) {
				t.Errorf("request.state = %v, want %v", state, want.State)
			}
			if len(scn.App.Mounts) > 0 {
				sub := lgGet(t, app, scn.App.Mounts[0].Path+"/state")
				if !reflect.DeepEqual(sub, orEmpty(want.SubState)) {
					t.Errorf("request.state in the sub-application = %v, want %v", sub, want.SubState)
				}
			}
			serr := app.Shutdown(ctx)
			if want.Shutdown != nil {
				if serr == nil || !strings.Contains(serr.Error(), *want.Shutdown) {
					t.Errorf("Shutdown() = %v, want an error with %q", serr, *want.Shutdown)
				}
			} else if serr != nil {
				t.Errorf("Shutdown() = %v", serr)
			}
			if !reflect.DeepEqual(l.events, want.Events) {
				t.Errorf("events = %v, want %v", l.events, want.Events)
			}
		})
	}
}

func orEmpty(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}
