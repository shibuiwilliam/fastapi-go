# Compatibility Tests

This page explains the differential tests in `compat/`. You learn how the golden files are made, how to run the tests, how to add a case, and how to record a difference that you decided not to reproduce.

## Why differential tests { #why-differential-tests }

The reference for the observable behavior is what FastAPI really does, not what its documentation says. The differential tests make that concrete. A Python app written from the same specification runs under FastAPI. Its answers are saved as golden files. The Go tests then replay the same requests against the Go app and compare the answers.

These results must match exactly:

- The `detail` array of a 422 response: `type`, `loc`, `msg`, `input`, and `ctx`. The `type` and `msg` strings are the ones of Pydantic v2.
- The JSON bodies of 404, 405, and 413 responses.
- The `Allow` header.
- The 307 redirect of `redirect_slashes`.
- The status code and the `WWW-Authenticate` header of each security class.

The OpenAPI document is compared as well, including the order of the keys. The project reproduces the key order, the removal of null values, the sorting of `components`, and the rules for `operationId` and `summary`.

The goldens come from the versions of the reference implementations that the project pins. The pins are in the `Makefile` and in [CLAUDE.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese). The package documentation of [`compat/golden`](https://github.com/shibuiwilliam/fastapi-go/blob/main/compat/golden/doc.go) names the FastAPI version of the recorded answers.

## Layout { #layout }

```mermaid
flowchart LR
    A["compat/cases/page/variant/<br/>scenario.json, and app.py or a source"] --> B["make compat<br/>uv and real FastAPI"]
    B --> C["compat/testdata/golden/page/variant/<br/>responses.json, openapi.json"]
    C --> D["go test<br/>compat/golden compares"]
    E["Go App"] --> D
```

| Path | What it holds |
|---|---|
| `compat/cases/<page>/<variant>/` | One case. It has a `scenario.json`, and either an `app.py` (a specification app that you write) or a `source` entry in the scenario that names a tutorial file of the FastAPI checkout in `.ref/`. |
| `compat/testdata/golden/<page>/<variant>/` | The recorded answers: `responses.json` and `openapi.json`. A file named `openapi.sha256` holds the digest of the exact bytes that FastAPI served for the OpenAPI document. |
| `compat/golden/` | The Go package that loads a case, replays it against an `http.Handler`, and reports every difference. It never writes golden files. |
| `compat/python/gen.py` | The generator. It drives each case with Starlette's `TestClient` and writes the goldens. |
| `compat/python/check_ref_tests.py` | Runs FastAPI's own tutorial tests against the FastAPI that makes the goldens. |

A tutorial page can have several variants, such as `compat/cases/body/001` and `compat/cases/body/002`. The Go port of a tutorial page lives in `examples/<page>/`. The test of that example replays all the variants of the page with `golden.RunPage`. A case with an `app.py` is replayed by the tests in `compat/`.

A scenario lists the requests to send. This one is shortened from `compat/cases/first-steps/001`:

```json
{
  "source": "first_steps/tutorial001",
  "description": "First Steps: one GET endpoint without a response model",
  "requests": [
    {"name": "root", "method": "GET", "path": "/"},
    {"name": "not-found", "method": "GET", "path": "/nope"},
    {"name": "method-not-allowed", "method": "POST", "path": "/", "json": {"a": 1}}
  ]
}
```

A request has a `name`, a `method`, a `path`, and optional `headers` and a body (`json`, `text`, or `body_parts`). The comparison rules are in the [package documentation of `compat/golden`](https://github.com/shibuiwilliam/fastapi-go/blob/main/compat/golden/doc.go). In short: status codes and headers are compared exactly (the volatile headers `date`, `server`, `connection`, `keep-alive`, and `transfer-encoding` are dropped on both sides), and JSON bodies are compared by value with the key order of every object.

## Run against the committed goldens { #run-against-the-committed-goldens }

You do not need Python to compare your code with the committed golden files:

```sh
go test ./compat/...
```

This checks the golden files and replays the cases that have an `app.py`. The tutorial pages are replayed by the tests of the examples. Run the test of the page you work on:

```sh
go test -race ./examples/first-steps/...
```

## Regenerate goldens { #regenerate-goldens }

Run this command when you add or change a case:

```sh
make compat
```

It needs [uv](https://docs.astral.sh/uv/), and the first run needs network access to install the pinned Python packages. It runs `gen.py` for every case and then `go test -race -count=1 ./compat/...`. Commit the golden files that change.

To regenerate one case, run the generator by hand:

```sh
cd compat/python && uv run --frozen python -I gen.py --case first-steps/001
```

The generator fixes the hash seed so that regenerating gives the same files. The manual compat job in CI runs `make compat` and then `git diff --exit-code -- compat/testdata`. It fails when the committed goldens are not what the generator produces.

## Run FastAPI's own tests { #run-fastapis-own-tests }

The goldens are the answers of the FastAPI that `compat/python/uv.lock` installs. To show that this FastAPI behaves like the pinned reference checkout, run the reference tests against it:

```sh
make ref
make compat-ref
```

`make compat-ref` runs the `tests/test_tutorial` tests of the FastAPI checkout for every tutorial page that has a case in `compat/cases`. It needs uv and the checkout from `make ref`.

## Markers { #markers }

A scenario can mark a difference that you understand and accept. Use the marks sparingly. Every mark needs a reason, and the reason must be recorded in the compatibility notes (see the last section).

| Mark | Where | Meaning |
|---|---|---|
| `skip` | On a request | The request is sent, and FastAPI's answer is recorded, but the answers are not compared. The value is the reason. |
| `unordered_paths` | On a request | The key order of the objects at or below these paths of the body is not compared. Everything else is compared. |
| `unordered` | On a request | The key order of the whole body is not compared. Use `unordered_paths` when you can. |
| `known_openapi_diffs` | On the scenario | A list of `{"path": "$.components...", "reason": "..."}`. A difference at exactly that path of the OpenAPI document is ignored. |

This is the form of an entry of `known_openapi_diffs`. The path is a JSON path that starts with `$`:

```text
{"path": "$.components.schemas.<Name>.properties.<field>.<keyword>", "reason": "<why this is accepted>"}
```

The rules for marks:

- Always write the reason. A reader must be able to tell why the difference is accepted.
- Use a mark only for a difference that is recorded in the compatibility notes.
- A path in `known_openapi_diffs` is the exact path of a leaf, not a prefix. When the difference goes away, the test fails and tells you to remove the entry.
- A request with `skip` cannot be included in the documentation site, and neither can the part of an OpenAPI document that overlaps `known_openapi_diffs`. The documentation checks refuse such an include.

## Add a case { #add-a-case }

1. Fetch the reference checkout with `make ref`. Read the FastAPI tutorial file and its tests in `.ref/fastapi`.
2. Create `compat/cases/<page>/<variant>/scenario.json`. Set `source` to the tutorial file without `.py`, for example `first_steps/tutorial001`. The generator imports the file from the checkout. Do not copy the tutorial source into this repository. If there is no tutorial file for the behavior you want to test, write a small specification app in `app.py` in the case directory, in your own words.
3. List the requests. Cover the success path, the 422 errors, 404 and 405, and the OpenAPI document. The OpenAPI document is always compared, so you do not list it.
4. Run `make compat`. Read the new files under `compat/testdata/golden/<page>/<variant>/` to check that FastAPI answered what you expect.
5. Write the Go side. For a tutorial page, add the constructor to the `tutorials` map of `examples/<page>/main.go`, and call `golden.RunPage` from the test of the example (see `examples/first-steps/main_test.go`). For an `app.py` case, register the app in `apps` in `compat/`.
6. Run `go test -race ./compat/... ./examples/<page>/...`. Fix the Go code until every difference is gone.
7. Commit the case and the golden files together.

## Record an intentional difference { #record-an-intentional-difference }

Sometimes you decide not to reproduce a FastAPI behavior, because Go cannot express it or because FastAPI's behavior is a bug. Do three things:

1. Mark the difference in the scenario with the reason (see [Markers](#markers)).
2. Record the difference with its reason in section 4 of [compat.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese). If you cannot write Japanese, describe the difference in the "Compatibility notes" section of your pull request, in English, and a maintainer records it.
3. The user-facing page [Intentional differences](../../compatibility/differences.md) is built from these records.

## Where the rules live { #where-the-rules-live }

- [CLAUDE.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese): the reference implementations (section 2) and the compatibility policy (section 10).
- [compat.md](https://github.com/shibuiwilliam/fastapi-go/blob/main/docs/compat.md) (Japanese): the intentional differences.
- [`compat/`](https://github.com/shibuiwilliam/fastapi-go/tree/main/compat): the cases, the goldens, and the generator.
- [Research notes on the reference implementations](https://github.com/shibuiwilliam/fastapi-go/tree/main/docs/reference) (Japanese).
