# Development Workflow

This page follows a change from an idea to a merged pull request, and says what is expected at each step.

## Overview { #overview }

```mermaid
flowchart LR
    A["Issue"] --> B["Fork and branch"]
    B --> C["Write tests first"]
    C --> D["Implement"]
    D --> E["make verify"]
    E --> F["Pull request"]
    F --> G["CI"]
    G --> H["Review"]
    H --> I["Squash merge"]
```

For a small fix you can skip the first step. Read [Before you open a pull request](index.md#before-you-open-a-pull-request) to see which changes need an issue.

## Start with an issue { #start-with-an-issue }

Open an issue first for a new feature, a new or changed public name, a new dependency, or a change that makes FastAPI Go behave differently from FastAPI. A maintainer decides on these, and an agreed direction saves you from writing code that cannot be merged.

Choose the form that fits on the [issue chooser](https://github.com/shibuiwilliam/fastapi-go/issues/new/choose):

- **Bug report** for something that does not work as documented.
- **Difference from FastAPI** for a request that FastAPI Go answers differently from FastAPI.
- **Feature request** for a new feature or a change of the public API. Describe the problem before the solution.
- **Documentation** for a mistake or a gap in the documentation.

Do not report a security problem in an issue. See the [security policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/SECURITY.md).

## Branches and forks { #branches-and-forks }

Work in your own fork. Name the branch as you like. Keep one pull request to one topic: a fix and an unrelated refactoring belong in two pull requests, because small pull requests are reviewed faster and are easier to revert.

## Write tests first { #write-tests-first }

Write the test before the code, and see it fail. The expected values come from the reference implementations, not from your memory of them. Read the source and the tests of FastAPI, Starlette, uvicorn, or Pydantic in `.ref/` (see [Development Setup](setup.md#reference-implementations)), and copy the behavior they show.

The current FastAPI differs from older versions in several places, such as the lazy `include_router`, `Depends(scope=...)`, the body limit, and JSON Lines and server-sent events. Check the source before you trust a memory.

[Testing](testing/index.md) explains the kinds of tests, and [Compatibility Tests](testing/compat.md) explains the golden files that are made from real FastAPI.

## Commit messages { #commit-messages }

Write commit messages in English, in the [Conventional Commits](https://www.conventionalcommits.org/) form: a type, an optional scope in parentheses, a colon, and a short description in the imperative mood.

```text
feat(schema): add a new constraint
fix(uvicorn): handle a closed connection
docs(site): fix a link in the setup page
```

- Common types are `feat`, `fix`, `docs`, `test`, and `refactor`.
- The scope is the name of the package or directory that you changed.
- For a breaking change, add `!` after the scope, as in `feat(core)!: rename a registration option`, and explain the migration in the body.

If an AI tool helped you, you can say so in the commit message. The project does not require it.

## Check before you push { #check-before-you-push }

While you work, run the quick check. It looks at the packages you changed, and it runs gofmt, `go vet`, the build, and `go test -race`. When you change `core/`, `tools/facadegen/`, or a file in the root, it also checks the facade. When you change the site, the examples, or `compat/`, it runs the documentation checks.

```sh
make verify-quick
```

Before you open a pull request, run the full verification:

```sh
make verify
```

If you changed the public API, run these two commands, and commit what they write in the same pull request:

```sh
make generate
make docs-ref
```

[Adding Public API](adding/public-api.md) explains the whole procedure. If you changed an example that has its own `go.mod`, `make verify` checks it through `make examples-modules`.

## Pull requests { #pull-requests }

Open the pull request from your fork to `main`. The [pull request template](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/PULL_REQUEST_TEMPLATE.md) has four parts:

- **Summary.** What the change does and why. Link the issue, for example "Fixes #123".
- **Checklist.** Tests were written first from the reference behavior. `make verify` passes. The behavior matches FastAPI, or the difference is described. For a public API change, the name is in `tools/facadegen/api.txt`, the generated files are updated, and the godoc names the FastAPI equivalent. The documentation and the examples are updated. `CHANGELOG.md` has an entry. The core packages have no new dependency. No code was copied from another project. You reviewed every change that an AI tool helped with. `PLAN.md` and the plan files are not changed.
- **Compatibility notes.** Any difference from FastAPI. A maintainer records it in the compatibility document.
- **Decisions.** A design choice that a maintainer should record: a public API, a compatibility choice, a dependency, or a default.

Add an entry under "Unreleased" in [`CHANGELOG.md`](https://github.com/shibuiwilliam/fastapi-go/blob/main/CHANGELOG.md) for every change that users can see. Do not edit `PLAN.md` or the maintainer's other plan files. A maintainer records tasks and decisions.

## Review { #review }

A maintainer reviews your pull request. The review looks at:

- **Correctness.** Does the code do what it claims, including the error cases?
- **Compatibility with FastAPI.** The status codes, the 422 body, the 404, 405, and 413 bodies, the `Allow` header, the 307 redirect for slashes, the status and `WWW-Authenticate` header of each security scheme, and the OpenAPI output must match. [Testing](testing/index.md) lists them all.
- **Concurrency safety.** Every goroutine has an owner and a way to stop. The race detector passes.
- **Conventions.** [Coding Style](coding-style.md) and [Dependency Policy](dependency-policy.md).
- **The tests.** Do they test the behavior, and do they take their expected values from the reference?

A change that touches security, the foundations of concurrency, or the public API gets a closer look, and it can take longer.

## Continuous integration { #continuous-integration }

A pull request runs the workflows below.

| Workflow | Job | When it runs | What it does |
|---|---|---|---|
| [`ci.yml`](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/workflows/ci.yml) | `test (go 1.25)`, `test (go 1.26)` | Pull requests, pushes to `main`, weekly | Runs `make cover`: all tests with the race detector, and the coverage report, which it uploads as an artifact. |
| `ci.yml` | `lint (go 1.25)`, `lint (go 1.26)` | Pull requests, pushes to `main`, weekly | Installs golangci-lint v2.11.4, then runs `make lint` and `make vet-module`. |
| `ci.yml` | `harness (tests, plan lint)` | Pull requests, pushes to `main`, weekly | Runs the tests of the development tool in `tools/harness`, and checks the format of the task plan file. |
| `ci.yml` | `docs-check` | Pull requests, pushes to `main`, weekly | Runs `make docs-check`. |
| `ci.yml` | `fuzz (short)` | Weekly, and by hand | Runs `make fuzz-short`. It uploads the inputs of a failing target, so that you can commit them as regression tests. |
| `ci.yml` | `compat (manual)` | By hand | Runs `make compat` with uv, then fails if the golden files in `compat/testdata` changed. |
| [`docs.yml`](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/workflows/docs.yml) | `build` | Pull requests and pushes to `main` that change the site, the examples, the compatibility data, or the files the site includes | Runs `make docs`: the documentation checks, then the MkDocs build in strict mode. |
| `docs.yml` | `docs-smoke` | The same triggers as `build` | Runs `scripts/docs-smoke` (`make docs-smoke`): the steps of the public pages, in a new empty module that imports this checkout. |
| `docs.yml` | `docs-smoke-published` | By hand only, with the `run_published` input | Runs the same script with `DOCS_SMOKE_NETWORK=1`, which also checks `go get` and `go install` of the published module. It works only after the repository is public and tagged. |
| [`autobahn.yml`](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/workflows/autobahn.yml) | `autobahn` | Weekly, and by hand | Runs the Autobahn TestSuite against the WebSocket server. |

CI does not run `make examples-modules`, so run `make verify` yourself when you change an example that has its own `go.mod`. The workflow files are the final source for what each job does.

## Merging { #merging }

A maintainer merges a pull request after CI is green and the review is done. The maintainers squash-merge pull requests: all commits of the pull request become one commit on `main`, and the title of the pull request becomes the commit message. Write the title in the Conventional Commits form.

## Where the rules live { #where-the-rules-live }

- [Development workflow, coding rules, and the dependency policy](https://github.com/shibuiwilliam/fastapi-go/blob/main/CLAUDE.md) (Japanese). Sections 11 and 12.
- [Contributing guide](https://github.com/shibuiwilliam/fastapi-go/blob/main/CONTRIBUTING.md): the short version of this chapter.
- [Pull request template](https://github.com/shibuiwilliam/fastapi-go/blob/main/.github/PULL_REQUEST_TEMPLATE.md)
- [Issue forms](https://github.com/shibuiwilliam/fastapi-go/tree/main/.github/ISSUE_TEMPLATE)
