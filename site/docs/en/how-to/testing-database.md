# Testing a Database

A test should not touch the production database, and one test should not see the data of another. This page shows how to give every test its own database, by overriding the dependency that hands out the database session.

## The idea { #the-idea }

The routes of the app do not open the database themselves. They ask for a **session** with a `depends:""` field, and a provider creates it. In production, the provider connects to the real database. In a test, you register another provider for the same type with `fastapi.Override`. The routes run unchanged, and they talk to a database that the test made.

The page [SQL (Relational) Databases](../tutorial/sql-databases.md) builds such an app. Here, the focus is on the test.

## The app { #the-app }

The example has the three things that a database app has. First, the session. Routes depend on this type, and a test overrides it:

{* examples/testing-database/main.go region[session] *}

Second, the database that the session works on. The core of FastAPI Go has no database driver, because it uses only the standard library. So the example keeps the heroes in a small in-memory table, which is enough to show the pattern:

{* examples/testing-database/main.go region[database] *}

Third, the models of the API, one for the request and one for the response. The response model leaves out the secret name:

{* examples/testing-database/main.go region[models] *}

The function `newApp` takes the production database. It registers the provider of the session, and three routes that use it:

{* examples/testing-database/main.go region[app] hl[3:5] *}

The provider is the only place that knows which database is used. The routes get `*Session` and call it.

## Override the session in a test { #override-the-session-in-a-test }

For a test, make a new database, and register a provider that hands out sessions on it. The fixture `withTestDatabase` of the example creates the database with `NewDatabase()`, registers this provider, and returns the database, so that the test can look inside it. This is the registration:

{* examples/testing-database/main.go region[override] *}

`fastapi.Override[T]` replaces the provider of the type `T` in this app, and it wins over the provider that the app registered. Only this app is affected. Another app, and another test, still use the provider of production.

The test creates the app and applies the fixture. Then it starts the client, and calls the API:

{* examples/testing-database/main_test.go region[test] *}

The test checks two things. The hero that the API created is in the test database, and the production database did not change. Apply the override before you create the client with `fastapitest.New`, which starts the app. The order matters for a dependency with the lifespan scope, which is resolved once when the app starts, and it is the safe order for every other dependency.

## What the override changes { #what-the-override-changes }

The same requests answer differently, because they run on different databases. In the app with the production database, the table already holds `Prod Hero`:

{* compat/testdata/golden/testing-database/001/responses.json case[list-initial] *}

With the override, the table starts empty:

{* compat/testdata/golden/testing-database/002/responses.json case[list-initial] *}

The hero with the id `1` is the production hero in the first app, and it does not exist in the app with the test database:

{* compat/testdata/golden/testing-database/002/responses.json case[get-1] *}

Both apps document the same API. The override does not change the OpenAPI document.

## Take the override away { #take-the-override-away }

`app.ClearOverrides()` removes every override of the app, and `fastapi.ClearOverride[T](app)` removes the one for a type. After that, the requests use the production provider again:

{* examples/testing-database/main_test.go region[clear] *}

Most tests do not need this. They build a new app for each test, so the override only lives as long as the test.

## Isolated tests { #isolated-tests }

Every test calls `newApp` and creates its own database. The apps share nothing that the tests change, so the tests can run in parallel with `t.Parallel()`, and the order of the tests does not matter. The example has a test that runs two such tests at the same time, over the same production database.

/// tip
Do not share one test database between tests and clean it up at the end. A test that fails halfway leaves data behind, and the next test sees it. A database that you create at the start of each test cannot have that problem.
///

## A real database { #a-real-database }

With `database/sql`, the structure is the same. The session wraps a `*sql.DB`. The production provider opens the real database. The override of a test opens another database, creates the tables, and returns a session on it.

For SQLite, one way is an in-memory database, which exists only for the test. Every connection to `:memory:` gets a database of its own, so limit the pool to one connection with `SetMaxOpenConns(1)`. Another way is a new database or schema that you create for each test, and drop afterwards. The driver is a package outside the standard library, so you add it to your own module, not to FastAPI Go.

/// warning | Overrides are for tests
Use `fastapi.Override` to replace a provider that the app registers for real. Do not rely on an override to supply a type that has no provider. `Build` accepts such an app because it sees the override, but after you clear the override, a request that needs the type fails with a `500`.
///

## Differences from FastAPI { #differences-from-fastapi }

{* @fastapi *}

* **No code on the FastAPI page.** The FastAPI page points to the SQLModel tutorial, where the tests replace the `get_session` dependency with `app.dependency_overrides`. This page shows the same pattern in Go, with the code of a runnable example.
* **A function, not a dictionary.** FastAPI assigns `app.dependency_overrides[get_session] = get_session_override`. FastAPI Go calls `fastapi.Override(app, fn)`. A dependency is identified by its type, so the override replaces the provider of the type that `fn` returns.
* **No SQLModel.** The page uses an in-memory table, because the core has no database driver. With `database/sql`, the code is the same as described above.
* **The responses match.** The status codes, the bodies, and the OpenAPI documents of the two apps on this page are the same as the ones that FastAPI gives for the same apps.

See also: [Testing Dependencies with Overrides](../advanced/testing-dependencies.md), [Testing](../tutorial/testing.md), and [Intentional differences](../compatibility/differences.md).
