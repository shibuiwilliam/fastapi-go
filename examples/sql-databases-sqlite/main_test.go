package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/compat/golden"
	"github.com/shibuiwilliam/fastapi-go/fastapitest"
)

// started is an app whose lifespan runs before its first request and ends with the
// test, as Starlette's TestClient does when it is used as a context manager (the golden
// files were made that way): the database is opened by Startup.
func started(t *testing.T, open opener) func() *fastapi.App {
	return func() *fastapi.App {
		app := newApp(open)
		if err := app.Startup(context.Background()); err != nil {
			t.Errorf("Startup: %v", err)
		}
		t.Cleanup(func() {
			if err := app.Shutdown(context.Background()); err != nil {
				t.Errorf("Shutdown: %v", err)
			}
		})
		return app
	}
}

// TestGolden replays compat/cases/sql-databases/* against what the real FastAPI answered
// (SQLModel + SQLite): the same sequence of creates, reads, updates and deletes, answered
// from a real SQLite database through database/sql, one fresh in-memory database per
// case. tutorial001 (a table model as the body and the response) is ported by
// examples/sql-databases.
func TestGolden(t *testing.T) {
	t.Parallel()
	tutorials := map[string]func() *fastapi.App{
		"002":        started(t, openMemory),
		"002-non-an": started(t, openMemory),
	}
	blocked := map[string]string{
		"001":        "tutorial001 (a table model as the body and the response) is ported by examples/sql-databases",
		"001-non-an": "tutorial001 (a table model as the body and the response) is ported by examples/sql-databases",
	}
	golden.RunPage(t, "../../compat", "sql-databases", tutorials, blocked)
}

func hero(name string, age any, secret string) fastapitest.RequestOption {
	return fastapitest.JSON(map[string]any{"name": name, "age": age, "secret_name": secret})
}

// TestCRUD walks through the endpoints of the page.
//
//docs:start test-crud
func TestCRUD(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(openMemory))

	c.Get("/heroes/").AssertStatus(200).AssertJSON(`[]`)

	// secret_name goes in, and does not come out (HeroPublic).
	c.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).
		AssertStatus(200).AssertJSON(`{"id":1,"name":"Deadpond","age":48}`)
	c.Post("/heroes/", hero("Spider-Boy", nil, "Pedro Parqueador")).
		AssertStatus(200).AssertJSON(`{"id":2,"name":"Spider-Boy","age":null}`)

	c.Get("/heroes/").AssertStatus(200).
		AssertJSON(`[{"id":1,"name":"Deadpond","age":48},{"id":2,"name":"Spider-Boy","age":null}]`)
	c.Get("/heroes/", fastapitest.Query("offset", "1"), fastapitest.Query("limit", "1")).
		AssertStatus(200).AssertJSON(`[{"id":2,"name":"Spider-Boy","age":null}]`)
	c.Get("/heroes/2").AssertStatus(200).AssertJSON(`{"id":2,"name":"Spider-Boy","age":null}`)
	c.Get("/heroes/3").AssertStatus(404).AssertJSON(`{"detail":"Hero not found"}`)

	c.Delete("/heroes/1").AssertStatus(200).AssertJSON(`{"ok":true}`)
	c.Delete("/heroes/1").AssertStatus(404).AssertJSON(`{"detail":"Hero not found"}`)
	c.Get("/heroes/1").AssertStatus(404)
}

//docs:end test-crud

// TestPatchUpdatesOnlyWhatWasSent: a member that is not in the body keeps its value, an
// explicit null sets a nullable column to NULL (model_dump(exclude_unset=True)).
//
//docs:start test-patch
func TestPatchUpdatesOnlyWhatWasSent(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(openMemory))
	c.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).AssertStatus(200)

	c.Patch("/heroes/1", fastapitest.JSON(map[string]any{"name": "Dead Pond"})).
		AssertStatus(200).AssertJSON(`{"id":1,"name":"Dead Pond","age":48}`)
	c.Patch("/heroes/1", fastapitest.JSON(map[string]any{"age": nil})).
		AssertStatus(200).AssertJSON(`{"id":1,"name":"Dead Pond","age":null}`)
	c.Patch("/heroes/1", fastapitest.JSON(map[string]any{})).
		AssertStatus(200).AssertJSON(`{"id":1,"name":"Dead Pond","age":null}`)
	c.Patch("/heroes/9", fastapitest.JSON(map[string]any{"name": "x"})).AssertStatus(404)
}

//docs:end test-patch

func TestValidation(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(openMemory))
	c.Get("/heroes/", fastapitest.Query("limit", "101")).AssertStatus(422).AssertJSON(
		`{"detail":[{"type":"less_than_equal","loc":["query","limit"],"msg":"Input should be less than or equal to 100","input":"101","ctx":{"le":100}}]}`)
	c.Get("/heroes/", fastapitest.Query("offset", "x")).AssertStatus(422)
	c.Get("/heroes/abc").AssertStatus(422)
	c.Post("/heroes/", fastapitest.JSON(map[string]any{"name": "x"})).AssertStatus(422).AssertJSON(
		`{"detail":[{"type":"missing","loc":["body","secret_name"],"msg":"Field required","input":{"name":"x"}}]}`)
}

// TestFailedRequestRollsBack: the Session is a transaction. A request that fails after it
// wrote leaves nothing behind; one that succeeds commits before the response is sent.
//
//docs:start test-rollback
func TestFailedRequestRollsBack(t *testing.T) {
	t.Parallel()
	app := newApp(openMemory)
	// A path operation of the test that writes and then fails.
	fastapi.Post(app, "/boom", func(ctx context.Context, in struct {
		Session *Session `depends:""`
	}) (any, error) {
		if _, err := in.Session.tx.ExecContext(ctx,
			`INSERT INTO hero (name, secret_name) VALUES ('Ghost', 'Nobody')`); err != nil {
			return nil, err
		}
		return nil, errors.New("something went wrong after the insert")
	}, fastapi.Name("boom"))
	c := fastapitest.New(t, app, fastapitest.RaiseServerExceptions(false))

	c.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).AssertStatus(200)
	c.Post("/boom").AssertStatus(500)
	c.Get("/heroes/").AssertStatus(200).AssertJSON(`[{"id":1,"name":"Deadpond","age":48}]`)
	// The next hero gets the id 2: the insert of the failed request is gone.
	c.Post("/heroes/", hero("Rusty-Man", 70, "Tommy Sharp")).
		AssertStatus(200).AssertJSON(`{"id":2,"name":"Rusty-Man","age":70}`)
}

//docs:end test-rollback

// TestConstraintErrorIsRolledBackAnd500: name is NOT NULL, so PATCH {"name": null} fails
// in the database, as it does with SQLModel (IntegrityError, 500), and the row is
// unchanged.
func TestConstraintErrorIsAServerError(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(openMemory), fastapitest.RaiseServerExceptions(false))
	c.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).AssertStatus(200)
	c.Patch("/heroes/1", fastapitest.JSON(map[string]any{"name": nil})).AssertStatus(500)
	c.Get("/heroes/1").AssertStatus(200).AssertJSON(`{"id":1,"name":"Deadpond","age":48}`)
}

// recordingOpener wraps an opener and keeps the databases it opened.
type recordingOpener struct {
	next opener
	mu   sync.Mutex
	dbs  []*sql.DB
}

func (r *recordingOpener) open(ctx context.Context) (*sql.DB, error) {
	db, err := r.next(ctx)
	if err == nil {
		r.mu.Lock()
		r.dbs = append(r.dbs, db)
		r.mu.Unlock()
	}
	return db, err
}

func (r *recordingOpener) opened() []*sql.DB {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*sql.DB(nil), r.dbs...)
}

// TestLifespanOpensOnceAndClosesTheDatabase: the *sql.DB is a lifespan-scoped dependency.
// It is opened by Startup (before the first request), shared by every request and closed
// by Shutdown.
//
//docs:start test-lifespan
func TestLifespanOpensOnceAndClosesTheDatabase(t *testing.T) {
	t.Parallel()
	rec := &recordingOpener{next: openMemory}
	app := newApp(rec.open)
	c := fastapitest.New(t, app) // starts the lifespan

	if got := len(rec.opened()); got != 1 {
		t.Fatalf("databases opened by Startup = %d, want 1", got)
	}
	for range 5 {
		c.Get("/heroes/").AssertStatus(200)
	}
	if got := len(rec.opened()); got != 1 {
		t.Fatalf("databases opened after 5 requests = %d, want 1 (a request must not open one)", got)
	}
	db := rec.opened()[0]
	if err := db.PingContext(t.Context()); err != nil {
		t.Fatalf("the database is not usable while the app runs: %v", err)
	}

	c.Close() // shuts the lifespan down
	if err := db.PingContext(t.Context()); err == nil {
		t.Fatal("the database is still open after Shutdown")
	}
}

//docs:end test-lifespan

// TestNoConnectionIsLeakedByRequests: every request returns its connection to the
// pool, whether it succeeds, answers 404 or fails.
func TestNoConnectionIsLeakedByRequests(t *testing.T) {
	t.Parallel()
	rec := &recordingOpener{next: openMemory}
	c := fastapitest.New(t, newApp(rec.open), fastapitest.RaiseServerExceptions(false))
	c.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).AssertStatus(200)
	c.Get("/heroes/7").AssertStatus(404)
	c.Patch("/heroes/1", fastapitest.JSON(map[string]any{"name": nil})).AssertStatus(500)
	c.Get("/heroes/", fastapitest.Query("limit", "1000")).AssertStatus(422)
	c.Delete("/heroes/1").AssertStatus(200)

	// The pool has one connection (SetMaxOpenConns(1)); if a request kept it, these would
	// block, and InUse says so directly.
	if st := rec.opened()[0].Stats(); st.InUse != 0 {
		t.Errorf("connections in use after the requests = %d, want 0", st.InUse)
	}
	c.Get("/heroes/").AssertStatus(200).AssertJSON(`[]`)
}

// TestOverrideTheDatabase: a test replaces the *sql.DB dependency, so the app never opens
// the production database.
//
//docs:start test-override
func TestOverrideTheDatabase(t *testing.T) {
	t.Parallel()
	var productionOpened atomic.Bool
	app := newApp(func(context.Context) (*sql.DB, error) {
		productionOpened.Store(true)
		return nil, errors.New("the production database must not be opened by a test")
	})
	rec := &recordingOpener{next: openMemory}
	fastapi.OverrideWithCleanup(app, func(ctx context.Context, _ struct{}) (*sql.DB, fastapi.Cleanup, error) {
		db, err := rec.open(ctx)
		if err != nil {
			return nil, nil, err
		}
		return db, func(context.Context, error) error { return db.Close() }, nil
	})
	c := fastapitest.New(t, app) // override before the client: the lifespan resolves it at startup

	c.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).AssertStatus(200)
	c.Get("/heroes/").AssertStatus(200).AssertJSON(`[{"id":1,"name":"Deadpond","age":48}]`)

	if productionOpened.Load() {
		t.Error("the production opener ran although the dependency is overridden")
	}
	db := rec.opened()[0]
	c.Close()
	if err := db.PingContext(t.Context()); err == nil {
		t.Error("the overriding database was not closed by Shutdown")
	}
}

//docs:end test-override

// TestConcurrentRequests: many requests at once share the one connection of the pool
// (the transactions are serialized, none is lost). Run with -race.
func TestConcurrentRequests(t *testing.T) {
	t.Parallel()
	c := fastapitest.New(t, newApp(openMemory))
	const n = 40
	var wg sync.WaitGroup
	statuses := make([]int, n*2)
	for i := range n {
		wg.Go(func() {
			statuses[i] = c.Post("/heroes/", hero(fmt.Sprintf("hero-%d", i), i, "secret")).StatusCode
		})
		wg.Go(func() {
			statuses[n+i] = c.Get("/heroes/").StatusCode
		})
	}
	wg.Wait()
	for i, s := range statuses {
		if s != 200 {
			t.Errorf("request %d: status = %d, want 200", i, s)
		}
	}
	var list []HeroPublic
	c.Get("/heroes/").AssertStatus(200).JSON(&list)
	if len(list) != n {
		t.Fatalf("heroes after %d concurrent creates = %d", n, len(list))
	}
	seen := map[int]bool{}
	for _, h := range list {
		if seen[h.ID] {
			t.Errorf("id %d is used twice", h.ID)
		}
		seen[h.ID] = true
	}
}

// TestTheDatabaseFileSurvivesARestart: the data is in the file, and Startup finds the
// tables of an earlier run (CREATE TABLE IF NOT EXISTS).
func TestTheDatabaseFileSurvivesARestart(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "database.db")

	first := fastapitest.New(t, newApp(openSQLite(path)))
	first.Post("/heroes/", hero("Deadpond", 48, "Dive Wilson")).AssertStatus(200)
	first.Close()

	second := fastapitest.New(t, newApp(openSQLite(path)))
	second.Get("/heroes/").AssertStatus(200).AssertJSON(`[{"id":1,"name":"Deadpond","age":48}]`)
	second.Post("/heroes/", hero("Rusty-Man", 70, "Tommy Sharp")).
		AssertStatus(200).AssertJSON(`{"id":2,"name":"Rusty-Man","age":70}`)
}

// TestStartupFailsWhenTheDatabaseCannotBeOpened: a failing opener stops the app before it
// serves a request (uvicorn exits with code 3), instead of failing every request.
func TestStartupFailsWhenTheDatabaseCannotBeOpened(t *testing.T) {
	t.Parallel()
	// A path in a directory that does not exist: SQLite cannot create the file.
	app := newApp(openSQLite(filepath.Join(t.TempDir(), "missing", "database.db")))
	if err := app.Startup(t.Context()); err == nil {
		_ = app.Shutdown(t.Context())
		t.Fatal("Startup succeeded although the database cannot be opened")
	}
}
