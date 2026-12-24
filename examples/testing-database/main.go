// Command testing-database is the Go counterpart of the FastAPI how-to page "Testing a
// Database" (docs/en/docs/how-to/testing-database.md). The page has no code of its own:
// it points to the SQLModel tutorial, whose tests give every test its own database by
// overriding the get_session dependency
//
//	app.dependency_overrides[get_session] = get_session_override
//
// so that the endpoints run unchanged against a fresh in-memory database.
//
// This is the same pattern with fastapi.Override. The app gets its Session from a
// provider; a test registers another provider of the same type, which hands out a
// Session over a database that the test created, and the production database is not
// touched. The golden files compare the app (compat/cases/testing-database/001, the
// production database, which already holds "Prod Hero") and the app with the override
// (002, an empty test database) with a Python app that does the same
// (compat/cases/testing-database/NNN/app.py); main_test.go also tests that tests are
// isolated from each other.
//
// FastAPI Go's core has no database driver (the dependency policy keeps it to the
// standard library), so the database here is a small in-memory table with an
// auto-incremented primary key, like the one of examples/sql-databases. With database/sql
// the code is the same: the Session wraps a *sql.DB, the production provider opens the
// real database, and the test's override opens an in-memory one (a SQLite ":memory:"
// database with one connection, SetMaxOpenConns(1), or a database created for the test)
// and creates the tables.
//
//	go run ./examples/testing-database
package main

import (
	"context"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// hero is a row of the table "hero".
type hero struct {
	ID         int
	Name       string
	Age        *int
	SecretName string
}

// Database is the in-memory database: the table and its auto-increment counter.
//
//docs:start database
type Database struct {
	mu   sync.Mutex
	rows []hero
	next int
}

//docs:end database

// NewDatabase returns an empty database (create_all of the SQLModel tutorial).
func NewDatabase() *Database { return &Database{next: 1} }

// Session is the unit of work of a request (SQLModel's Session). It is the type that
// the endpoints depend on, and the type a test overrides.
//
//docs:start session
type Session struct{ db *Database }

//docs:end session

func (s *Session) insert(h hero) hero {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	h.ID = s.db.next
	s.db.next++
	s.db.rows = append(s.db.rows, h)
	return h
}

func (s *Session) get(id int) (hero, bool) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	for _, h := range s.db.rows {
		if h.ID == id {
			return h, true
		}
	}
	return hero{}, false
}

func (s *Session) list(offset, limit int) []hero {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	out := []hero{}
	for i, h := range s.db.rows {
		if i < offset {
			continue
		}
		if len(out) >= limit {
			break
		}
		out = append(out, h)
	}
	return out
}

// HeroCreate, HeroPublic are the pydantic models
//
//	class HeroCreate(BaseModel):
//	    name: str
//	    age: int | None = None
//	    secret_name: str
//
//	class HeroPublic(BaseModel):
//	    id: int
//	    name: str
//	    age: int | None = None
//
//docs:start models
type HeroCreate struct {
	Name       string `json:"name"`
	Age        *int   `json:"age"`
	SecretName string `json:"secret_name"`
}

type HeroPublic struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	Age  *int   `json:"age"`
}

//docs:end models

func public(h hero) HeroPublic { return HeroPublic{ID: h.ID, Name: h.Name, Age: h.Age} }

// newApp is the app over the database prod: its Session provider is get_session.
//
//docs:start app
func newApp(prod *Database) *fastapi.App {
	app := fastapi.New()
	fastapi.Provide(app, func(ctx context.Context, _ struct{}) (*Session, error) {
		return &Session{db: prod}, nil
	})

	fastapi.Post(app, "/heroes/", func(ctx context.Context, in struct {
		Hero    HeroCreate `body:""`
		Session *Session   `depends:""`
	}) (HeroPublic, error) {
		return public(in.Session.insert(hero{Name: in.Hero.Name, Age: in.Hero.Age, SecretName: in.Hero.SecretName})), nil
	}, fastapi.Name("create_hero"))

	fastapi.Get(app, "/heroes/", func(ctx context.Context, in struct {
		Session *Session `depends:""`
		Offset  int      `query:"offset" default:"0"`
		Limit   int      `query:"limit" default:"100" le:"100"`
	}) ([]HeroPublic, error) {
		heroes := []HeroPublic{}
		for _, h := range in.Session.list(in.Offset, in.Limit) {
			heroes = append(heroes, public(h))
		}
		return heroes, nil
	}, fastapi.Name("read_heroes"))

	fastapi.Get(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int      `path:"hero_id"`
		Session *Session `depends:""`
	}) (HeroPublic, error) {
		h, ok := in.Session.get(in.HeroID)
		if !ok {
			return HeroPublic{}, fastapi.NewHTTPException(404, "Hero not found")
		}
		return public(h), nil
	}, fastapi.Name("read_hero"))
	return app
}

//docs:end app

// productionDatabase is the database of the production app: it holds "Prod Hero".
func productionDatabase() *Database {
	db := NewDatabase()
	age := 99
	(&Session{db: db}).insert(hero{Name: "Prod Hero", Age: &age, SecretName: "Prod Secret"})
	return db
}

// withTestDatabase is the fixture of the SQLModel tutorial: it gives the app a fresh
// database for the test by overriding the dependency, and returns that database.
func withTestDatabase(app *fastapi.App) *Database {
	testDB := NewDatabase() // like create_all on a fresh engine
	//docs:start override
	fastapi.Override(app, func(ctx context.Context, _ struct{}) (*Session, error) {
		return &Session{db: testDB}, nil
	})
	//docs:end override
	return testDB
}

func main() {
	uvicorn.Main(newApp(productionDatabase()))
}
