# SQL (Relational) Databases

FastAPI Go does not require a SQL database. You can use any database that you want. This page builds an API for a table of heroes on top of `database/sql` and SQLite, and shows where the database connects to the framework: a dependency with the lifespan scope for the pool, and a dependency with cleanup for the session of each request.

The code of this page is a complete app, and its tests run against a real SQLite database.

## What this page uses { #what-this-page-uses }

The FastAPI version of this page uses SQLModel, an ORM for Python. FastAPI Go has no ORM. This page uses the standard package `database/sql`, with SQL that you write yourself. Any driver of `database/sql` works in the same way, for example the drivers for PostgreSQL and MySQL.

For SQLite, the example uses `modernc.org/sqlite`, a driver written in Go. It needs no C compiler, so `go run` works on every platform that Go supports.

/// info | A separate module
The core of FastAPI Go uses only the standard library, so the driver cannot be a dependency of FastAPI Go. The example is its own Go module, with its own `go.mod`, and the driver is a dependency of that module. In your project, add the driver to your own module:

```sh
go get modernc.org/sqlite
```
///

A migration tool is the usual way to change the tables of a production database. This page creates the tables when the app starts, to stay short.

## Create the models { #create-the-models }

The page works with four types. `HeroBase` has the members that the others share. Go has no inheritance, so the other types embed it:

* `HeroPublic` is what the routes return. It has `ID`, and no secret name.
* `HeroCreate` is the body of the request that creates a hero. It has the secret name.
* `HeroUpdate` is the body of the request that updates a hero. Every member is optional.

{* examples/sql-databases-sqlite/main.go region[models] hl[3:4,9,10,16,22:24] *}

The table is not a Go type of the API. A table row is read into the struct that the route returns, so the secret name never leaves the database layer by accident.

`HeroPublic` always has an `ID`, an `int`. A client that uses the OpenAPI document can rely on it. The client does not send the `ID`. The database chooses it, and a request that sends an `id` for a new hero does not choose it:

{* compat/testdata/golden/sql-databases/002/responses.json case[create-with-id] *}

The `HeroUpdate` members are `fastapi.Opt[T]`. An `Opt` knows whether the client sent the member, so an update can tell a member that is missing from a member that is `null`. See [Body - Updates](body-updates.md).

## Create the tables { #create-the-tables }

The tables are SQL statements. They are written so that they can run again, and a database that already has the tables stays as it is. The columns `name` and `age` have an index:

{* examples/sql-databases-sqlite/main.go region[schema] *}

## Open the database { #open-the-database }

A `*sql.DB` is a pool of connections. You have one for the whole app. This function returns an opener, which opens the SQLite database at a file name, and creates the tables:

{* examples/sql-databases-sqlite/main.go region[open] hl[3,7,8:13] *}

`SetMaxOpenConns(1)` limits the pool to one connection. SQLite lets one writer in at a time, and an in-memory database lives and dies with its connection, so a second connection would see another, empty database. Requests wait for their turn when they begin a transaction, and they stop waiting when their request is cancelled. A file database that has to serve many readers at once can use WAL mode and a larger pool.

## The database as a lifespan dependency { #the-database-as-a-lifespan-dependency }

The pool must be created once, when the app starts, and closed when the app stops. A provider with the scope `lifespan` does this. It returns the `*sql.DB` and a cleanup that closes it:

{* examples/sql-databases-sqlite/main.go region[provide-database] hl[3,7] *}

A provider with the lifespan scope has no request, so it takes no parameters. If it fails, for example because the file cannot be created, the app does not start, and the server exits before it serves a request. See [Dependencies with yield](dependencies/dependencies-with-yield.md#lifespan-dependencies) for the rules of this scope.

## A session for each request { #a-session-for-each-request }

A `Session` is the unit of work of one request. Here it wraps a transaction:

{* examples/sql-databases-sqlite/main.go region[session-type] *}

The provider of the session begins the transaction, and returns a cleanup. The cleanup receives the error of the request, so it can decide what to do with the transaction. With no error, it commits. With an error, it rolls back:

{* examples/sql-databases-sqlite/main.go region[provide-session] hl[2,4,10,13] *}

The session depends on the `*sql.DB` through a `depends:""` field. This provider has the scope `function`, so the cleanup runs before the response is sent. A commit that fails turns the response into a `500`, and the client never gets a success that the database did not keep.

The app registers the two providers. This is all that the routes need to know:

{* examples/sql-databases-sqlite/main.go region[register-providers] hl[1,2] *}

## Create a hero { #create-a-hero }

The route reads a `HeroCreate` from the body, and asks for the session. It returns a `HeroPublic`, which is the response model:

{* examples/sql-databases-sqlite/main.go region[create-hero] hl[2,3,5] *}

The method `add` inserts the row, and builds the answer with the id that SQLite chose:

{* examples/sql-databases-sqlite/main.go region[session-add] *}

The response has the `id`, and no `secret_name`:

{* compat/testdata/golden/sql-databases/002/responses.json case[create-1] *}

A body without `secret_name` is a validation error, like for any other model:

{* compat/testdata/golden/sql-databases/002/responses.json case[create-missing-secret] *}

## Read heroes { #read-heroes }

The route reads `offset` and `limit` from the query string. The tags set the default values and the limit, and the `limit` cannot be more than `100`:

{* examples/sql-databases-sqlite/main.go region[read-heroes] hl[3,4] *}

The method `list` selects a page of rows. It starts with an empty slice, so that an empty page is `[]` and not `null`:

{* examples/sql-databases-sqlite/main.go region[session-list] hl[8] *}

Call the route with `offset` and `limit`:

{* compat/testdata/golden/sql-databases/002/responses.json case[list-offset-limit] *}

A `limit` over `100` is a validation error:

{* compat/testdata/golden/sql-databases/002/responses.json case[list-limit-101] *}

## Read one hero { #read-one-hero }

The method `get` returns the row, and whether it exists:

{* examples/sql-databases-sqlite/main.go region[session-get] *}

The route turns a missing row into a `404`, with an error that the example declares once:

{* examples/sql-databases-sqlite/main.go region[not-found] *}

{* examples/sql-databases-sqlite/main.go region[read-hero] hl[9:11] *}

{* compat/testdata/golden/sql-databases/002/responses.json case[read-missing] *}

## Update a hero { #update-a-hero }

An update is a `PATCH`. The client sends only the members that it wants to change. The route finds the hero, applies the update, and reads the hero again:

{* examples/sql-databases-sqlite/main.go region[update-hero] hl[6:10,11:13] *}

The trick of the update is in the method `update`. It writes only the members that the client sent. `IsSet` tells a member that was sent from a member that was not. An explicit `null` sets the column to `NULL`. The helper `optional` turns a set `Opt` into a value for the SQL statement:

{* examples/sql-databases-sqlite/main.go region[optional-value,session-update] hl[15:17] *}

A request that sends only `name` changes only the name. The age stays as it is:

{* compat/testdata/golden/sql-databases/002/responses.json case[patch-name] *}

An explicit `null` for the nullable `age` clears it:

{* compat/testdata/golden/sql-databases/002/responses.json case[patch-age-null] *}

An empty object changes nothing:

{* compat/testdata/golden/sql-databases/002/responses.json case[patch-empty] *}

The column `name` is `NOT NULL`. A request that sends `null` for it is accepted by the validation, and the database refuses it. The error makes the request fail with a `500`, and the cleanup of the session rolls the transaction back, so the row does not change:

{* compat/testdata/golden/sql-databases/002/responses.json case[patch-name-null] *}

## Delete a hero { #delete-a-hero }

A delete finds the hero, and removes it:

{* examples/sql-databases-sqlite/main.go region[delete-hero] hl[5:12] *}

{* compat/testdata/golden/sql-databases/002/responses.json case[delete-1] *}

The same request again finds no hero:

{* compat/testdata/golden/sql-databases/002/responses.json case[delete-1-again] *}

## Run the app { #run-the-app }

The example is a module of its own, so run it from its directory:

```sh
cd examples/sql-databases-sqlite
go run .
```

The app opens the file `database.db`, and creates it if it is not there. To use another file, set the environment variable `HEROES_DB`.

Open `http://127.0.0.1:8000/docs`. The page documents the routes with the models of this page. `HeroPublic` is the response model, and `HeroCreate` and `HeroUpdate` are the bodies. FastAPI Go uses them to validate and to serialize the data too.

## Test the app { #test-the-app }

The tests of the example run against a real SQLite database, one in-memory database for each test. `fastapitest.New` starts the app, which opens the database through the lifespan, and it shuts the app down when the test ends. Run them in the directory of the example:

```sh
go test ./...
```

This test goes through the routes of the page:

{* examples/sql-databases-sqlite/main_test.go region[test-crud] *}

A request that sends only some members of an update changes only those members. This test checks it, with an explicit `null`, and with an empty object:

{* examples/sql-databases-sqlite/main_test.go region[test-patch] *}

A request that fails after it wrote something must leave nothing behind. This test adds a route that inserts a row and then returns an error. The row is gone, and the next hero gets the next id:

{* examples/sql-databases-sqlite/main_test.go region[test-rollback] hl[5:13,17,18] *}

The database opens once, when the app starts, and a request does not open one:

{* examples/sql-databases-sqlite/main_test.go region[test-lifespan] hl[5,13:15] *}

To give each test its own database, and to replace the dependency of the database, see [Testing a Database](../how-to/testing-database.md).

## Try the pattern without a driver { #try-the-pattern-without-a-driver }

The repository has a second example, [`examples/sql-databases`](https://github.com/shibuiwilliam/fastapi-go/blob/main/examples/sql-databases/main.go). It has the same routes, over a table that lives in memory, and needs no driver. It also has the first version of the FastAPI page, where one table model is the body and the response. Its provider of the session has the same shape as the one above, with a cleanup that does nothing:

{* examples/sql-databases/main.go region[with-session] *}

Run it with `go run ./examples/sql-databases` from the root of the repository.

## Recap { #recap }

* Use `database/sql` with the driver of your database. Put a driver that is not in the standard library in your own module.
* Keep one type for the table row, one for what the client sends, and one for what the route returns. The secret never reaches the response.
* Create the pool in a provider with the `lifespan` scope, and close it in its cleanup.
* Give each request its own session with a provider with cleanup. The cleanup commits when the request succeeded, and rolls back when it failed.
* Use `fastapi.Opt[T]` for the update, so that you write only what the client sent.

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **No SQLModel.** FastAPI's page uses SQLModel, which is built on SQLAlchemy and Pydantic. FastAPI Go has no ORM. The example uses `database/sql` with SQL that you write. The shape of the code is the same: a pool, a session for each request, and one function for each operation.
* **A separate module for the driver.** The core of FastAPI Go has only the standard library as a dependency. The SQLite driver is a dependency of the example's own `go.mod`, not of FastAPI Go.
* **Types for the API, not table models.** In SQLModel, `Hero` has `table=True` and is a table and a model at once. In Go, the table is SQL, and `HeroBase`, `HeroPublic`, `HeroCreate`, and `HeroUpdate` are plain structs. The first version of the FastAPI page, which uses one table model as the body and as the response, is not ported by this page, which starts with the multiple models. The in-memory example has it.
* **The engine and the tables are a lifespan dependency.** FastAPI registers `create_db_and_tables` with `Depends(..., scope="lifespan")`. FastAPI Go registers a provider with `fastapi.ProvideScope(fastapi.ScopeLifespan)` that opens the `*sql.DB` and creates the tables. The cleanup closes it.
* **The session is a transaction that the cleanup ends.** FastAPI's `get_session` yields a `Session`, and the routes call `session.commit()`. FastAPI Go gives each request a transaction. The cleanup of the provider commits it, or rolls it back when the request failed, and no route calls commit. The cleanup runs before the response is written, so a failed commit is a `500`.
* **No `check_same_thread`.** The Python setting for SQLite threads has no counterpart. `database/sql` is safe for concurrent use, and the pool of the example has one connection.
* **Partial updates with `Opt`.** FastAPI uses `hero.model_dump(exclude_unset=True)` and `sqlmodel_update`. FastAPI Go reads `IsSet` on each `fastapi.Opt` member, and builds the `UPDATE` statement from the members that are set.
* **Query limits as tags.** `Query(le=100)` is the tag `le:"100"`, and the default `offset: int = 0` is `default:"0"`.
* **The same answers.** For the same requests, the status codes, the bodies, and the OpenAPI document match the ones of FastAPI with SQLModel and SQLite. The tests compare them.

See also: [Compatibility differences](../compatibility/differences.md), [Testing a Database](../how-to/testing-database.md), and [Lifespan](../advanced/lifespan.md).
