// Command sql-databases-sqlite is the Go counterpart of the FastAPI tutorial page "SQL
// (Relational) Databases" (docs/en/docs/tutorial/sql-databases.md,
// docs_src/sql_databases/tutorial002.py), with a real SQLite database.
//
// The Python page uses SQLModel. Here the code is the same shape with database/sql and
// a pure Go SQLite driver (modernc.org/sqlite, no cgo):
//
//   - create_engine(...) and create_db_and_tables become a dependency of the lifespan
//     scope: Depends(create_db_and_tables, scope="lifespan") is a provider registered
//     with fastapi.ProvideScope(fastapi.ScopeLifespan). It opens the *sql.DB and creates
//     the tables when the app starts, and closes the database when the app shuts down.
//   - get_session (a dependency with yield) is a provider with a Cleanup. The Session is
//     one transaction per request: the Cleanup commits it when the request succeeded and
//     rolls it back when it failed. The provider has the function scope, so the commit
//     happens before the response is sent and a failed commit is a 500, not a response
//     that promised more than the database kept.
//   - Hero, HeroPublic, HeroCreate and HeroUpdate are the four models of the page. The
//     table row is never an API type: HeroCreate is what comes in, HeroPublic is what goes
//     out (without secret_name), and HeroUpdate has an Opt[T] for each member, so that a
//     member that was not sent is left alone (model_dump(exclude_unset=True)).
//
// A test overrides the *sql.DB dependency with an in-memory database (see main_test.go),
// as the page "Testing a Database" overrides get_session.
//
// This is a separate Go module (go.mod in this directory) so that the driver is not a
// dependency of FastAPI Go. The golden files of compat/cases/sql-databases, made with
// the real FastAPI and SQLModel, are replayed against this app in main_test.go.
//
// For the same endpoints over an in-memory fake that needs no driver see
// examples/sql-databases.
//
//	cd examples/sql-databases-sqlite && go run .
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"os"

	fastapi "github.com/shibuiwilliam/fastapi-go"
	"github.com/shibuiwilliam/fastapi-go/uvicorn"
	_ "modernc.org/sqlite" // registers the "sqlite" driver of database/sql
)

//docs:start models

// HeroBase is the shared part of the models (SQLModel: class HeroBase(SQLModel)).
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

// HeroUpdate is the body of PATCH /heroes/{hero_id}: every member is optional, and one that
// is not sent is left alone.
type HeroUpdate struct {
	Name       fastapi.Opt[string] `json:"name"`
	Age        fastapi.Opt[int]    `json:"age"`
	SecretName fastapi.Opt[string] `json:"secret_name"`
}

//docs:end models

// schema is create_db_and_tables: SQLModel.metadata.create_all(engine) for the Hero table
// (Field(index=True) on name and age, id is the primary key). The statements are
// idempotent, so a database that already has the tables is left as it is.
//
//docs:start schema
var schema = []string{
	`CREATE TABLE IF NOT EXISTS hero (
		id INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		age INTEGER,
		secret_name TEXT NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS ix_hero_name ON hero (name)`,
	`CREATE INDEX IF NOT EXISTS ix_hero_age ON hero (age)`,
}

//docs:end schema

// opener opens the database. The app calls it once, when it starts.
type opener func(ctx context.Context) (*sql.DB, error)

// openSQLite returns an opener of the SQLite database at dsn (a file name such as
// "database.db", or ":memory:"). The tables are created when it is opened.
//
// The pool is limited to one connection. SQLite lets one writer at a time in, and a
// ":memory:" database lives and dies with its connection, so a second connection would
// see another, empty database. Requests wait for their turn in BeginTx (and give up when
// the request is cancelled). A file database that has to serve many readers at once would
// use WAL mode and a larger pool, with read-only transactions for the reads.
//
//docs:start open
func openSQLite(dsn string) opener {
	return func(ctx context.Context) (*sql.DB, error) {
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		for _, stmt := range schema {
			if _, err := db.ExecContext(ctx, stmt); err != nil {
				db.Close()
				return nil, fmt.Errorf("create the tables: %w", err)
			}
		}
		return db, nil
	}
}

//docs:end open

// openMemory opens an empty in-memory database: a new one for every call.
func openMemory(ctx context.Context) (*sql.DB, error) { return openSQLite(":memory:")(ctx) }

// Session is the unit of work of a request (SQLModel: Session). It is a transaction, which
// the dependency commits or rolls back when the request is done.
//
//docs:start session-type
type Session struct{ tx *sql.Tx }

//docs:end session-type

//docs:start not-found
var errNotFound = fastapi.NewHTTPException(http.StatusNotFound, "Hero not found")

//docs:end not-found

// get is session.get(Hero, id): the row, and whether it exists. The secret name is not
// part of the answer, because no endpoint returns it.
//
//docs:start session-get
func (s *Session) get(ctx context.Context, id int) (HeroPublic, bool, error) {
	var h HeroPublic
	err := s.tx.QueryRowContext(ctx, `SELECT id, name, age FROM hero WHERE id = ?`, id).
		Scan(&h.ID, &h.Name, &h.Age)
	if errors.Is(err, sql.ErrNoRows) {
		return HeroPublic{}, false, nil
	}
	return h, err == nil, err
}

//docs:end session-get

// list is select(Hero).offset(offset).limit(limit).
//
//docs:start session-list
func (s *Session) list(ctx context.Context, offset, limit int) ([]HeroPublic, error) {
	rows, err := s.tx.QueryContext(ctx,
		`SELECT id, name, age FROM hero ORDER BY id LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	heroes := []HeroPublic{} // an empty list is [], not null
	for rows.Next() {
		var h HeroPublic
		if err := rows.Scan(&h.ID, &h.Name, &h.Age); err != nil {
			return nil, err
		}
		heroes = append(heroes, h)
	}
	return heroes, rows.Err()
}

//docs:end session-list

// add is session.add(db_hero) with the refresh: it inserts the row and returns it with the
// id that SQLite gave it.
//
//docs:start session-add
func (s *Session) add(ctx context.Context, in HeroCreate) (HeroPublic, error) {
	res, err := s.tx.ExecContext(ctx,
		`INSERT INTO hero (name, age, secret_name) VALUES (?, ?, ?)`, in.Name, in.Age, in.SecretName)
	if err != nil {
		return HeroPublic{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return HeroPublic{}, err
	}
	return HeroPublic{HeroBase: in.HeroBase, ID: int(id)}, nil
}

//docs:end session-add

// optional is the value of a member of an update: nil (SQL NULL) for an explicit null.
//
//docs:start optional-value
func optional[T any](o fastapi.Opt[T]) any {
	if v, ok := o.Get(); ok {
		return v
	}
	return nil
}

//docs:end optional-value

// update is hero_db.sqlmodel_update(hero.model_dump(exclude_unset=True)): only the members
// that were sent are written. An explicit null for a NOT NULL column is the database's
// error (an IntegrityError in SQLModel), which is a 500 and a rollback.
//
//docs:start session-update
func (s *Session) update(ctx context.Context, id int, in HeroUpdate) error {
	var sets []string
	var args []any
	for _, m := range []struct {
		column string
		set    bool
		value  any
	}{
		{"name", in.Name.IsSet(), optional(in.Name)},
		{"age", in.Age.IsSet(), optional(in.Age)},
		{"secret_name", in.SecretName.IsSet(), optional(in.SecretName)},
	} {
		if m.set {
			sets = append(sets, m.column+" = ?")
			args = append(args, m.value)
		}
	}
	if len(sets) == 0 {
		return nil
	}
	query := "UPDATE hero SET "
	for i, set := range sets {
		if i > 0 {
			query += ", "
		}
		query += set
	}
	_, err := s.tx.ExecContext(ctx, query+" WHERE id = ?", append(args, id)...)
	return err
}

//docs:end session-update

// remove is session.delete(hero).
func (s *Session) remove(ctx context.Context, id int) error {
	_, err := s.tx.ExecContext(ctx, `DELETE FROM hero WHERE id = ?`, id)
	return err
}

// provideDatabase is the lifespan dependency: it opens the database (and creates the
// tables) once, when the app starts, and closes it when the app shuts down. A lifespan
// dependency has no request, so it takes no parameters.
//
//docs:start provide-database
func provideDatabase(open opener) func(context.Context, struct{}) (*sql.DB, fastapi.Cleanup, error) {
	return func(ctx context.Context, _ struct{}) (*sql.DB, fastapi.Cleanup, error) {
		db, err := open(ctx)
		if err != nil {
			return nil, nil, err
		}
		return db, func(context.Context, error) error { return db.Close() }, nil
	}
}

//docs:end provide-database

// provideSession is get_session: it begins a transaction for the request and ends it.
// err is the error of the request, so the Cleanup is the whole try/except/else of the
// pattern: commit when there is none, roll back when there is.
//
//docs:start provide-session
func provideSession(ctx context.Context, in struct {
	DB *sql.DB `depends:""`
}) (*Session, fastapi.Cleanup, error) {
	tx, err := in.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, nil, err
	}
	return &Session{tx: tx}, func(ctx context.Context, err error) error {
		if err != nil {
			_ = tx.Rollback() // the request's error is what the client gets
			return nil
		}
		return tx.Commit() // a failed commit replaces the response with a 500
	}, nil
}

//docs:end provide-session

// ok is the body of a successful DELETE, {"ok": true}. The endpoint has no response model,
// as in the page, so its schema is an empty one.
type ok struct {
	OK bool `json:"ok"`
}

// newApp is tutorial002. open opens the database when the app starts.
func newApp(open opener) *fastapi.App {
	app := fastapi.New()
	//docs:start register-providers
	fastapi.ProvideWithCleanup(app, provideDatabase(open), fastapi.ProvideScope(fastapi.ScopeLifespan))
	fastapi.ProvideWithCleanup(app, provideSession, fastapi.ProvideScope(fastapi.ScopeFunction))
	//docs:end register-providers

	//docs:start create-hero
	fastapi.Post(app, "/heroes/", func(ctx context.Context, in struct {
		Hero    HeroCreate `body:""`
		Session *Session   `depends:""`
	}) (HeroPublic, error) {
		return in.Session.add(ctx, in.Hero)
	}, fastapi.Name("create_hero"))
	//docs:end create-hero

	//docs:start read-heroes
	fastapi.Get(app, "/heroes/", func(ctx context.Context, in struct {
		Session *Session `depends:""`
		Offset  int      `query:"offset" default:"0"`
		Limit   int      `query:"limit" default:"100" le:"100"`
	}) ([]HeroPublic, error) {
		return in.Session.list(ctx, in.Offset, in.Limit)
	}, fastapi.Name("read_heroes"))
	//docs:end read-heroes

	//docs:start read-hero
	fastapi.Get(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int      `path:"hero_id"`
		Session *Session `depends:""`
	}) (HeroPublic, error) {
		hero, found, err := in.Session.get(ctx, in.HeroID)
		if err != nil {
			return HeroPublic{}, err
		}
		if !found {
			return HeroPublic{}, errNotFound
		}
		return hero, nil
	}, fastapi.Name("read_hero"))
	//docs:end read-hero

	//docs:start update-hero
	fastapi.Patch(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int        `path:"hero_id"`
		Hero    HeroUpdate `body:""`
		Session *Session   `depends:""`
	}) (HeroPublic, error) {
		if _, found, err := in.Session.get(ctx, in.HeroID); err != nil {
			return HeroPublic{}, err
		} else if !found {
			return HeroPublic{}, errNotFound
		}
		if err := in.Session.update(ctx, in.HeroID, in.Hero); err != nil {
			return HeroPublic{}, err
		}
		hero, _, err := in.Session.get(ctx, in.HeroID)
		return hero, err
	}, fastapi.Name("update_hero"))
	//docs:end update-hero

	//docs:start delete-hero
	fastapi.Delete(app, "/heroes/{hero_id}", func(ctx context.Context, in struct {
		HeroID  int      `path:"hero_id"`
		Session *Session `depends:""`
	}) (any, error) {
		_, found, err := in.Session.get(ctx, in.HeroID)
		if err != nil {
			return nil, err
		}
		if !found {
			return nil, errNotFound
		}
		return ok{true}, in.Session.remove(ctx, in.HeroID)
	}, fastapi.Name("delete_hero"))
	//docs:end delete-hero
	return app
}

func main() {
	file := os.Getenv("HEROES_DB")
	if file == "" {
		file = "database.db"
	}
	uvicorn.Main(newApp(openSQLite(file)))
}
