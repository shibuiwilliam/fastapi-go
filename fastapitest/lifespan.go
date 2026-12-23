package fastapitest

import (
	"context"
	"reflect"
	"sync"
)

// Lifespan is implemented by handlers with startup and shutdown hooks, such as
// *fastapi.App. It matches uvicorn.Lifespan.
type Lifespan interface {
	Startup(ctx context.Context) error
	Shutdown(ctx context.Context) error
}

// A test often makes several clients for one app (a helper that builds a client
// per call, parallel subtests sharing an app). App.Startup refuses to run twice,
// so the clients of one app share a lifespan: the first New starts it and the
// last Close shuts it down. The registry below is the one piece of shared state of
// the package; an entry exists only while a client of its app is open.
var (
	lifeMu      sync.Mutex
	lifeEntries = map[any]*lifeEntry{}
)

// lifeEntry is the lifespan of one app.
type lifeEntry struct {
	key   any
	users int // clients that hold the entry; guarded by lifeMu

	mu      sync.Mutex // serialises the start and the stop of this app
	running int        // clients whose lifespan is running
}

// lifeKey identifies the app by its pointer. Handlers that are not pointers
// cannot be compared safely and get no sharing (nil).
func lifeKey(ls Lifespan) any {
	if v := reflect.ValueOf(ls); v.Kind() == reflect.Pointer && !v.IsNil() {
		return ls
	}
	return nil
}

// startLifespan starts the lifespan of ls for one more client.
func startLifespan(ctx context.Context, ls Lifespan) (*lifeEntry, error) {
	key := lifeKey(ls)
	if key == nil {
		return nil, ls.Startup(ctx)
	}
	lifeMu.Lock()
	e := lifeEntries[key]
	if e == nil {
		e = &lifeEntry{key: key}
		lifeEntries[key] = e
	}
	e.users++
	lifeMu.Unlock()

	e.mu.Lock()
	defer e.mu.Unlock()
	if e.running == 0 {
		if err := ls.Startup(ctx); err != nil {
			e.release()
			return nil, err
		}
	}
	e.running++
	return e, nil
}

// stopLifespan ends the lifespan of ls for one client; the last one runs Shutdown.
func stopLifespan(ctx context.Context, ls Lifespan, e *lifeEntry) error {
	if e == nil {
		return ls.Shutdown(ctx)
	}
	defer e.release()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.running--
	if e.running > 0 {
		return nil
	}
	return ls.Shutdown(ctx)
}

func (e *lifeEntry) release() {
	lifeMu.Lock()
	defer lifeMu.Unlock()
	e.users--
	if e.users == 0 {
		delete(lifeEntries, e.key)
	}
}
