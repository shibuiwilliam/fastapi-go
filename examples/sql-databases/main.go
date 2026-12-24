// Command sql-databases ports the FastAPI tutorial page "SQL (Relational) Databases"
// (docs/en/docs/tutorial/sql-databases.md, docs_src/sql_databases/tutorial001.py and
// tutorial002.py). The golden files compare each app with the real FastAPI
// (compat/cases/sql-databases/NNN, see main_test.go).
//
// The Python tutorial uses SQLModel and SQLite. FastAPI Go's core has no database driver
// (the dependency policy keeps it to the standard library), so the database here is a fake:
// a Session over an in-memory table with an auto-incremented primary key, which is
// what the endpoints need (add, get, list with offset and limit, delete, commit). The
// Session is a dependency that is created for a request and closed when it is done, like
// get_session with yield. With database/sql and a driver of your choice the handlers are the
// same: replace the Session.
//
// Two behaviors of SQLModel are not reproduced: a table model (table=True, tutorial001) does
// not validate the data it is created from (the Python app stores whatever it gets or fails
// in the database), and the order of its fields (documented with id first, serialized
// with id last).
//
//	go run ./examples/sql-databases
package main

import (
	"context"
	"errors"
	"sync"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
)

// row is a record of the table "hero".
type row struct {
	ID         int
	Name       *string // NOT NULL in the table
	Age        *int
	SecretName *string // NOT NULL in the table
}

// database is the in-memory table: rows in insertion order and the next id.
type database struct {
	mu   sync.Mutex
	rows []*row
	next int
}

func newDatabase() *database { return &database{next: 1} }

// Session is the unit of work of a request (SQLModel's Session).
type Session struct{ db *database }

// errIntegrity is a violated NOT NULL constraint (IntegrityError: a 500).
var errIntegrity = errors.New("IntegrityError: NOT NULL constraint failed")

// add inserts a row; a row without an id (0) gets the next one, and the next id moves
// after the highest one stored (SQLite's rowid).
func (s *Session) add(r row) (row, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if r.Name == nil || r.SecretName == nil {
		return row{}, errIntegrity
	}
	if r.ID == 0 {
		r.ID = s.db.next
	}
	if r.ID >= s.db.next {
		s.db.next = r.ID + 1
	}
	stored := r
	s.db.rows = append(s.db.rows, &stored)
	return r, nil
}

// get is session.get(Hero, id).
func (s *Session) get(id int) (row, bool) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	for _, r := range s.db.rows {
		if r.ID == id {
			return *r, true
		}
	}
	return row{}, false
}

// list is select(Hero).offset(offset).limit(limit): rows in id order of insertion.
func (s *Session) list(offset, limit int) []row {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	out := []row{}
	for i, r := range s.db.rows {
		if i < offset {
			continue
		}
		if len(out) >= limit {
			break
		}
		out = append(out, *r)
	}
	return out
}

// update stores the changed columns of the row with the id.
func (s *Session) update(r row) (row, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if r.Name == nil || r.SecretName == nil {
		return row{}, errIntegrity
	}
	for _, stored := range s.db.rows {
		if stored.ID == r.ID {
			*stored = r
			return r, nil
		}
	}
	return row{}, errors.New("no such row")
}

// remove is session.delete.
func (s *Session) remove(id int) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	for i, r := range s.db.rows {
		if r.ID == id {
			s.db.rows = append(s.db.rows[:i], s.db.rows[i+1:]...)
			return
		}
	}
}

// withSession provides the Session: one per request, over the table of the app.
//
//docs:start with-session
func withSession(app *fastapi.App, db *database) {
	fastapi.ProvideWithCleanup(app, func(ctx context.Context, _ struct{}) (*Session, fastapi.Cleanup, error) {
		return &Session{db: db}, func(ctx context.Context, err error) error { return nil }, nil // closing the Session is nothing here
	})
}

//docs:end with-session

type ok struct {
	OK bool `json:"ok"`
}

func notFound() error { return fastapi.NewHTTPException(404, "Hero not found") }

// ---- tutorial001: one model for the table, the body and the response ------------

// Hero is
//
//	class Hero(SQLModel, table=True):
//	    id: int | None = Field(default=None, primary_key=True)
//	    name: str = Field(index=True)
//	    age: int | None = Field(default=None, index=True)
//	    secret_name: str
type Hero struct {
	ID         *int   `json:"id"`
	Name       string `json:"name"`
	Age        *int   `json:"age"`
	SecretName string `json:"secret_name"`
}

func (h Hero) row() row {
	r := row{Name: &h.Name, Age: h.Age, SecretName: &h.SecretName}
	if h.ID != nil {
		r.ID = *h.ID
	}
	return r
}

func heroOf(r row) Hero {
	id := r.ID
	return Hero{ID: &id, Name: *r.Name, Age: r.Age, SecretName: *r.SecretName}
}

func tutorial001() *fastapi.App {
	app := fastapi.New()
	withSession(app, newDatabase())
	fastapi.Post(app, "/heroes/", func(ctx context.Context, in struct {
		Hero    Hero     `body:""`
		Session *Session `depends:""`
	}) (Hero, error) {
		r, err := in.Session.add(in.Hero.row())
		if err != nil {
			return Hero{}, err
		}
		return heroOf(r), nil
	}, fastapi.Name("create_hero"))
	fastapi.Get(app, "/heroes/", func(ctx context.Context, in struct {
		Session *Session `depends:""`
		Offset  int      `query:"offset" default:"0"`
		Limit   int      `query:"limit" default:"100" le:"100"`
	}) ([]Hero, error) {
		heroes := []Hero{}
		for _, r := range in.Session.list(in.Offset, in.Limit) {
			heroes = append(heroes, heroOf(r))
		}
		return heroes, nil
	}, fastapi.Name("read_heroes"))
	fastapi.Get(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int      `path:"hero_id"`
		Session *Session `depends:""`
	}) (Hero, error) {
		r, found := in.Session.get(in.HeroID)
		if !found {
			return Hero{}, notFound()
		}
		return heroOf(r), nil
	}, fastapi.Name("read_hero"))
	fastapi.Delete(app, "/heroes/{hero_id}", deleteHero, fastapi.Name("delete_hero"))
	return app
}

type deleteIn struct {
	HeroID  int      `path:"hero_id"`
	Session *Session `depends:""`
}

func deleteHero(ctx context.Context, in deleteIn) (any, error) {
	if _, found := in.Session.get(in.HeroID); !found {
		return nil, notFound()
	}
	in.Session.remove(in.HeroID)
	return ok{true}, nil
}

// ---- tutorial002: a model for each use ---------------------------------------------

// HeroBase is the shared part of the models.
type HeroBase struct {
	Name string `json:"name"`
	Age  *int   `json:"age"`
}

// HeroPublic is what the endpoints return: no secret name.
type HeroPublic struct {
	HeroBase
	ID int `json:"id"`
}

// HeroCreate is the body of POST /heroes/.
type HeroCreate struct {
	HeroBase
	SecretName string `json:"secret_name"`
}

// HeroUpdate is the body of PATCH: every field is optional, and one that is not sent is
// left alone (model_dump(exclude_unset=True)).
type HeroUpdate struct {
	Name       fastapi.Opt[string] `json:"name"`
	Age        fastapi.Opt[int]    `json:"age"`
	SecretName fastapi.Opt[string] `json:"secret_name"`
}

func publicOf(r row) HeroPublic { return HeroPublic{HeroBase{*r.Name, r.Age}, r.ID} }

func tutorial002() *fastapi.App {
	app := fastapi.New()
	withSession(app, newDatabase())
	fastapi.Post(app, "/heroes/", func(ctx context.Context, in struct {
		Hero    HeroCreate `body:""`
		Session *Session   `depends:""`
	}) (HeroPublic, error) {
		// the id of the body is ignored: HeroCreate has none
		r, err := in.Session.add(row{Name: &in.Hero.Name, Age: in.Hero.Age, SecretName: &in.Hero.SecretName})
		if err != nil {
			return HeroPublic{}, err
		}
		return publicOf(r), nil
	}, fastapi.Name("create_hero"))
	fastapi.Get(app, "/heroes/", func(ctx context.Context, in struct {
		Session *Session `depends:""`
		Offset  int      `query:"offset" default:"0"`
		Limit   int      `query:"limit" default:"100" le:"100"`
	}) ([]HeroPublic, error) {
		heroes := []HeroPublic{}
		for _, r := range in.Session.list(in.Offset, in.Limit) {
			heroes = append(heroes, publicOf(r))
		}
		return heroes, nil
	}, fastapi.Name("read_heroes"))
	fastapi.Get(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int      `path:"hero_id"`
		Session *Session `depends:""`
	}) (HeroPublic, error) {
		r, found := in.Session.get(in.HeroID)
		if !found {
			return HeroPublic{}, notFound()
		}
		return publicOf(r), nil
	}, fastapi.Name("read_hero"))
	fastapi.Patch(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int        `path:"hero_id"`
		Hero    HeroUpdate `body:""`
		Session *Session   `depends:""`
	}) (HeroPublic, error) {
		r, found := in.Session.get(in.HeroID)
		if !found {
			return HeroPublic{}, notFound()
		}
		// sqlmodel_update(hero.model_dump(exclude_unset=True)): the members that were sent
		if in.Hero.Name.IsSet() {
			r.Name = nilOr(in.Hero.Name.Get())
		}
		if in.Hero.Age.IsSet() {
			r.Age = nilOr(in.Hero.Age.Get())
		}
		if in.Hero.SecretName.IsSet() {
			r.SecretName = nilOr(in.Hero.SecretName.Get())
		}
		r, err := in.Session.update(r)
		if err != nil {
			return HeroPublic{}, err
		}
		return publicOf(r), nil
	}, fastapi.Name("update_hero"))
	fastapi.Delete(app, "/heroes/{hero_id}", deleteHero, fastapi.Name("delete_hero"))
	return app
}

// nilOr is the pointer to v, or nil when the Opt holds null (ok is false then).
func nilOr[T any](v T, ok bool) *T {
	if !ok {
		return nil
	}
	return &v
}

var tutorials = map[string]func() *fastapi.App{
	"001": tutorial001, "001-non-an": tutorial001, "002": tutorial002, "002-non-an": tutorial002,
}

func main() {
	uvicorn.Main(tutorial002())
}
